package main

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"overhead/internal/core"
)

// One fix/aircraft/second is both the reference resolution and the only input
// available to a poll at that second. Each hex makes one pass, so matching
// must find that pass in the observed fix or the estimate's supporting span.
func trajectory(second int, at time.Time) core.Snapshot {
	s := core.Snapshot{At: at, Aircraft: []core.Aircraft{}}
	for i, pass := range []struct {
		peak  int
		north float64
	}{{9, .1}, {52, .43}, {80, .9}, {112, 1.8}, {143, 1.98}, {168, 2.4}, {195, .3}} {
		angle := 180 / (math.Pi * 3958.7613)
		speed, track, age := 450., 90., 0.
		lat := 47.6062 + pass.north*angle
		lon := -122.3321 + float64(second-pass.peak)*speed*1.15077945/3600*angle/math.Cos(47.6062*math.Pi/180)
		alt := json.RawMessage("8100")
		if i == 2 {
			alt = json.RawMessage("4000")
		}
		s.Aircraft = append(s.Aircraft, core.Aircraft{Hex: fmt.Sprintf("a%05x", i), Lat: &lat, Lon: &lon, Speed: &speed, Track: &track, SeenPos: &age, Baro: alt})
	}
	return s
}

type reference struct {
	first, last int
	closest     float64
}
type replayScore struct {
	total, inner, hits, innerHits, fp, dups, calls, wait int
	lags, innerLags                                      []int
}

func latency(xs []int, p float64) int {
	slices.Sort(xs)
	return xs[int(math.Ceil(float64(len(xs))*p))-1]
}

func TestChronologicalBrokerReplay(t *testing.T) {
	const end = 225
	c := foreverish()
	start := c.now()
	config := core.Defaults()
	config.Lat, config.Lon, config.Configured = 47.6062, -122.3321, true
	configs := []core.Config{config, config}
	configs[1].Lat += .0018
	configs[1].MinAlt = 5000
	refs := []map[string]*reference{{}, {}}
	tape := make([]core.Snapshot, end+1)
	for sec := range tape {
		tape[sec] = trajectory(sec, start.Add(time.Duration(sec)*time.Second))
		for i, cfg := range configs {
			for _, a := range tape[sec].Aircraft {
				s, ok := core.Qualify(cfg, a)
				if !ok {
					continue
				}
				p := refs[i][a.Hex]
				if p == nil {
					p = &reference{first: sec, closest: s.Distance}
					refs[i][a.Hex] = p
				}
				p.last = sec
				p.closest = min(p.closest, s.Distance)
			}
		}
	}
	results := map[string]replayScore{}
	for _, mode := range []string{"direct", "shared", "shared-queued"} {
		var score replayScore
		c.ms.Store(start.Add(-40 * time.Second).UnixMilli())
		fetch := func(_ context.Context, region circle) (core.Snapshot, error) {
			score.calls++
			sec := int(c.now().Sub(start) / time.Second)
			out := core.Snapshot{At: c.now(), Aircraft: []core.Aircraft{}}
			if sec >= 0 {
				for _, a := range tape[sec].Aircraft {
					if core.Distance(region.Lat, region.Lon, *a.Lat, *a.Lon) <= region.Miles {
						out.Aircraft = append(out.Aircraft, a)
					}
				}
			}
			return out, nil
		}
		b := lab(t, filepath.Join(t.TempDir(), "replay.db"), limits{8, 8, 8, 1000, 10}, c, fetch)
		if mode == "shared-queued" {
			for i := 0; i < 8; i++ {
				expect(t, observe(t, b, "prior-client", query(-50, 90)), 200, "live")
			}
			score.calls = 0 // prior load precedes the measured interval
		}
		var trackers [2]core.Tracker
		seen := []map[string]bool{{}, {}}
		next, previous := []int{0, 4}, []int{-1, -1}
		var tickets [2]int64
		var stream [2]string
		var sequence [2]int
		for sec := 0; sec <= end; sec++ {
			c.ms.Store(tape[sec].At.UnixMilli())
			for i, cfg := range configs {
				if sec != next[i] {
					continue
				}
				var snap *core.Snapshot
				if mode == "direct" {
					v, err := fetch(context.Background(), circle{cfg.Lat, cfg.Lon, 16})
					if err != nil {
						t.Fatal(err)
					}
					snap = &v
				} else {
					q := query(cfg.Lat, cfg.Lon)
					q.Ticket = tickets[i]
					r := observe(t, b, fmt.Sprint(i), q)
					if r.State == "poll_scheduled" {
						next[i] = sec + int((r.Retry+999)/1000)
						continue
					}
					if r.State == "queued" || r.State == "api_limited" {
						tickets[i] = r.Ticket
						next[i] = sec + int((r.Retry+999)/1000)
						if r.State == "queued" {
							score.wait += next[i] - sec
						}
						trackers[i].ClearObservations()
						previous[i] = -1
						continue
					}
					expect(t, r, 200, "live")
					snap = r.Snapshot
					tickets[i] = 0
					next[i] = sec + int((r.NextPoll+999)/1000)
					if r.Stream != stream[i] || r.Sequence != sequence[i]+1 {
						trackers[i].ClearObservations()
						previous[i] = -1
					}
					stream[i], sequence[i] = r.Stream, r.Sequence
				}
				at := int(snap.At.Sub(start) / time.Second)
				for _, hit := range trackers[i].Detect(cfg, snap.Aircraft, snap.At) {
					from := at
					if hit.Estimated {
						from = previous[i]
					}
					ref := refs[i][hit.Hex]
					if ref == nil || from > ref.last || at < ref.first {
						score.fp++
						continue
					}
					if seen[i][hit.Hex] {
						score.dups++
						continue
					}
					seen[i][hit.Hex] = true
					score.hits++
					score.lags = append(score.lags, sec-ref.first)
					if ref.closest <= cfg.Radius/4 {
						score.innerHits++
						score.innerLags = append(score.innerLags, sec-ref.first)
					}
				}
				previous[i] = at
				if mode == "direct" {
					next[i] = sec + 15
				}
			}
		}
		for i, group := range refs {
			for _, p := range group {
				score.total++
				if p.closest <= configs[i].Radius/4 {
					score.inner++
				}
			}
		}
		if score.fp != 0 || score.dups != 0 || score.innerHits == 0 {
			t.Fatal(mode, score)
		}
		results[mode] = score
		t.Logf("%s: hits %d/%d, inner %d/%d, misses %d, unmatched %d, duplicates %d, p50/p95 %d/%ds, inner p50/p95 %d/%ds, upstream calls %d, queued client-seconds %d",
			mode, score.hits, score.total, score.innerHits, score.inner, score.total-score.hits, score.fp, score.dups, latency(score.lags, .5), latency(score.lags, .95), latency(score.innerLags, .5), latency(score.innerLags, .95), score.calls, score.wait)
	}
	d, s, q := results["direct"], results["shared"], results["shared-queued"]
	if s.calls >= d.calls || s.innerHits != d.innerHits || q.wait == 0 {
		t.Fatal("expected shared calls, preserved inner hits on the uncontended fixture, and actual queued time", results)
	}
}
