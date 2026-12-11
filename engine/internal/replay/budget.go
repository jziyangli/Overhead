package replay

import (
	"encoding/csv"
	"math"
	"math/rand"
	"strconv"
	"time"

	"overhead/internal/core"
)

var budgetStudyHeader = []string{"day", "center", "seed", "outage_s", "policy", "requests", "rows_returned", "reference", "matched", "inner_reference", "inner_matched", "unmatched", "duplicates", "latency_p50_s", "inner_latency_p50_s", "april_close_pass"}

// A regional history response can arrive long after a valid observed fix.
// Apply the tracker at observation time and score delivery at response time.
// Each aircraft has its own chronological input and keeps its encounter state.
type batchDetector struct {
	trackers map[string]*core.Tracker
}

func (b *batchDetector) consume(c core.Config, rows []report, now time.Time, window time.Duration, refs map[string][]*pass, s *score, streamStart time.Time) {
	if b.trackers == nil {
		b.trackers = make(map[string]*core.Tracker)
	}
	// Only the alert circle and a one-mile margin need to return history.
	// The margin supplies outside observations for re-entry.
	evidence := c
	evidence.EstimatedCrossings = false
	for _, r := range rows {
		at := time.UnixMilli(r.MS)
		if at.After(now) || at.Before(now.Add(-window)) || core.Distance(c.Lat, c.Lon, *r.Lat, *r.Lon) > c.Radius+1 {
			continue
		}
		s.rowsReturned++
		tracker := b.trackers[r.Hex]
		if tracker == nil {
			tracker = &core.Tracker{}
			b.trackers[r.Hex] = tracker
		}
		// A delayed history batch reports real positions. Sparse asynchronous
		// reports alone cannot establish a two-endpoint estimate in this model.
		delivery := now
		if !streamStart.IsZero() {
			delivery = at
			if delivery.Before(streamStart) {
				delivery = streamStart
			}
		}
		for _, event := range tracker.Detect(evidence, []core.Aircraft{r.Aircraft}, at) {
			s.record(event, delivery, r, report{}, refs[r.Hex], c)
		}
	}
}

// A quiet refresh can spot new arrivals and turns. Reserve enough credit for
// at least one additional request after the refresh.
func reserveRefresh(c core.Config, snapshot core.Snapshot, _ map[string]report, budget core.Budget, wait time.Duration) time.Duration {
	base := core.BaseInterval(c)
	if wait != core.QuietInterval(c) || len(snapshot.Aircraft) == 0 {
		return wait
	}
	refill := time.Duration(math.Ceil(max(0, 2-budget.Tokens)*base.Seconds())) * time.Second
	return min(wait, max(base, refill))
}

// If a reachable aircraft could turn before the regular quiet poll, spend
// one early sample to check for a turn with a second request still in reserve.
func reachableRefresh(c core.Config, snapshot core.Snapshot, _ map[string]report, budget core.Budget, wait time.Duration) time.Duration {
	quiet := core.QuietInterval(c)
	if wait != quiet {
		return wait
	}
	base := core.BaseInterval(c)
	refill := time.Duration(math.Ceil(max(0, 2-budget.Tokens)*base.Seconds())) * time.Second
	for _, a := range snapshot.Aircraft {
		if a.Speed == nil || *a.Speed < 60 || *a.Speed > 750 || a.SeenPos == nil || *a.SeenPos > 15 || string(a.Baro) == `"ground"` {
			continue
		}
		d := core.Distance(c.Lat, c.Lon, *a.Lat, *a.Lon)
		const milesPerNM = 1.15077945
		reach := max(0, d-c.Radius/4) / (*a.Speed * milesPerNM / 3600)
		if reach > quiet.Seconds() {
			continue
		}
		// Allow for aging and speed changes. Avoid shifting routine quiet
		// checks to the base interval when an aircraft is already nearby.
		probe := time.Duration(reach-*a.SeenPos-30) * time.Second
		wait = min(wait, max(4*base/3, refill, probe))
	}
	return wait
}

func relativePosition(c core.Config, a core.Aircraft) (east, north float64) {
	lat, aircraftLat := c.Lat*math.Pi/180, *a.Lat*math.Pi/180
	dlon := (*a.Lon - c.Lon) * math.Pi / 180
	d := core.Distance(c.Lat, c.Lon, *a.Lat, *a.Lon)
	bearing := math.Atan2(math.Sin(dlon)*math.Cos(aircraftLat), math.Cos(lat)*math.Sin(aircraftLat)-math.Sin(lat)*math.Cos(aircraftLat)*math.Cos(dlon))
	return d * math.Sin(bearing), d * math.Cos(bearing)
}

