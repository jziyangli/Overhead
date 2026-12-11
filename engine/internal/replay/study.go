package replay

import (
	"encoding/csv"
	"fmt"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"overhead/internal/core"
)

// Klahanie Park Master Plan coordinates, Washington SEPA record 202202668.
const parkLat, parkLon = 47.576470, -122.006670

func includesFix(p *pass, from, to int64) bool {
	i := sort.Search(len(p.points), func(i int) bool { return p.points[i].MS >= from })
	return i < len(p.points) && p.points[i].MS <= to
}

// The reference is available only to this post-run audit. Probe an isolated
// tracker to distinguish a rejected pair from a valid but suppressed repeat.
func auditPass(c core.Config, p *pass, id string, frames []poll) (index, pairs int, reason string) {
	first := time.UnixMilli(p.points[0].MS)
	index = sort.Search(len(frames), func(i int) bool { return !frames[i].at.Before(first) })
	reason = "no consecutive aircraft fixes bracket a reference observation"
	for i, frame := range frames {
		b, ok := frame.selected[id]
		if !ok {
			continue
		}
		if _, inside := core.Qualify(c, b.Aircraft); inside && includesFix(p, b.MS, b.MS) {
			return i, pairs, "in-radius fix sampled; repeat suppressed"
		}
		if i == 0 {
			continue
		}
		prev := frames[i-1]
		a, ok := prev.selected[id]
		if !ok || !includesFix(p, a.MS, b.MS) {
			continue
		}
		pairs++
		var probe core.Tracker
		probe.Detect(c, []core.Aircraft{a.Aircraft}, prev.at)
		got := probe.Detect(c, []core.Aircraft{b.Aircraft}, frame.at)
		if len(got) > 0 && got[0].Estimated {
			return i, pairs, "eligible estimate; repeat suppressed"
		}
		if pairs == 1 {
			index = i
			switch {
			case b.MS-a.MS > 180000:
				reason = "fix separation exceeds 180 s"
			case *a.SeenPos > 15 || *b.SeenPos > 15:
				reason = "endpoint position older than 15 s"
			case a.Speed == nil || b.Speed == nil || a.Track == nil || b.Track == nil:
				reason = "missing speed or track"
			case math.Abs(*a.Speed-*b.Speed) > math.Max(20, .15*(*a.Speed+*b.Speed)/2):
				reason = "endpoint speed change exceeds tolerance"
			default:
				reason = "pair rejected by trajectory or altitude checks"
			}
		}
	}
	return
}

func decimal(v float64) string { return strconv.FormatFloat(v, 'f', 2, 64) }
func rangeMi(c core.Config, r report) string {
	if r.Lat == nil {
		return ""
	}
	return decimal(core.Distance(c.Lat, c.Lon, *r.Lat, *r.Lon))
}
func writeMisses(w *csv.Writer, c core.Config, data []report, start time.Time) {
	refs := references(c, data)
	var frames []poll
	s, _ := simulate(c, data, refs, start, trial{schedule: core.StraightTrackInterval}, &frames)
	revised, _ := simulate(c, data, refs, start, trial{}, nil)
	var rows [][]string
	for id, passes := range refs {
		for _, p := range passes {
			if s.matched[p] {
				continue
			}
			i, pairs, reason := auditPass(c, p, id, frames)
			first := p.points[0].MS
			row := []string{time.UnixMilli(first).UTC().Format(time.RFC3339Nano), strconv.Itoa(len(p.points)), decimal(float64(p.lastMS()-first) / 1000), reason, strconv.Itoa(pairs), decimal(closestObserved(c, p))}
			fields := make([]string, 9)
			if i > 0 && i < len(frames) {
				before, after := frames[i-1], frames[i]
				a, b := before.selected[id], after.selected[id]
				fields[0] = before.at.UTC().Format("15:04:05.000")
				fields[1] = after.at.UTC().Format("15:04:05.000")
				fields[2] = decimal(after.at.Sub(before.at).Seconds())
				fields[3] = decimal(before.requested.Seconds())
				fields[4] = rangeMi(c, a)
				fields[5] = rangeMi(c, b)
				if a.Lat != nil && b.Lat != nil {
					fields[6] = decimal(float64(b.MS-a.MS) / 1000)
					if a.Track != nil && b.Track != nil {
						fields[7] = decimal(math.Abs(math.Remainder(*a.Track-*b.Track, 360)))
					}
				}
				if a.Lat != nil {
					fields[8] = decimal(core.StraightTrackInterval(c, core.Snapshot{Aircraft: []core.Aircraft{a.Aircraft}, At: before.at}).Seconds())
				}
			}
			rows = append(rows, append(append(row, fields...), strconv.FormatBool(revised.matched[p])))
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i][0] < rows[j][0] })
	for _, r := range rows {
		w.Write(r)
	}
}

