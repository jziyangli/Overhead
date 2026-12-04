package main

import (
	"context"
	"errors"
	"time"

	"overhead/internal/core"
)

type departureRequest struct {
	EncounterId, AircraftId, Callsign, Registration, Time string
}

func (r departureRequest) check(ctx context.Context, client *core.Client, key string, reserve func() error) (message, error) {
	reply := message{Kind: "departure", Status: "No supported departure found.", Event: &flight{EncounterId: r.EncounterId}}
	at, err := time.Parse(time.RFC3339Nano, r.Time)
	if err != nil || r.EncounterId == "" {
		return reply, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	origin, err := client.PastDeparture(ctx, key, r.AircraftId, r.Callsign, r.Registration, at, time.Now(), reserve)
	if origin != nil {
		reply.Event.ReportedOrigin = origin
		reply.Status = "Departure matched to the saved encounter."
	}
	return reply, err
}

// Keep at least ten of the free tier's 30 requests/minute for position
// polling. The worker serializes both kinds of reservation in the same journal.
func (j *journal) reserveHistory(c core.Config, now time.Time, save func(*journal) error) error {
	const provider = core.HistoryProvider
	b := j.Budgets[provider]
	if !c.LookupDepartures || c.DepartureKey() == "" || j.Cooldowns[provider].After(now) || b.Updated.After(now) {
		return errors.New("history disabled or cooling down")
	}
	limit, reset := core.Quota(core.Config{Provider: provider}, now)
	if b.Reset.After(reset) {
		return errors.New("waiting for the system clock")
	}
	if reset.After(b.Reset) {
		b.Reset = reset
		b.Used = 0
	}
	if c.Provider == provider {
		// Even at the fastest permitted cadence, polling retains its budget.
		limit -= int(reset.Sub(now)/(10*time.Second)) + 1
	}
	recent := j.HistoryRequests[:0]
	for _, t := range j.HistoryRequests {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	j.HistoryRequests = recent
	if b.Used >= limit || len(recent) >= 20 || (len(recent) > 0 && recent[len(recent)-1].After(now)) {
		return errors.New("history request budget exhausted")
	}
	b.Used++
	j.Budgets[provider] = b
	j.HistoryRequests = append(recent, now)
	if err := save(j); err != nil {
		return errors.New("cannot save history request budget")
	}
	return nil
}

func (j *journal) historyFailure(err error, now time.Time) string {
	var httpErr core.HTTPError
	if errors.As(err, &httpErr) {
		if httpErr.Code == 404 {
			return "No aircraft track available."
		}
		if httpErr.Code == 429 || httpErr.Code == 401 || httpErr.Code == 403 || httpErr.Retry > 0 {
			j.Cooldowns[core.HistoryProvider] = now.Add(core.RetryDelay(30*time.Second, 1, err))
		}
		return "Departure lookup unavailable: " + httpErr.Error()
	}
	return "Departure lookup unavailable. Check the history key, quota and connection."
}
