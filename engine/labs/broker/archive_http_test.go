package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	"overhead/internal/core"
	"overhead/internal/replay"
)

// Only the provider and clock are substituted. Each poll crosses a loopback
// socket, both replicas use the normal handler, and all accounting is durable.
func compareArchive(t *testing.T, path, scenario string, seconds int) replay.TrialScore {
	t.Helper()
	trial, err := replay.NewBrokerTrial(path, scenario, 1, seconds)
	if err != nil {
		t.Fatal(err)
	}
	scores := trial.Baselines()
	clock := clockAt(trial.Start)
	dbPath := filepath.Join(t.TempDir(), "broker.db")
	var actualCalls int
	source := func(_ context.Context, area circle) (core.Snapshot, error) {
		actualCalls++
		s, err := trial.Snapshot(clock.now(), area.Lat, area.Lon, area.Miles)
		if err != nil && !errors.Is(err, replay.ErrReplayOutage) {
			t.Errorf("origin contract: %v", err)
		}
		return s, err
	}
	var brokers [2]*broker
	var servers [2]*httptest.Server
	open := func(i int) {
		brokers[i] = lab(t, dbPath, limits{120, 8, 8, 240000, 128}, clock, source)
		servers[i] = httptest.NewServer(brokers[i])
	}
	closeReplica := func(i int) {
		servers[i].Close()
		if err := brokers[i].db.Close(); err != nil {
			t.Error(err)
		}
	}
	open(0)
	open(1)
	defer closeReplica(0)
	defer closeReplica(1)
	restarted := false
	requests := 0
	keys := map[s2.CellID]bool{}
	states := map[string]int{}
	statuses := map[string]int{"live": 200, "unchanged": 200, "queued": 202, "poll_scheduled": 202, "refreshing": 202, "ticket_gone": 410,
		"api_limited": 429, "provider_limited": 429, "ingress_limited": 429, "queue_full": 429, "budget_limited": 429, "provider_unavailable": 503, "region_capacity": 503}
	score, err := trial.Drive(func(at time.Time, id int, c core.Config, last string, ticket int64) (replay.BrokerResult, error) {
		clock.ms.Store(at.UnixMilli())
		if !restarted && at.Sub(trial.Start) >= time.Duration(seconds/2)*time.Second {
			// Restart a replica without resetting either the database or the replay clock.
			closeReplica(0)
			open(0)
			restarted = true
		}
		q := query(c.Lat, c.Lon)
		keys[s2.CellIDFromToken(q.Cell).Parent(8)] = true
		q.Band = 0
		for _, band := range []int{16, 32, 64, 128, 200} {
			if float64(band) >= core.SearchRadius(c) {
				q.Band = band
				break
			}
		}
		q.Last, q.Ticket = last, ticket
		r := post(servers[requests%2].URL, strconv.Itoa(id), q)
		requests++
		if r.err != nil {
			return replay.BrokerResult{}, r.err
		}
		states[r.State]++
		if statuses[r.State] != r.Code {
			return replay.BrokerResult{}, fmt.Errorf("response %d %q", r.Code, r.State)
		}
		delay := r.Retry
		if r.Code == 200 {
			delay = r.NextPoll
			if r.Schema != 1 {
				return replay.BrokerResult{}, fmt.Errorf("unexpected schema %d", r.Schema)
			}
		}
		if delay <= 0 && r.Code != 410 {
			return replay.BrokerResult{}, fmt.Errorf("missing poll/retry hint: %s", r.State)
		}
		return replay.BrokerResult{State: r.State, Sequence: r.Sequence, Stream: r.Stream, Version: r.Version, Ticket: r.Ticket, WaitMS: delay, Snapshot: r.Snapshot}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var spent int
	if err := brokers[1].db.QueryRow(`SELECT coalesce(sum(used),0) FROM monthly`).Scan(&spent); err != nil {
		t.Fatal(err)
	}
	if !restarted || spent != actualCalls || spent != score.Calls || actualCalls == 0 || score.Requests != requests {
		t.Fatalf("restart=%v spent=%d polls=%d score=%+v", restarted, spent, actualCalls, score)
	}
	scores = append(scores, score)
	t.Logf("%s %s region parents=%d, HTTP states=%v", trial.Start.Format("2006-01-02"), scenario, len(keys), states)
	for _, s := range scores {
		if s.References != score.References || s.Inner != score.Inner || s.InnerBanners > s.InnerHits || s.Hits > s.References {
			t.Fatalf("unpaired evidence: %+v", s)
		}
		t.Logf("%s %s %+v", trial.Start.Format("2006-01-02"), scenario, s)
	}
	if score.Unmatched != 0 || score.Duplicates != 0 || score.NeverLive != 0 {
		t.Errorf("observed-only broker safety/admission regression: %+v", score)
	}
	return score
}

func TestArchiveHTTPFixture(t *testing.T) {
	// No network dependency on a telemetry/archive provider in ordinary CI.
	path := filepath.Join(t.TempDir(), "short.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	start := foreverish().now().Truncate(time.Hour)
	enc := json.NewEncoder(file)
	for sec := 0; sec < 300; sec++ {
		a := core.Aircraft{Hex: "abc123", Baro: json.RawMessage("8100")}
		lat, lon := 47.616, -122.035
		a.Lat, a.Lon = &lat, &lon
		if err := enc.Encode(struct {
			core.Aircraft
			MS int64 `json:"ms"`
		}{a, start.Add(time.Duration(sec) * time.Second).UnixMilli()}); err != nil {
			file.Close()
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	s := compareArchive(t, path, "dispersed-outage", 300)
	if s.Hits == 0 || s.Failed == 0 || s.Unmatched != 0 || s.Duplicates != 0 {
		t.Fatalf("fixture missing expected evidence: %+v", s)
	}
}

func TestHTTPRestartPreservesTicketAndWarmLane(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "restart.db")
	l := limits{30, 8, 1, 100, 8}
	a := lab(t, path, l, c, nil)
	s := httptest.NewServer(a)
	defer s.Close()
	read := func(url, id string, q request, code int, name string) reply {
		t.Helper()
		r := post(url, id, q)
		if r.err != nil {
			t.Fatal(r.err)
		}
		expect(t, r.reply, code, name)
		return r.reply
	}
	warm, cold := query(47.6062, -122.3321), query(-50, 90)
	first := read(s.URL, "source", warm, 200, "live")
	w := read(s.URL, "waiting", cold, 202, "queued")
	tail := read(s.URL, "tail", query(10, 20), 202, "queued")
	s.Close()
	if err := a.db.Close(); err != nil {
		t.Fatal(err)
	}
	b := lab(t, path, l, c, nil)
	next := httptest.NewServer(b)
	defer next.Close()
	c.add(4 * time.Second)
	cold.Ticket = w.Ticket
	got := read(next.URL, "waiting", cold, 202, "queued")
	if got.Ticket != w.Ticket || got.Expires != w.Expires || got.Position != 1 || tail.Position != 2 {
		t.Fatal(w, got, tail)
	}
	warm.Last = first.Version
	read(next.URL, "warm-reader", warm, 200, "unchanged")
	c.add(56 * time.Second)
	read(next.URL, "waiting", cold, 200, "live")
	var spent int
	if err := b.db.QueryRow(`SELECT sum(used) FROM monthly`).Scan(&spent); err != nil || spent != 2 {
		t.Fatal(spent, err)
	}
}

func TestHistoricalHTTPBroker(t *testing.T) {
	dir := os.Getenv("OVERHEAD_BROKER_REPLAY_DIR")
	if dir == "" {
		t.Skip("set OVERHEAD_BROKER_REPLAY_DIR to the prepared public archive directory")
	}
	for _, day := range []string{"2025-04-01", "2025-05-01", "2025-06-01"} {
		for _, scenario := range []string{"clustered", "burst", "dispersed-outage"} {
			t.Run(day+"/"+scenario, func(t *testing.T) {
				t.Parallel()
				compareArchive(t, filepath.Join(dir, day+".jsonl"), scenario, 6*3600)
			})
		}
	}
}
