package core

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"strings"
	"time"
)

const HistoryProvider = "flyitalyadsb.com"

func (c Config) DepartureKey() string {
	if c.Provider == HistoryProvider {
		return c.APIKey
	}
	return c.HistoryKey
}

func (c *Client) historyURL() string {
	if c.HistoryBase != "" {
		return c.HistoryBase
	}
	return "https://api.flyitalyadsb.com/v2"
}

type ReportedDeparture struct {
	Airport             string
	FirstSeen, LastSeen time.Time
}

// The free observed-flight log is built overnight. Its airport comes from
// the provider's observation of this particular leg, never a callsign route.
func (c *Client) PastDeparture(ctx context.Context, key, hex, call, reg string, at, now time.Time, reserve func() error) (*ReportedDeparture, error) {
	id := Identity(hex)
	day := at.UTC().Truncate(24 * time.Hour)
	today := now.UTC().Truncate(24 * time.Hour)
	oldest := today.AddDate(0, 0, -7)
	call, reg = strings.TrimSpace(call), strings.TrimSpace(reg)
	if key == "" || len(id) != 6 || (call == "" && reg == "") || day.Before(oldest) || !day.Before(today) {
		return nil, nil
	}
	start := day.AddDate(0, 0, -1)
	if start.Before(oldest) {
		start = oldest
	}
	var log struct {
		Count   *int
		Flights []struct {
			ICAO, R, Callsign string
			First             int64 `json:"first_seen"`
			Last              int64 `json:"last_seen"`
			From              *struct {
				Airport, Seen string
				Time          int64
				Near          bool
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := reserve(); err != nil {
		return nil, err
	}
	path := c.historyURL() + "/flights/icao/" + id + "?from=" + start.Format("2006-01-02") + "&to=" + day.Format("2006-01-02")
	if err := c.get(ctx, path, &log, key); err != nil {
		return nil, err
	}
	if log.Count == nil || *log.Count != len(log.Flights) {
		return nil, errors.New("incomplete flight log")
	}
	var result *ReportedDeparture
	for _, leg := range log.Flights {
		if leg.First >= at.Unix() || leg.Last <= at.Unix() {
			continue
		}
		if result != nil || Identity(leg.ICAO) != id || leg.First <= 0 || leg.Last > now.Unix() || leg.Last-leg.First > 86400 ||
			leg.From == nil || leg.From.Near || (leg.From.Seen != "ground" && leg.From.Seen != "low") ||
			leg.From.Time <= 0 || leg.From.Time > at.Unix() || math.Abs(float64(leg.From.Time-leg.First)) > 600 {
			return nil, nil
		}
		checkCall := call != "" && leg.Callsign != ""
		checkReg := reg != "" && leg.R != ""
		if (!checkCall && !checkReg) || (checkCall && !strings.EqualFold(call, strings.TrimSpace(leg.Callsign))) ||
			(checkReg && !strings.EqualFold(reg, strings.TrimSpace(leg.R))) {
			return nil, nil
		}
		code := strings.ToUpper(strings.TrimSpace(leg.From.Airport))
		if len(code) < 3 || len(code) > 5 || strings.Trim(code, "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789") != "" ||
			strings.Trim(code, "0123456789") == "" || code == "ZZZZ" || code == "UNK" || code == "XXX" {
			return nil, nil
		}
		result = &ReportedDeparture{code, time.Unix(leg.First, 0).UTC(), time.Unix(leg.Last, 0).UTC()}
	}
	return result, nil
}

type dailyTrack struct {
	ICAO      string
	Reg       string `json:"r"`
	Timestamp float64
	Trace     []json.RawMessage
}

var invalidTrack = errors.New("inconsistent aircraft history")

// Readsb trace rows use offsets in seconds. Metadata is sparse and a leg
// boundary (bit 1) terminates the preceding identity and departure chain.
type trackPoint struct {
	at       time.Time
	aircraft Aircraft
	newLeg   bool
}

func (d dailyTrack) points(ctx context.Context, day, cutoff time.Time, sighting Aircraft) ([]trackPoint, error) {
	if Identity(d.ICAO) != Identity(sighting.Hex) || d.Timestamp <= 0 || d.Trace == nil ||
		(d.Reg != "" && sighting.Reg != "" && !strings.EqualFold(strings.TrimSpace(d.Reg), strings.TrimSpace(sighting.Reg))) {
		return nil, invalidTrack
	}
	var result []trackPoint
	zero := 0.0
	for _, raw := range d.Trace {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var offset *float64
		var flags *int
		var info struct{ Flight string }
		a := Aircraft{Hex: d.ICAO, Reg: d.Reg, SeenPos: &zero}
		fields := []any{&offset, &a.Lat, &a.Lon, &a.Baro, &a.Speed, &a.Track, &flags, &a.Climb, &info, nil, &a.Geom}
		if json.Unmarshal(raw, &fields) != nil || len(fields) < 8 || offset == nil || flags == nil || *flags < 0 {
			return nil, invalidTrack
		}
		at := time.UnixMilli(int64(math.Round((d.Timestamp + *offset) * 1000))).UTC()
		if at.Before(day) || !at.Before(day.Add(24*time.Hour)) || at.After(cutoff) {
			continue
		}
		if !validPosition(a) || (len(result) > 0 && at.Before(result[len(result)-1].at)) {
			return nil, invalidTrack
		}
		a.Flight = strings.TrimSpace(info.Flight)
		if len(result) > 0 {
			last := result[len(result)-1]
			if *flags&2 != 0 || at.Sub(last.at) > 90*time.Second {
				result = result[:0]
			} else if a.Flight == "" {
				a.Flight = last.aircraft.Flight
			}
		}
		if string(a.Baro) == `"ground"` {
			result = result[:0]
		}
		if *flags&8 != 0 && string(a.Baro) != `"ground"` {
			// A geometric-only sample cannot be compared with pressure altitude.
			a.Baro = nil
		}
		result = append(result, trackPoint{at, a, *flags&2 != 0})
	}
	return result, nil
}

// Fetch only the sighted aircraft. A date boundary may split a continuous
// climb, but a later landing or tracking gap makes the older page irrelevant.
func (c *Client) TrackOrigin(ctx context.Context, key string, event Event, reserve func() error) (string, error) {
	a := event.Sample.Aircraft
	id := Identity(a.Hex)
	if key == "" || len(id) != 6 || !validPosition(a) || event.Sample.Estimated || event.Sample.InferredOrigin != "" ||
		(strings.TrimSpace(a.Flight) == "" && strings.TrimSpace(a.Reg) == "") {
		return "", nil
	}
	at := event.Time.Add(-time.Duration(*a.SeenPos * float64(time.Second))).UTC()
	day := at.Truncate(24 * time.Hour)
	load := func(date time.Time) ([]trackPoint, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := reserve(); err != nil {
			return nil, err
		}
		var data dailyTrack
		err := c.get(ctx, c.historyURL()+"/history/"+id+"/"+date.Format("2006-01-02"), &data, key)
		if err != nil {
			return nil, err
		}
		return data.points(ctx, date, at, a)
	}
	points, err := load(day)
	if err != nil || len(points) == 0 {
		return "", err
	}
	if at.Sub(points[len(points)-1].at) > 90*time.Second {
		return "", nil
	}
	if !points[0].newLeg && points[0].at.Sub(day) <= 90*time.Second && string(points[0].aircraft.Baro) != `"ground"` {
		older, err := load(day.Add(-24 * time.Hour))
		if err != nil {
			return "", err
		}
		points = append(older, points...)
	}
	var evidence departureEvidence
	var previous time.Time
	for _, p := range points {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		firstFix := previous.IsZero() || p.newLeg || p.at.Sub(previous) > 90*time.Second
		if firstFix {
			evidence = departureEvidence{}
		}
		evidence, _ = updateDeparture(evidence, p.aircraft, p.at, firstFix)
		previous = p.at
	}
	if !evidence.confirmedClimb || at.Sub(previous) > 90*time.Second ||
		Distance(evidence.lat, evidence.lon, *a.Lat, *a.Lon) > .25+750*milesPerNM*at.Sub(previous).Hours() {
		return "", nil
	}
	// The archive must also agree with an independent identifier at the sighting.
	call, reg := strings.ToUpper(strings.TrimSpace(a.Flight)), strings.ToUpper(strings.TrimSpace(a.Reg))
	if call != "" && evidence.callsign != "" && call != evidence.callsign {
		return "", nil
	}
	if (call != "" && call == evidence.callsign) || (reg != "" && reg == evidence.reg) {
		return evidence.runway.airport, nil
	}
	return "", nil
}