func compareOpening(w *csv.Writer, c core.Config, data, opening []report, start time.Time, center string) error {
	original := references(c, data)
	options := trial{schedule: core.StraightTrackInterval}
	baseline, _ := simulate(c, data, original, start, options, nil)
	seeded := append(append(make([]report, 0, len(opening)+len(data)), opening...), data...)
	refs := references(c, seeded)
	warm, _ := simulate(c, seeded, refs, start, options, nil)
	total, retained, gained, lost, early := 0, 0, 0, 0, 0
	for id, passes := range original {
		for _, p := range passes {
			total++
			first := p.points[0].MS
			found := false
			for _, q := range refs[id] {
				if includesFix(q, first, first) {
					found = true
					if warm.matched[q] {
						retained++
						if !baseline.matched[p] {
							gained++
							if first < start.Add(6*time.Minute).UnixMilli() {
								early++
							}
						}
					} else if baseline.matched[p] {
						lost++
					}
					break
				}
			}
			if !found {
				return fmt.Errorf("original reference encounter lost during opening comparison")
			}
		}
	}
	row := []string{start.Format("2006-01-02"), center}
	for _, n := range []int{total, baseline.hits, retained, gained, lost, early, warm.hits - retained, warm.fp, warm.dups, warm.requests} {
		row = append(row, strconv.Itoa(n))
	}
	return w.Write(row)
}

