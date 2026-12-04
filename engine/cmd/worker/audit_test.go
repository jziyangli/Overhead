package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"overhead/internal/core"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func fixture() (core.Config, core.Snapshot) {
	c := core.Defaults()
	c.Lat = 47
	c.Lon = -122
	c.Configured = true
	c.Interval = 10
	c.Provider = "airplanes.live"
	lat, lon, age := 47., -122., 1.
	return c, core.Snapshot{At: time.Now().UTC(), Aircraft: []core.Aircraft{{Hex: "abc123", Flight: "DAL881", Desc: "Boeing 737", Lat: &lat, Lon: &lon, SeenPos: &age, Baro: json.RawMessage("7500")}}}
}
func TestJournalRestartBeforeAck(t *testing.T) {
	c, s := fixture()
	j := journal{}
	j.configure(c)
	if j.capture(c, s) != 1 {
		t.Fatal("initial detection")
	}
	id := format(j.Pending[0]).EncounterId
	b, e := json.Marshal(j)
	if e != nil {
		t.Fatal(e)
	}
	var recovered journal
	if e = json.Unmarshal(b, &recovered); e != nil {
		t.Fatal(e)
	}
	recovered.configure(c)
	s.At = s.At.Add(time.Second)
	if recovered.capture(c, s) != 0 || len(recovered.Pending) != 1 || format(recovered.Pending[0]).EncounterId != id {
		t.Fatal("pending event lost or duplicated")
	}
	if recovered.ack("wrong") || !recovered.ack(id) || recovered.ack(id) || len(recovered.Pending) != 0 {
		t.Fatal("ack idempotency")
	}
}
func TestJournalLocationChangePreservesPending(t *testing.T) {
	c, s := fixture()
	j := journal{}
	j.configure(c)
	j.capture(c, s)
	c.Lat += 1
	j.configure(c)
	if len(j.Pending) != 1 || len(j.Tracker.Aircraft) != 0 {
		t.Fatal("location reset lost pending or kept old presence")
	}
}
func TestRetryDelay(t *testing.T) {
	for _, tt := range []struct {
		base time.Duration
		fail int
		err  error
		want time.Duration
	}{{10 * time.Second, 1, errors.New("network"), 20 * time.Second}, {10 * time.Second, 10, errors.New("network"), 5 * time.Minute}, {10 * time.Minute, 4, errors.New("network"), 10 * time.Minute}, {10 * time.Second, 1, core.HTTPError{Code: 429, Retry: time.Hour}, time.Hour}, {10 * time.Second, 1, core.HTTPError{Code: 403}, 15 * time.Minute}} {
		if got := core.RetryDelay(tt.base, tt.fail, tt.err); got != tt.want {
			t.Fatalf("got %v want %v", got, tt.want)
		}
	}
}
func TestCommandReader(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan command, 4)
	readCommands(ctx, strings.NewReader("garbage\n{}\n{\"Ack\":\"abc\"}\n"), ch, cancel)
	if len(ch) != 1 || (<-ch).Ack != "abc" || ctx.Err() == nil {
		t.Fatal("command protocol")
	}
}
func TestMonitorPersistBeforeEmitAndAck(t *testing.T) {
	c, s := fixture()
	var polls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "/point/") {
			polls.Add(1)
			json.NewEncoder(w).Encode(map[string]any{"ac": s.Aircraft, "total": 1})
			return
		}
		w.WriteHeader(404)
	}))
	defer srv.Close()
	client := core.NewClient()
	client.LiveBase = srv.URL
	client.DBBase = srv.URL
	j := journal{}
	j.configure(c)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	acks := make(chan command, 4)
	var persisted []byte
	var events int
	monitor(ctx, c, client, &j, acks, func(m message) error {
		if m.Event != nil {
			var saved journal
			if json.Unmarshal(persisted, &saved) != nil || len(saved.Pending) != 1 || format(saved.Pending[0]).EncounterId != m.Event.EncounterId {
				t.Error("emitted before durable state")
			}
			events++
			acks <- command{Ack: m.Event.EncounterId}
		}
		return nil
	}, func(j *journal) error {
		persisted, _ = json.Marshal(j)
		if events > 0 && len(j.Pending) == 0 {
			cancel()
		}
		return nil
	})
	if events != 1 || polls.Load() != 1 || len(j.Pending) != 0 {
		t.Fatalf("events %d polls %d pending %d", events, polls.Load(), len(j.Pending))
	}
}
func TestMonitorStorageFailureDoesNotEmit(t *testing.T) {
	c, s := fixture()
	j := journal{}
	j.configure(c)
	j.capture(c, s)
	j.RetryUntil = time.Now().Add(time.Hour)
	j.RetryProvider = c.Provider
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	events := 0
	saves := 0
	monitor(ctx, c, core.NewClient(), &j, make(chan command), func(m message) error {
		if m.Event != nil {
			events++
		}
		return nil
	}, func(*journal) error { saves++; cancel(); return errors.New("disk full") })
	if events != 0 || saves != 1 || len(j.Pending) != 1 {
		t.Fatal(events, saves, len(j.Pending))
	}
}
func TestMonitorReplayWithoutPollDuringBackoff(t *testing.T) {
	c, s := fixture()
	j := journal{}
	j.configure(c)
	j.capture(c, s)
	j.Pending[0].Time = s.At.Add(-time.Hour)
	j.RetryUntil = time.Now().Add(time.Hour)
	j.RetryProvider = c.Provider
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	n := 0
	monitor(ctx, c, core.NewClient(), &j, make(chan command), func(m message) error {
		if m.Event != nil {
			n++
			return io.ErrClosedPipe
		}
		return nil
	}, func(*journal) error { return nil })
	if n != 1 || len(j.Pending) != 1 {
		t.Fatal(n, len(j.Pending))
	}
}
func TestMonitorPersistsRetryAfter(t *testing.T) {
	c, _ := fixture()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	client := core.NewClient()
	client.LiveBase = srv.URL
	j := journal{}
	j.configure(c)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	monitor(ctx, c, client, &j, make(chan command), func(m message) error { return nil }, func(j *journal) error {
		if !j.RetryUntil.IsZero() {
			cancel()
		}
		return nil
	})
	if time.Until(j.RetryUntil) < 59*time.Minute || j.RetryProvider != c.Provider {
		t.Fatal(j.RetryUntil)
	}
}

