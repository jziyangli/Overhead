package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	"overhead/internal/core"
)

type labClock struct{ ms atomic.Int64 }

func clockAt(t time.Time) *labClock     { c := new(labClock); c.ms.Store(t.UnixMilli()); return c }
func (c *labClock) now() time.Time      { return time.UnixMilli(c.ms.Load()).UTC() }
func (c *labClock) add(d time.Duration) { c.ms.Add(d.Milliseconds()) }
func foreverish() *labClock             { return clockAt(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)) }
func lab(t testing.TB, path string, l limits, c *labClock, f pollSource) *broker {
	t.Helper()
	if f == nil {
		f = func(context.Context, circle) (core.Snapshot, error) {
			return core.Snapshot{At: c.now(), Aircraft: []core.Aircraft{}}, nil
		}
	}
	b, err := openBroker(path, l, c.now, f)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.db.Close() })
	return b
}
func query(lat, lon float64) request {
	return request{Cell: s2.CellIDFromLatLng(s2.LatLngFromDegrees(lat, lon)).Parent(9).ToToken(), Band: 16, Purpose: "monitor"}
}
func observe(t *testing.T, b *broker, id string, q request) reply {
	t.Helper()
	r, err := b.observe(context.Background(), id, q)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func expect(t *testing.T, r reply, code int, name string) {
	t.Helper()
	if r.Code != code || r.State != name || (code != 200 && (r.Snapshot != nil || r.Version != "")) {
		t.Fatalf("expected %d %s, got %+v", code, name, r)
	}
}

type httpResult struct {
	reply
	err error
}

func post(url, id string, q request) httpResult {
	data, err := json.Marshal(q)
	if err != nil {
		return httpResult{err: err}
	}
	req, err := http.NewRequest("POST", url+"/v1/observations", bytes.NewReader(data))
	if err != nil {
		return httpResult{err: err}
	}
	req.Header.Set("X-Lab-Client", id)
	resp, err := (&http.Client{Timeout: 12 * time.Second}).Do(req)
	if err != nil {
		return httpResult{err: err}
	}
	defer resp.Body.Close()
	var out struct {
		Simulation bool `json:"simulation"`
		reply
	}
	if err = json.NewDecoder(resp.Body).Decode(&out); err != nil || !out.Simulation {
		return httpResult{err: fmt.Errorf("invalid simulation response: %v", err)}
	}
	out.Code = resp.StatusCode
	if h := resp.Header.Get("Retry-After"); h != "" {
		v, e := strconv.ParseInt(h, 10, 64)
		if e != nil || v < 1 {
			return httpResult{err: fmt.Errorf("invalid Retry-After %q", h)}
		}
		out.Retry = v * 1000
	}
	return httpResult{reply: out.reply}
}

func TestConcurrentColdClientsAcrossTwoReplicas(t *testing.T) {
	const n = 100
	path := filepath.Join(t.TempDir(), "shared.db")
	c := foreverish()
	var calls atomic.Int32
	release := make(chan struct{})
	defer func() {
		select {
		case <-release:
		default:
			close(release)
		}
	}()
	f := func(ctx context.Context, _ circle) (core.Snapshot, error) {
		calls.Add(1)
		select {
		case <-release:
			return core.Snapshot{At: c.now(), Aircraft: []core.Aircraft{}}, nil
		case <-ctx.Done():
			return core.Snapshot{}, ctx.Err()
		}
	}
	l := limits{300, 8, 24, 240000, 128}
	a := httptest.NewServer(lab(t, path, l, c, f))
	defer a.Close()
	b := httptest.NewServer(lab(t, path, l, c, f))
	defer b.Close()
	urls := []string{a.URL, b.URL}
	q := query(47.6062, -122.3321)
	start := make(chan struct{})
	out := make(chan httpResult, n)
	for i := 0; i < n; i++ {
		go func() { <-start; out <- post(urls[i%2], fmt.Sprintf("client-%d", i), q) }()
	}
	close(start)
	for i := 0; i < n-1; i++ {
		r := <-out
		if r.err != nil {
			t.Fatal(r.err)
		}
		expect(t, r.reply, 202, "refreshing")
		if r.Retry != 1000 {
			t.Fatal(r)
		}
	}
	close(release)
	winner := <-out
	if winner.err != nil {
		t.Fatal(winner.err)
	}
	expect(t, winner.reply, 200, "live")
	for i := 0; i < n; i++ {
		r := post(urls[(i+1)%2], fmt.Sprintf("client-%d", i), q)
		if r.err != nil || r.State != "live" || r.Version != winner.Version || r.Snapshot == nil || !r.Snapshot.At.Equal(c.now()) {
			t.Fatal(r)
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("%d origin calls for %d clients", calls.Load(), n)
	}
	t.Logf("%d simultaneous cold clients, two HTTP servers and separate SQLite connections: one fetch, %d refreshing, one shared version", n, n-1)
}

func TestFIFOAdmissionRestartFairnessAndExpiry(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "q.db")
	l := limits{2, 2, 24, 999, 2}
	b := lab(t, path, l, c, nil)
	q := query(0, 0)
	expect(t, observe(t, b, "active-a", q), 200, "live")
	expect(t, observe(t, b, "active-b", q), 200, "live")
	first := observe(t, b, "first", q)
	second := observe(t, b, "second", q)
	expect(t, first, 202, "queued")
	expect(t, second, 202, "queued")
	if first.Position != 1 || second.Position != 2 || first.Retry != minute {
		t.Fatalf("unexpected queue order: %+v %+v", first, second)
	}
	expect(t, observe(t, b, "overflow", q), 429, "queue_full")
	c.add(10 * time.Second)
	repeat := observe(t, b, "first", q)
	if repeat.Ticket != first.Ticket || repeat.Expires != first.Expires || repeat.Position != 1 {
		t.Fatal("retry renewed or duplicated the ticket", repeat)
	}
	expect(t, observe(t, b, "first", query(60, 0)), 409, "already_queued_for_another_request")
	b = lab(t, path, l, c, nil)
	bad := q
	bad.Ticket = first.Ticket
	expect(t, observe(t, b, "other", bad), 410, "ticket_gone")
	cancelled, err := b.cancel(context.Background(), "other", second.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, cancelled, 410, "ticket_gone")
	c.add(50 * time.Second)
	expect(t, observe(t, b, "active-a", q), 200, "live")
	expect(t, observe(t, b, "active-b", q), 429, "api_limited") // final permit belongs to the queue
	tail := q
	tail.Ticket = second.Ticket
	expect(t, observe(t, b, "second", tail), 202, "queued")
	expect(t, observe(t, b, "first", bad), 200, "live")
	r := observe(t, b, "second", tail)
	if r.Position != 1 {
		t.Fatal(r)
	}
	cancelled, err = b.cancel(context.Background(), "second", second.Ticket)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, cancelled, 200, "cancelled")
	expect(t, observe(t, b, "second", tail), 410, "ticket_gone")
	last := observe(t, b, "abandoned", q)
	expect(t, last, 202, "queued")
	c.add(2 * time.Minute)
	expired := q
	expired.Ticket = last.Ticket
	expect(t, observe(t, b, "abandoned", expired), 410, "ticket_gone")
	expect(t, observe(t, b, "next", q), 200, "live")
}