func runStudy(mode string, paths []string) error {
	w := csv.NewWriter(os.Stdout)
	switch mode {
	case "budget":
		w.Write(budgetStudyHeader)
	case "overhead":
		w.Write([]string{"day", "center", "budget_s", "seed", "outage", "policy", "inner_ref", "mid_ref", "edge_ref", "inner_hits", "mid_hits", "edge_hits", "requests", "unmatched", "duplicates", "inner_latency_p50_s"})
	case "sammamish-misses":
		w.Write([]string{"first_inside_utc", "inside_fixes", "first_to_last_inside_s", "finding", "bracketing_pairs", "closest_observed_mi", "poll_before_utc", "poll_after_utc", "poll_gap_s", "scheduler_requested_s", "before_mi", "after_mi", "fix_gap_s", "track_change_deg", "aircraft_only_requested_s", "matched_by_near_overhead_scheduler"})
	case "klahanie", "cerritos":
		header := []string{"day", "seed", "budget_s", "phase_s", "outage_at_s", "outage_s", "reference", "matched", "false_positive", "duplicates", "requests", "estimates"}
		if mode == "cerritos" {
			header = append(header, "radius_mi", "inner_reference", "inner_matched", "latency_p50_s", "latency_p95_s")
		}
		w.Write(header)
	case "quiet-cap":
		w.Write([]string{"day", "center", "quiet_cap_s", "matched", "gained_vs_baseline", "lost_vs_baseline", "false_positive", "duplicates", "requests"})
	case "opening":
		w.Write([]string{"day", "center", "original_reference", "baseline_matched", "warm_matched_original", "gained", "lost", "gained_in_first_6_min", "additional_opening_only_hits", "warm_false_positive", "warm_duplicates", "warm_requests"})
	default:
		return fmt.Errorf("unknown study %q", mode)
	}
	for _, path := range paths {
		data, err := load(path)
		if err != nil {
			return err
		}
		start := time.UnixMilli(data[0].MS).UTC().Truncate(time.Hour)
		c := core.Defaults()
		c.Provider = "adsb.fi"
		c.Adaptive = true
		c.EstimatedCrossings = true
		c.Radius = 2
		c.Interval = 180
		var opening []report
		if mode == "opening" || mode == "klahanie" || mode == "cerritos" || mode == "overhead" || mode == "budget" {
			opening, err = load(filepath.Join(filepath.Dir(path), start.Format("2006-01-02")+"-opening.jsonl"))
			if err != nil {
				return err
			}
			for _, r := range opening {
				age := start.UnixMilli() - r.MS
				if age < 0 || age > 30000 {
					return fmt.Errorf("opening fix outside freshness window")
				}
			}
		}
		if mode == "budget" {
			if err := compareBudget(w, c, data, opening, start); err != nil {
				return err
			}
			continue
		}
		if mode == "overhead" {
			if err := compareOverhead(w, c, data, opening, start); err != nil {
				return err
			}
			continue
		}
		if mode == "quiet-cap" || mode == "opening" {
			for _, center := range []struct {
				name     string
				lat, lon float64
			}{{"Sammamish", 47.616, -122.035}, {"Klahanie Park", parkLat, parkLon}} {
				c.Lat, c.Lon = center.lat, center.lon
				if mode == "opening" {
					if err := compareOpening(w, c, data, opening, start, center.name); err != nil {
						return err
					}
					continue
				}
				refs := references(c, data)
				var base score
				for _, capSec := range []int{360, 270, 180} {
					s, _ := simulate(c, data, refs, start, trial{quietCap: time.Duration(capSec) * time.Second, schedule: core.StraightTrackInterval}, nil)
					if capSec == 360 {
						base = s
					}
					gained, lost := 0, 0
					for p := range s.matched {
						if !base.matched[p] {
							gained++
						}
					}
					for p := range base.matched {
						if !s.matched[p] {
							lost++
						}
					}
					w.Write([]string{start.Format("2006-01-02"), center.name, strconv.Itoa(capSec), strconv.Itoa(s.hits), strconv.Itoa(gained), strconv.Itoa(lost), strconv.Itoa(s.fp), strconv.Itoa(s.dups), strconv.Itoa(s.requests)})
				}
			}
			continue
		}
		if mode == "sammamish-misses" {
			c.Lat = 47.616
			c.Lon = -122.035
			writeMisses(w, c, data, start)
			continue
		}
		c.Lat = parkLat
		c.Lon = parkLon
		radii := []float64{2}
		if mode == "cerritos" {
			// Lower San Gabriel River Watershed Management Program, table 3-6.
			c.Lat, c.Lon = 33.8787, -118.0498
			radii = []float64{.5, 1, 2, 5}
		}
		if err := writeTimingTrials(w, c, append(opening, data...), start, radii, mode == "cerritos"); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

func writeTimingTrials(w *csv.Writer, c core.Config, data []report, start time.Time, radii []float64, current bool) error {
	schedule := core.StraightTrackInterval
	if current {
		schedule = core.DesiredInterval
	}
	for _, radius := range radii {
		c.Radius = radius
		refs := references(c, data)
		inner := make(map[*pass]bool)
		total := 0
		for _, passes := range refs {
			total += len(passes)
			if current {
				for _, p := range passes {
					if closestObserved(c, p) <= c.Radius/4 {
						inner[p] = true
					}
				}
			}
		}
		for _, budget := range []int{15, 90, 180} {
			c.Interval = budget
			write := func(seed int, opts trial) error {
				opts.schedule = schedule
				s, _ := simulate(c, data, refs, start, opts, nil)
				row := []string{start.Format("2006-01-02")}
				for _, n := range []int{seed, budget, int(opts.phase.Seconds()), int(opts.outageAt.Seconds()), int(opts.outageLength.Seconds()), total, s.hits, s.fp, s.dups, s.requests, s.estimated} {
					row = append(row, strconv.Itoa(n))
				}
				if current {
					hits := 0
					for p := range s.matched {
						if inner[p] {
							hits++
						}
					}
					row = append(row, strconv.FormatFloat(radius, 'f', -1, 64), strconv.Itoa(len(inner)), strconv.Itoa(hits), percentile(s.latency, .5), percentile(s.latency, .95))
				}
				return w.Write(row)
			}
			if err := write(0, trial{}); err != nil {
				return err
			}
			for seed := 1; seed <= 64; seed++ {
				rng := rand.New(rand.NewSource(int64(seed) + start.Unix()))
				opts := trial{phase: time.Duration(rng.Intn(budget)) * time.Second}
				if err := write(seed, opts); err != nil {
					return err
				}
				opts.outageLength = time.Duration(30+rng.Intn(571)) * time.Second
				opts.outageAt = time.Duration(rng.Intn(21600-int(opts.outageLength.Seconds())+1)) * time.Second
				if err := write(seed, opts); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
