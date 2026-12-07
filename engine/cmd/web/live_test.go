package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"overhead/internal/core"
)

func TestLiveReservesBeforeRequestAndRestoresEncounter(t *testing.T) {
	now := time.Now().UTC()
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := now.Add(time.Duration(calls.Add(1)) * time.Second)
		if !strings.HasPrefix(r.URL.Path, "/point/") || r.Header.Get("x-api-key") != "fixture" {
			t.Errorf("unexpected telemetry request")
		}
		json.NewEncoder(w).Encode(map[string]any{"now": float64(at.UnixMilli()) / 1000, "total": 1,
			"ac": []map[string]any{{"hex": "abc123", "desc": "Test plane", "lat": 0, "lon": 0, "alt_baro": 8000, "seen_pos": 0, "gs": 222}}})
	}))
	defer server.Close()
	client := core.NewClient()
	client.LiveBase = server.URL
	zero := 0.0
	in := liveStart{Lat: &zero, Lon: &zero, Key: "fixture", Filters: filters{Radius: 2, MaxAlt: 40000}}
	start := func() *liveSession {
		s, err := startLive(in, client)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := start()
	if _, err := s.poll(context.Background()); err == nil || calls.Load() != 0 {
		t.Fatal("unreserved request")
	}
	res := s.reserve(now)
	if !res.Reserved || res.Quota.Budget.Used != 1 {
		t.Fatal(res)
	}
	// A tab lost after reservation may lose a poll, but does not regain a token.
	in.Quota = res.Quota
	if start().reserve(now).Reserved {
		t.Fatal("lost reservation after reload")
	}
	result, err := s.poll(context.Background())
	if err != nil || len(result.Flights) != 1 || calls.Load() != 1 || !strings.Contains(result.Flights[0].Position, "222 kt") {
		t.Fatal(result, err)
	}
	in.Tracker, in.Quota = *result.Tracker, result.Quota
	s = start()
	if !s.reserve(now.Add(time.Minute)).Reserved {
		t.Fatal("expected refilled budget")
	}
	result, err = s.poll(context.Background())
	if err != nil || len(result.Flights) != 0 || result.Tracker == nil || calls.Load() != 2 {
		t.Fatal("duplicate on restart", result, err)
	}
}

func TestLiveFailureDoesNotAdvanceTrackerOrForgetCooldown(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(429)
	}))
	defer server.Close()
	client := core.NewClient()
	client.LiveBase = server.URL
	zero := 0.0
	in := liveStart{Lat: &zero, Lon: &zero, Key: "fixture", Filters: filters{Radius: 2, MaxAlt: 40000}}
	s, err := startLive(in, client)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	s.reserve(now)
	r, err := s.poll(context.Background())
	if err != nil || r.Tracker != nil || len(r.Flights) != 0 || !strings.Contains(r.Status, "429") {
		t.Fatal(r, err)
	}
	in.Quota = r.Quota
	s, err = startLive(in, client)
	if err != nil || s.reserve(now.Add(59*time.Minute)).Reserved {
		t.Fatal("ignored provider cooldown", err)
	}
	in.Lat = nil
	if _, err := startLive(in, client); err == nil {
		t.Fatal("missing location was treated as zero")
	}
}