func TestIngressAndPerClientLimitAlsoApplyToCacheHits(t *testing.T) {
	c := foreverish()
	b := lab(t, filepath.Join(t.TempDir(), "api.db"), limits{100, 1, 10, 100, 4}, c, nil)
	s := httptest.NewServer(b)
	defer s.Close()
	q := query(1, 1)
	for i, want := range []string{"live", "api_limited", "api_limited", "api_limited", "ingress_limited"} {
		r := post(s.URL, "fast", q)
		if r.err != nil || r.State != want || (i > 0 && (r.Code != 429 || r.Retry != minute)) {
			t.Fatal(r)
		}

	}
	r := post(s.URL, "other", q)
	if r.err != nil || r.Code != 200 {
		t.Fatal(r)
	}
	c.add(time.Minute)
	r = post(s.URL, "fast", q)
	if r.err != nil || r.Code != 200 {
		t.Fatal(r)
	}
}

func TestReplicaOverloadDoesNotSpendQuotaOrCreateTickets(t *testing.T) {
	c := foreverish()
	started, release := make(chan struct{}), make(chan struct{})
	b := lab(t, filepath.Join(t.TempDir(), "load.db"), limits{100, 10, 10, 50, 5}, c, func(ctx context.Context, _ circle) (core.Snapshot, error) {
		close(started)
		select {
		case <-release:
			return core.Snapshot{At: c.now(), Aircraft: []core.Aircraft{}}, nil
		case <-ctx.Done():
			return core.Snapshot{}, ctx.Err()
		}
	})
	b.slots = make(chan struct{}, 1)
	s := httptest.NewServer(b)
	defer s.Close()
	q := query(47.6062, -122.3321)
	done := make(chan httpResult, 1)
	go func() { done <- post(s.URL, "first", q) }()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first request never reached provider")
	}
	r := post(s.URL, "second", q)
	close(release)
	if r.err != nil {
		t.Fatal(r.err)
	}
	expect(t, r.reply, 503, "replica_busy")
	if r.Retry != 1000 || r.Ticket != 0 {
		t.Fatal(r)
	}
	if first := <-done; first.err != nil || first.State != "live" {
		t.Fatal(first)
	}
	var traffic, tickets int
	if err := b.db.QueryRow(`SELECT (SELECT count(*) FROM usage WHERE who='second'), (SELECT count(*) FROM waiting)`).Scan(&traffic, &tickets); err != nil || traffic != 0 || tickets != 0 {
		t.Fatal(traffic, tickets, err)
	}
	if next := post(s.URL, "second", q); next.err != nil || next.State != "live" {
		t.Fatal(next)
	}
}