func TestBudgetIsDurableBeforeNetwork(t *testing.T) {
	c, s := fixture()
	var saved journal
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/point/") {
			w.WriteHeader(404)
			return
		}
		calls.Add(1)
		if saved.Budgets[c.Provider].Used != 1 {
			t.Error("network before budget persistence")
		}
		json.NewEncoder(w).Encode(map[string]any{"ac": s.Aircraft, "total": 1})
	}))
	defer srv.Close()
	cl := core.NewClient()
	cl.LiveBase = srv.URL
	cl.DBBase = srv.URL
	j := journal{}
	j.configure(c)
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	monitor(ctx, c, cl, &j, make(chan command), func(m message) error {
		if m.Kind == "status" {
			return io.ErrClosedPipe
		}
		return nil
	}, func(j *journal) error { b, _ := json.Marshal(j); return json.Unmarshal(b, &saved) })
	if calls.Load() != 1 || len(saved.Pending) != 1 {
		t.Fatal("closed stdout lost encounter", calls.Load(), len(saved.Pending))
	}
}
func TestBudgetFailurePreventsNetwork(t *testing.T) {
	c, _ := fixture()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	cl := core.NewClient()
	cl.LiveBase = srv.URL
	j := journal{}
	j.configure(c)
	monitor(context.Background(), c, cl, &j, make(chan command), func(m message) error { return io.ErrClosedPipe }, func(*journal) error { return errors.New("disk full") })
	if calls.Load() != 0 {
		t.Fatal("unbudgeted request")
	}
}
func TestQuotaExhaustedSkipsNetwork(t *testing.T) {
	c, _ := fixture()
	c.Provider = "adsb.lol"
	now := time.Now()
	cap, reset := core.Quota(c, now)
	j := journal{Budgets: map[string]core.Budget{c.Provider: {Used: cap, Reset: reset, Updated: now, Tokens: 3, RateSeconds: 180}}}
	j.configure(c)
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer srv.Close()
	cl := core.NewClient()
	cl.LiveBase = srv.URL
	monitor(context.Background(), c, cl, &j, make(chan command), func(m message) error {
		if !strings.Contains(m.Status, "Request budget") {
			t.Error(m.Status)
		}
		return io.ErrClosedPipe
	}, func(*journal) error { return nil })
	if calls.Load() != 0 {
		t.Fatal("quota exceeded")
	}
}
func TestProviderCooldownSurvivesSwitch(t *testing.T) {
	c, _ := fixture()
	j := journal{Cooldowns: map[string]time.Time{c.Provider: time.Now().Add(time.Hour)}, RetryProvider: "adsb.lol", RetryUntil: time.Now().Add(time.Hour)}
	j.configure(c)
	monitor(context.Background(), c, core.NewClient(), &j, make(chan command), func(m message) error {
		if !strings.Contains(m.Status, "cooldown") {
			t.Error(m.Status)
		}
		return io.ErrClosedPipe
	}, func(*journal) error { return nil })
}
