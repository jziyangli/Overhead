package main

import (
	"context"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"overhead/internal/core"
)

func TestPollingWaitsForDueTimeAcrossReplicas(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "scheduled.db")
	l := limits{100, 8, 24, 200, 8}
	calls := 0
	fetch := func(context.Context, circle) (core.Snapshot, error) {
		calls++
		return core.Snapshot{At: c.now(), Aircraft: []core.Aircraft{}}, nil
	}
	first := lab(t, path, l, c, fetch)
	q := query(47.6062, -122.3321)
	warm := observe(t, first, "first", q)
	expect(t, warm, 200, "live")
	if warm.NextPoll != 30000 || warm.Schema != 1 {
		t.Fatal("quiet region did not advertise its next check", warm)
	}
	c.add(11 * time.Second)
	reopened := lab(t, path, l, c, fetch)
	r := observe(t, reopened, "other", q)
	expect(t, r, 202, "poll_scheduled")
	if calls != 1 || r.Retry != 19000 || r.Ticket != 0 {
		t.Fatal("expired evidence triggered an early request or a waiting ticket", r, calls)
	}
	c.add(19 * time.Second)
	r = observe(t, reopened, "other", q)
	expect(t, r, 200, "live")
	if calls != 2 || r.Sequence != warm.Sequence+1 || !r.Snapshot.At.Equal(c.now()) {
		t.Fatal("next scheduled poll did not publish new source evidence", r, calls)
	}
}

func TestFreshReadsBypassBlockedUpstreamRegion(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "lanes.db")
	l := limits{4, 4, 1, 200, 8}
	first, second := lab(t, path, l, c, nil), lab(t, path, l, c, nil)
	warm, cold := query(47.6062, -122.3321), query(-50, 90)
	ok := observe(t, first, "first", warm)
	expect(t, ok, 200, "live")
	w := observe(t, second, "blocked", cold)
	expect(t, w, 202, "queued")
	expect(t, observe(t, first, "next-cold", query(40, 10)), 202, "queued")
	warm.Last = ok.Version
	got := observe(t, first, "nearby", warm)
	expect(t, got, 200, "unchanged")
	if got.Version != ok.Version || got.Ticket != 0 {
		t.Fatal("upstream queue blocked a warm conditional read", got)
	}
	advisory := query(40, -40)
	advisory.Purpose = "advisory"
	expect(t, observe(t, second, "map", advisory), 503, "advisory_unavailable")
	var count int
	if err := second.db.QueryRow(`SELECT used FROM monthly`).Scan(&count); err != nil || count != 1 {
		t.Fatal("read spent provider budget", count, err)
	}
}

func TestLastProviderPermitPrefersDeferredRegionButExpires(t *testing.T) {
	for _, ownerRetries := range []bool{true, false} {
		t.Run(strconv.FormatBool(ownerRetries), func(t *testing.T) {
			c := foreverish()
			path := filepath.Join(t.TempDir(), "poll-turn.db")
			l := limits{100, 8, 2, 200, 8}
			b := lab(t, path, l, c, nil)
			old, fast, newcomer := query(0, 0), query(40, 40), query(-40, -40)
			old.Band, fast.Band, newcomer.Band = 32, 32, 32
			expect(t, observe(t, b, "old", old), 200, "live")
			expect(t, observe(t, b, "fast", fast), 200, "live")
			c.add(30 * time.Second)
			r := observe(t, b, "old", old)
			expect(t, r, 429, "provider_limited")
			if r.Retry != 30000 {
				t.Fatal("incorrect rolling-window retry", r)
			}
			c.add(30 * time.Second)
			second := lab(t, path, l, c, nil)
			expect(t, observe(t, second, "fast", fast), 200, "live") // spare permit
			r = observe(t, second, "new", newcomer)
			expect(t, r, 202, "poll_scheduled")
			if r.Ticket != 0 || r.Retry != 1000 {
				t.Fatal("region turn was treated as client admission", r)
			}
			expect(t, observe(t, second, "fresh-reader", fast), 200, "live")
			if ownerRetries {
				expect(t, observe(t, b, "old", old), 200, "live")
			} else {
				c.add(8 * time.Second)
				expect(t, observe(t, second, "new", newcomer), 200, "live")
			}
			var attempts int
			if err := second.db.QueryRow(`SELECT used FROM monthly`).Scan(&attempts); err != nil || attempts != 4 {
				t.Fatal("turn wait spent an upstream permit", attempts, err)
			}
		})
	}
}

func TestFourRegionsShareAnEightAttemptBudget(t *testing.T) {
	c := foreverish()
	b := lab(t, filepath.Join(t.TempDir(), "shared-rate.db"), limits{120, 10, 8, 500, 8}, c, nil)
	var due [4]int64
	regions := []request{query(0, 0), query(10, 10), query(20, 20), query(30, 30)}
	// A 32-mile band has no quiet-region extension, so this isolates the
	// active-key budget calculation rather than the motion heuristic.
	for i := range regions {
		regions[i].Band = 32
	}
	start := c.now().UnixMilli()
	for i := range regions {
		r := observe(t, b, strconv.Itoa(i), regions[i])
		expect(t, r, 200, "live")
		due[i] = r.NextPoll
	}
	if due != [4]int64{15000, 15000, 22500, 30000} {
		t.Fatal("poll cadence did not grow with demand", due)
	}
	var published [4]int
	for sec := 15; sec <= 120; sec++ {
		c.ms.Store(start + int64(sec)*1000)
		for i, q := range regions {
			if int64(sec)*1000 < due[i] {
				continue
			}
			r := observe(t, b, strconv.Itoa(i), q)
			if r.Code == 200 {
				published[i]++
				due[i] = int64(sec)*1000 + r.NextPoll
			} else if r.State == "provider_limited" || r.State == "poll_scheduled" {
				due[i] = int64(sec)*1000 + r.Retry
			} else {
				t.Fatal(r)
			}
		}
		var attempts int
		if err := b.db.QueryRow(`SELECT count(*) FROM usage WHERE kind='provider' AND at>?`, c.ms.Load()-minute).Scan(&attempts); err != nil || attempts > 8 {
			t.Fatal("provider budget exceeded", sec, attempts, err)
		}
	}
	for i, n := range published {
		if n < 3 {
			t.Fatalf("region %d starved: %v", i, published)
		}
	}
	c.add(5 * time.Minute)
	lone := observe(t, b, "remaining", regions[0])
	expect(t, lone, 200, "live")
	if lone.NextPoll != 15000 {
		t.Fatal("idle region demand did not expire", lone)
	}
}