func TestProviderQueueCacheAndUTCReset(t *testing.T) {
	c := clockAt(time.Date(2026, 1, 31, 23, 57, 0, 0, time.UTC))
	b := lab(t, filepath.Join(t.TempDir(), "upstream.db"), limits{100, 20, 1, 2, 4}, c, nil)
	q1, q2 := query(1, 1), query(-50, 90)
	expect(t, observe(t, b, "a", q1), 200, "live")
	expect(t, observe(t, b, "b", q1), 200, "live") // a cache hit spends no provider token
	w := observe(t, b, "c", q2)
	expect(t, w, 202, "queued")
	q2.Ticket = w.Ticket
	c.add(time.Minute)
	expect(t, observe(t, b, "a", q1), 429, "provider_limited") // cannot take C's only upstream permit
	expect(t, observe(t, b, "c", q2), 200, "live")
	c.add(11 * time.Second)
	r := observe(t, b, "c", q1)
	expect(t, r, 429, "provider_limited")
	if r.Retry != 109000 {
		t.Fatalf("expected next UTC month, got %+v", r)
	}
	c.add(109 * time.Second)
	expect(t, observe(t, b, "c", query(-50, 90)), 200, "live")
}

func TestCoverageAgesAdvisoryAndUnchanged(t *testing.T) {
	c := foreverish()
	var calls int
	q := query(47.61, -122.33)
	cell := s2.CellIDFromToken(q.Cell)
	parent := cell.Parent(8)
	other := q
	for _, neighbor := range cell.EdgeNeighbors() {
		if neighbor.Parent(8) == parent {
			other.Cell = neighbor.ToToken()
			break
		}

	}
	if other.Cell == q.Cell {
		t.Fatal("fixture requires two distinct neighboring cells")
	}
	lat, lon := 47.61, -122.33
	seen, older := 2., 28.
	f := func(context.Context, circle) (core.Snapshot, error) {
		calls++
		return core.Snapshot{At: c.now(), Aircraft: []core.Aircraft{
			{Hex: "abc001", Lat: &lat, Lon: &lon, SeenPos: &seen}, {Hex: "abc002", Lat: &lat, Lon: &lon, SeenPos: &older}}}, nil
	}
	b := lab(t, filepath.Join(t.TempDir(), "cache.db"), limits{100, 50, 24, 100, 5}, c, f)
	one := observe(t, b, "one", q)
	c.add(4 * time.Second)
	two := observe(t, b, "two", other)
	expect(t, two, 200, "live")
	if calls != 1 || !one.Snapshot.At.Equal(two.Snapshot.At) || len(two.Snapshot.Aircraft) != 1 || *two.Snapshot.Aircraft[0].SeenPos != 2 {
		t.Fatal("cache refresh or stale fix leak", two)
	}
	other.Last = two.Version
	expect(t, observe(t, b, "two", other), 200, "unchanged")
	c.add(7 * time.Second)
	ad := other
	ad.Purpose = "advisory"
	r := observe(t, b, "two", ad)
	expect(t, r, 200, "advisory")
	if calls != 1 || r.Advisory == nil || r.Snapshot != nil {
		t.Fatal("lost advisory data")
	}
	r = observe(t, b, "two", other)
	expect(t, r, 202, "poll_scheduled")
	if r.Retry != 19000 || calls != 1 {
		t.Fatal("cache expiry triggered an early poll", r)
	}
	c.add(19 * time.Second)
	expect(t, observe(t, b, "two", other), 200, "live")
	if calls != 2 {
		t.Fatal("advisory served as live")
	}
	expect(t, observe(t, b, "three", query(-50, 90)), 200, "live")
	if calls != 3 {
		t.Fatal("reused non-containing circle")
	}
	for _, ll := range [][2]float64{{89.99, 120}, {-89.99, -40}, {0, 179.999}, {0, -179.999}} {
		id := s2.CellIDFromToken(query(ll[0], ll[1]).Cell)
		if !covers(fetchCircle(id.Parent(8), 16), footprint(id, 16)) {
			t.Fatalf("cell extent not covered at %v", ll)
		}
	}
}