// Use a short constant-turn projection to time requests. Repeated, old or
// widely separated observations cannot establish a usable turn rate.
func turnProjection(c core.Config, snapshot core.Snapshot, previous map[string]report, _ core.Budget, wait time.Duration) time.Duration {
	for _, a := range snapshot.Aircraft {
		old, ok := previous[a.Hex]
		if !ok || old.Track == nil || a.Track == nil || a.Speed == nil || *a.Speed < 15 || *a.Speed > 750 || a.SeenPos == nil || *a.SeenPos > 15 || string(a.Baro) == `"ground"` {
			continue
		}
		const milePerNM = 1.15077945
		seconds := float64(snapshot.At.UnixMilli()-old.MS)/1000 - *a.SeenPos
		if seconds < 5 || seconds > 90 {
			continue
		}
		rate := math.Remainder(*a.Track-*old.Track, 360) / seconds
		if math.Abs(rate) < .1 || math.Abs(rate) > 3 {
			continue
		}
		east, north := relativePosition(c, a)
		speed := *a.Speed * milePerNM / 3600
		for t := 5; t <= 120; t += 5 {
			heading := (*a.Track + rate*min(float64(t)-2.5, 45)) * math.Pi / 180
			east += 5 * speed * math.Sin(heading)
			north += 5 * speed * math.Cos(heading)
			if math.Hypot(east, north) <= c.Radius*.75 {
				wait = min(wait, time.Duration(max(10, t-int(*a.SeenPos)))*time.Second)
				break
			}
		}
	}
	return wait
}

func compareBudget(w *csv.Writer, c core.Config, data, opening []report, start time.Time) error {
	type policy struct {
		name  string
		trial trial
		fixed bool
	}
	policies := []policy{
		{name: "current"},
		{name: "wider-2x", trial: trial{searchScale: 2}},
		{name: "reserve-refresh", trial: trial{adjust: reserveRefresh}},
		{name: "reachable-refresh", trial: trial{adjust: reachableRefresh}},
		{name: "turn-projection", trial: trial{adjust: turnProjection}},
		{name: "even-spacing", fixed: true, trial: trial{fixedOutage: true}},
		{name: "fixed-180", fixed: true, trial: trial{fixedOutage: true}},
		{name: "alternating-180", fixed: true, trial: trial{fixedOutage: true, alternate: true}},
		{name: "regional-history-180", trial: trial{history: 180 * time.Second}},
		{name: "regional-history-360", trial: trial{history: 360 * time.Second}},
		{name: "continuous-reference", trial: trial{stream: true}},
	}
	for _, center := range []struct {
		name     string
		lat, lon float64
	}{{"Sammamish", 47.616, -122.035}, {"Klahanie Park", parkLat, parkLon}} {
		c.Lat, c.Lon = center.lat, center.lon
		inputs := append(append(make([]report, 0, len(opening)+len(data)), opening...), data...)
		refs := references(c, inputs)
		inner := map[*pass]bool{}
		var closePass *pass
		var total int
		for _, passes := range refs {
			for _, p := range passes {
				total++
				if closestObserved(c, p) <= c.Radius/4 {
					inner[p] = true
				}
				if center.name == "Sammamish" && p.points[0].MS == 1743542200440 {
					closePass = p
				}
			}
		}
		for seed := 0; seed <= 32; seed++ {
			rng := rand.New(rand.NewSource(start.Unix() + int64(seed)))
			phase := time.Duration(rng.Intn(c.Interval)) * time.Second
			outage := time.Duration(180+rng.Intn(421)) * time.Second
			outageAt := time.Duration(rng.Intn(21600-int(outage.Seconds())+1)) * time.Second
			if seed == 0 {
				phase = 0
			}
			for _, duration := range []time.Duration{0, outage} {
				if seed == 0 && duration > 0 {
					continue
				}
				var currentRequests int
				for _, p := range policies {
					opts := p.trial
					if opts.stream && seed != 0 {
						continue
					}
					opts.phase, opts.outageAt, opts.outageLength = phase, outageAt, duration
					c.Adaptive = !p.fixed
					opts.schedule = core.DesiredInterval
					if p.name == "even-spacing" {
						spacing := time.Duration(math.Ceil(float64(6*time.Hour-phase) / float64(currentRequests)))
						opts.schedule = func(core.Config, core.Snapshot) time.Duration { return spacing }
					}
					s, _ := simulate(c, inputs, refs, start, opts, nil)
					if p.name == "current" {
						currentRequests = s.requests
					}
					var innerLatency []float64
					for encounter := range s.matched {
						if inner[encounter] {
							innerLatency = append(innerLatency, s.matchedLatency[encounter])
						}
					}
					row := []string{start.Format("2006-01-02"), center.name, strconv.Itoa(seed), strconv.Itoa(int(duration.Seconds())), p.name}
					for _, n := range []int{s.requests, s.rowsReturned, total, s.hits, len(inner), len(innerLatency), s.fp, s.dups} {
						row = append(row, strconv.Itoa(n))
					}
					focus := ""
					if closePass != nil {
						focus = strconv.FormatBool(s.matched[closePass])
					}
					if err := w.Write(append(row, percentile(s.latency, .5), percentile(innerLatency, .5), focus)); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}
