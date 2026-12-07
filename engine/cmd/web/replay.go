// The browser supplies chronological snapshots, never precomputed detections.
package main

import (
	"errors"
	"overhead/internal/core"
)

type filters struct {
	Radius, MinAlt, MaxAlt float64
	EstimatedCrossings     bool
}
type request struct {
	Filters   *filters
	Snapshots []core.Snapshot
}
type response struct {
	Filters filters
	Flights []*core.Flight
	Error   string
}

func replay(in request) (response, error) {
	c := core.Defaults()
	c.Lat, c.Lon, c.Configured = 47.6062, -122.3321, true
	if f := in.Filters; f != nil {
		c.Radius, c.MinAlt, c.MaxAlt, c.EstimatedCrossings = f.Radius, f.MinAlt, f.MaxAlt, f.EstimatedCrossings
	}
	if err := c.Validate(); err != nil {
		return response{}, err
	}
	out := response{Filters: filters{c.Radius, c.MinAlt, c.MaxAlt, c.EstimatedCrossings}, Flights: []*core.Flight{}}
	var tracker core.Tracker
	for _, s := range in.Snapshots {
		if !s.At.After(tracker.LastSnapshot) {
			return response{}, errors.New("Snapshots must be chronological")
		}
		for _, a := range tracker.Detect(c, s.Aircraft, s.At) {
			out.Flights = append(out.Flights, core.FormatFlight(core.Event{Time: s.At, Sample: a}))
		}
	}
	return out, nil
}