func TestFailedFetchFencingCooldownAndClockRollback(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "recovery.db")
	l := limits{100, 30, 10, 100, 10}
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan httpResult, 1)
	late := lab(t, path, l, c, func(ctx context.Context, _ circle) (core.Snapshot, error) {
		close(started)
		select {
		case <-release:
			return core.Snapshot{}, core.HTTPError{Code: 429, Retry: 3 * time.Minute}
		case <-ctx.Done():
			return core.Snapshot{}, ctx.Err()
		}
	})
	q := query(0, 0)
	go func() { r, err := late.observe(context.Background(), "old", q); done <- httpResult{r, err} }()
	<-started
	c.add(15 * time.Second)
	b := lab(t, path, l, c, nil)
	winner := observe(t, b, "new", q)
	expect(t, winner, 200, "live")
	close(release)
	r := <-done
	if r.err != nil {
		t.Fatal(r.err)
	}
	expect(t, r.reply, 503, "refresh_superseded")
	if observe(t, b, "old", q).Version != winner.Version {
		t.Fatal("old owner replaced winner")
	}
	b = lab(t, path, l, c, nil)
	r2 := observe(t, b, "old", query(-50, 90))
	expect(t, r2, 429, "provider_limited")
	if r2.Retry != 180000 {
		t.Fatal(r2)
	}
	var count int
	if err := b.db.QueryRow(`SELECT used FROM monthly`).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	c.add(-time.Second)
	expect(t, observe(t, b, "old", q), 503, "clock_rollback")
	c.add(3*time.Minute + time.Second)
	b.fetch = func(context.Context, circle) (core.Snapshot, error) {
		return core.Snapshot{At: c.now().Add(-40 * time.Second), Aircraft: []core.Aircraft{}}, nil
	}
	expect(t, observe(t, b, "old", q), 503, "invalid_source_snapshot")
}

func TestNeighborRequiresFullContainment(t *testing.T) {
	c := foreverish()
	q := query(47.6062, -122.3321)
	parent := s2.CellIDFromToken(q.Cell).Parent(8)
	var neighbor s2.CellID
	for _, p := range parent.EdgeNeighbors() {
		for _, child := range p.Children() {
			outer, want := fetchCircle(parent, 16), footprint(child, 16)
			d := core.Distance(outer.Lat, outer.Lon, want.Lat, want.Lon)
			if d < outer.Miles+want.Miles && !covers(outer, want) && covers(fetchCircle(parent, 64), want) {
				neighbor = child
				break
			}
		}
	}
	if !neighbor.IsValid() {
		t.Fatal("no partially overlapping fixture")
	}
	for _, band := range []int{16, 64} {
		b := lab(t, filepath.Join(t.TempDir(), "neighbor.db"), limits{100, 10, 5, 50, 5}, c, nil)
		q.Band = band
		expect(t, observe(t, b, "a", q), 200, "live")
		r := request{Cell: neighbor.ToToken(), Band: 16, Purpose: "monitor"}
		expect(t, observe(t, b, "b", r), 200, "live")
		var used int
		if err := b.db.QueryRow(`SELECT used FROM monthly`).Scan(&used); err != nil {
			t.Fatal(err)
		}
		if (band == 16 && used != 2) || (band == 64 && used != 1) {
			t.Fatalf("cached band %d: %d attempts", band, used)
		}
	}
}

func TestStorageFailureRollsBackReservationBeforeFetch(t *testing.T) {
	c := foreverish()
	b := lab(t, filepath.Join(t.TempDir(), "broken.db"), limits{100, 10, 5, 50, 5}, c, func(context.Context, circle) (core.Snapshot, error) {
		t.Fatal("provider called without a committed reservation")
		return core.Snapshot{}, nil
	})
	if _, err := b.db.Exec(`CREATE TRIGGER broken BEFORE INSERT ON heads BEGIN SELECT RAISE(ABORT,'fixture write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := b.observe(context.Background(), "a", query(1, 1)); err == nil {
		t.Fatal("storage failure ignored")
	}
	for _, table := range []string{"monthly", "usage", "sessions", "heads"} {
		var n int
		if err := b.db.QueryRow(`SELECT count(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Fatal(table, n, err)
		}
	}
}
