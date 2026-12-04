package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"overhead/internal/core"
)

func TestHistoryReservationsSurviveRestartAndProtectPolling(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	c := core.Config{Provider: core.HistoryProvider, APIKey: "fixture", LookupDepartures: true, Interval: 10}
	j := journal{Budgets: map[string]core.Budget{}, Cooldowns: map[string]time.Time{}}
	var disk []byte
	save := func(j *journal) error {
		var err error
		disk, err = json.Marshal(j)
		return err
	}
	for i := 0; i < 20; i++ {
		if err := j.reserveHistory(c, now, save); err != nil {
			t.Fatal(err)
		}
	}
	var resumed journal
	if err := json.Unmarshal(disk, &resumed); err != nil {
		t.Fatal(err)
	}
	if resumed.reserveHistory(c, now, save) == nil || resumed.reserveHistory(c, now.Add(-time.Hour), save) == nil {
		t.Fatal("reset history limits on restart or clock rollback")
	}
	if err := resumed.reserveHistory(c, now.Add(time.Minute), save); err != nil {
		t.Fatal(err)
	}
	b := resumed.Budgets[c.Provider]
	if b.Used != 21 || !b.Reserve(c, now.Add(time.Minute)) || b.Used != 22 {
		t.Fatal("position poll did not share monthly counter")
	}
	b.Used = 299999
	resumed.Budgets[c.Provider] = b
	if resumed.reserveHistory(c, now.Add(2*time.Minute), save) == nil {
		t.Fatal("history consumed the last position request")
	}
}

func TestHistoryFailureAndReplay(t *testing.T) {
	c, s := fixture()
	c.LookupDepartures, c.HistoryKey = true, "fixture"
	j := journal{RetryProvider: c.Provider, RetryUntil: s.At.Add(time.Hour)}
	j.configure(c)
	j.capture(c, s)
	j.Pending[0].Detail.Model = &core.Model{}
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Retry-After", "600")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	client := core.NewClient()
	client.HistoryBase, client.LiveBase, client.DBBase = srv.URL, srv.URL, srv.URL
	var disk []byte
	save := func(j *journal) error {
		var err error
		disk, err = json.Marshal(j)
		return err
	}
	for pass := 0; pass < 2; pass++ {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		emitted := false
		monitor(ctx, c, client, &j, make(chan command), func(m message) error {
			if m.Kind == "event" {
				emitted = true
				return errors.New("interrupted before ACK")
			}
			return nil
		}, save)
		cancel()
		j = journal{}
		if err := json.Unmarshal(disk, &j); err != nil || !emitted || len(j.Pending) != 1 ||
			!j.Pending[0].TrackRequested || (pass == 0 && j.Cooldowns[core.HistoryProvider].Before(s.At.Add(600*time.Second))) {
			t.Fatal("missing replay state or retry-after", err)
		}
		delete(j.Cooldowns, core.HistoryProvider) // simulate a replay after cooldown
		if requests.Load() != 1 {
			t.Fatal("repeated lookup", requests.Load())
		}
	}
	err := j.reserveHistory(c, time.Now(), func(*journal) error { return errors.New("storage offline") })
	if err == nil {
		t.Fatal("reservation succeeded without durable storage")
	}
}
