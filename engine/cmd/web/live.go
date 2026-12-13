package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"overhead/internal/core"
)

type filters struct {
	Radius, MinAlt, MaxAlt float64
	EstimatedCrossings     bool
}

type liveStart struct {
	Lat, Lon *float64
	Key      string
	Filters  filters
	Options  *liveOptions
	Tracker  core.Tracker
	Quota    liveQuota
}

type liveOptions struct {
	AGL, IncludeUnknown, Adaptive bool
	Elevation                     float64
	Interval, Reentry             int
}

// Only accounting and cooldowns go into origin-wide quota storage, never the key or location.
type liveQuota struct {
	Budget   core.Budget
	Next     time.Time
	Failures int
}

type liveSession struct {
	config   core.Config
	client   *core.Client
	tracker  core.Tracker
	quota    liveQuota
	reserved bool
	pending  []core.Event
}

type liveResult struct {
	Quota    liveQuota
	Reserved bool
	WaitMS   int64
	Tracker  *core.Tracker  `json:",omitempty"`
	Flights  []*core.Flight `json:",omitempty"`
	Status   string
}

func startLive(in liveStart, client *core.Client) (*liveSession, error) {
	if in.Lat == nil || in.Lon == nil {
		return nil, errors.New("Choose a monitoring location")
	}
	c := core.Defaults()
	c.Lat, c.Lon, c.Configured = *in.Lat, *in.Lon, true
	c.Provider, c.APIKey, c.Interval = "flyitalyadsb.com", in.Key, 15
	c.Radius, c.MinAlt, c.MaxAlt, c.EstimatedCrossings = in.Filters.Radius, in.Filters.MinAlt, in.Filters.MaxAlt, in.Filters.EstimatedCrossings
	if o := in.Options; o != nil {
		c.AGL, c.Elevation, c.IncludeUnknown = o.AGL, o.Elevation, o.IncludeUnknown
		c.Adaptive, c.Interval, c.Reentry = o.Adaptive, o.Interval, o.Reentry
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if in.Quota.Failures < 0 || in.Quota.Failures > 5 || in.Quota.Budget.Used < 0 {
		return nil, errors.New("Invalid saved request budget")
	}
	return &liveSession{config: c, client: client, tracker: in.Tracker, quota: in.Quota}, nil
}

// The page must commit this reservation before asking the worker to transmit.
func (s *liveSession) reserve(now time.Time) liveResult {
	next := s.quota.Budget.Ready(s.config, now)
	if s.quota.Next.After(next) {
		next = s.quota.Next
	}
	s.reserved = !next.After(now) && s.quota.Budget.Reserve(s.config, now)
	return liveResult{Quota: s.quota, Reserved: s.reserved, WaitMS: max(0, next.Sub(now).Milliseconds())}
}

func (s *liveSession) poll(ctx context.Context) (liveResult, error) {
	if !s.reserved {
		return liveResult{}, errors.New("Live poll has no request reservation")
	}
	s.reserved = false
	snap, err := s.client.Snapshot(ctx, s.config)
	now := time.Now().UTC()
	if err != nil {
		s.tracker.ClearObservations()
		s.quota.Failures = min(5, s.quota.Failures+1)
		wait := core.RetryDelay(core.BaseInterval(s.config), s.quota.Failures, err)
		status := "Live data unavailable (network, browser access, or invalid snapshot)."
		var he core.HTTPError
		if errors.As(err, &he) {
			status = fmt.Sprintf("FlyItalyADSB returned HTTP %d.", he.Code)
			if he.Code == 401 || he.Code == 403 {
				status += " Check the key and its access."
			}
			if he.Code == 429 {
				wait = max(wait, time.Minute)
				status += " Provider rate limit reached."
			}
		}
		s.quota.Next = now.Add(wait)
		return liveResult{Quota: s.quota, Status: status}, nil
	}
	s.quota.Failures = 0
	s.quota.Next = now.Add(core.DesiredInterval(s.config, snap))
	if !snap.At.After(s.tracker.LastSnapshot) {
		return liveResult{Quota: s.quota, Status: "Waiting for a newer provider observation."}, nil
	}
	found := s.tracker.Detect(s.config, snap.Aircraft, snap.At)
	result := liveResult{Quota: s.quota, Tracker: &s.tracker, Status: "Live observations received."}
	s.pending = nil
	for _, sample := range found {
		event := core.Event{Time: snap.At, Sample: sample}
		s.pending = append(s.pending, event)
		result.Flights = append(result.Flights, core.FormatFlight(event))
	}
	return result, nil
}

// Raw encounters are already durable in the page before optional lookups start.
func (s *liveSession) enrich(ctx context.Context) liveResult {
	var result liveResult
	batch, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	for _, event := range s.pending {
		if batch.Err() == nil && time.Since(event.Time) < time.Minute {
			event.Detail = s.client.Lookup(batch, event.Sample.Aircraft)
		}
		result.Flights = append(result.Flights, core.FormatFlight(event))
	}
	s.pending = nil
	return result
}
