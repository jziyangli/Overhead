// Evaluate authorized flight-instance records offline before enabling a live
// service. Input is one normalized observation and its candidates on stdin.
package main

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"time"

	"overhead/internal/core"
)

type observation struct {
	Hex, Registration, Callsign string
	At                          time.Time
	Lat, Lon                    *float64
	// Optional independent evidence from a continuous observed departure track.
	ObservedOrigin string
}

type candidate struct {
	Provider, InstanceID, Hex, Registration           string
	OperatingCallsign, OperatingIATA, MarketingNumber string
	Origin, FiledDestination, Status                  string
	ActualTakeoff, PositionTime                       time.Time
	Lat, Lon                                          *float64
}

func norm(value string) string { return strings.ToUpper(strings.TrimSpace(value)) }
func validPoint(lat, lon *float64) bool {
	return lat != nil && lon != nil && math.Abs(*lat) <= 90 && math.Abs(*lon) <= 180
}
func airport(code string) bool {
	if len(code) != 3 && len(code) != 4 {
		return false
	}
	for _, c := range code {
		if c < 'A' || c > 'Z' {
			return false
		}
	}
	return true
}

func consistent(obs observation, c candidate) bool {
	if c.Provider == "" || c.InstanceID == "" || c.Status != "airborne" || c.ActualTakeoff.IsZero() || obs.At.Before(c.ActualTakeoff) || obs.At.Sub(c.ActualTakeoff) > 24*time.Hour {
		return false
	}
	// The data must have been available by the time of the observation.
	lag := obs.At.Sub(c.PositionTime)
	if lag < 0 || lag > 90*time.Second || c.PositionTime.Before(c.ActualTakeoff) {
		return false
	}
	if !validPoint(obs.Lat, obs.Lon) || !validPoint(c.Lat, c.Lon) {
		return false
	}
	if core.Distance(*obs.Lat, *obs.Lon, *c.Lat, *c.Lon) > 1+750*1.15077945*lag.Hours() {
		return false
	}
	hex := core.Identity(obs.Hex)
	if hex == "" || strings.HasPrefix(hex, "~") {
		return false
	}
	if c.Hex != "" && core.Identity(c.Hex) != hex {
		return false
	}
	reg := norm(obs.Registration)
	if reg != "" && c.Registration != "" && reg != norm(c.Registration) {
		return false
	}
	if c.Hex == "" && (reg == "" || reg != norm(c.Registration)) {
		return false
	}
	call := norm(obs.Callsign)
	if call == "" || (call != norm(c.OperatingCallsign) && call != norm(c.OperatingIATA)) {
		return false
	}
	if !airport(c.Origin) || !airport(c.FiledDestination) {
		return false
	}
	return obs.ObservedOrigin == "" || obs.ObservedOrigin == c.Origin
}

type result struct {
	Status                                         string
	Provider, InstanceID, Origin, FiledDestination string `json:",omitempty"`
}

func match(obs observation, records []candidate) result {
	answer := result{Status: "unavailable"}
	for _, r := range records {
		if !consistent(obs, r) {
			continue
		}
		proposed := result{"provider-reported airborne itinerary", r.Provider, r.InstanceID, r.Origin, r.FiledDestination}
		if answer.InstanceID != "" && answer != proposed {
			return result{Status: "ambiguous"}
		}
		answer = proposed
	}
	// A separate cancellation, diversion, or contradictory record for the
	// same leg invalidates a nominal match even if the other record is stale.
	if answer.InstanceID != "" {
		for _, r := range records {
			if r.Provider == answer.Provider && r.InstanceID == answer.InstanceID && (!consistent(obs, r) || r.Origin != answer.Origin || r.FiledDestination != answer.FiledDestination) {
				return result{Status: "contradictory"}
			}
		}
	}
	return answer
}
func main() {
	var packet struct {
		Observation observation
		Candidates  []candidate
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 2<<20+1))
	if err != nil || len(data) > 2<<20 || json.Unmarshal(data, &packet) != nil {
		fmt.Fprintln(os.Stderr, "Invalid flight-instance evaluation input")
		os.Exit(2)
	}
	if err := json.NewEncoder(os.Stdout).Encode(match(packet.Observation, packet.Candidates)); err != nil {
		os.Exit(1)
	}
}
