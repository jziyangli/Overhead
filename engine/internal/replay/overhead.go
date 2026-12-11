package replay

import (
	"encoding/csv"
	"math/rand"
	"strconv"
	"time"

	"overhead/internal/core"
)

func closestObserved(c core.Config, p *pass) float64 {
	closest := c.Radius
	for _, r := range p.points {
		closest = min(closest, core.Distance(c.Lat, c.Lon, *r.Lat, *r.Lon))
	}
	return closest
}

func compareOverhead(w *csv.Writer, c core.Config, data, opening []report, start time.Time) error {
	policies := []struct {
		name     string
		schedule func(core.Config, core.Snapshot) time.Duration
	}{
		{"straight-track", core.StraightTrackInterval},
		{"near-overhead", core.DesiredInterval},
	}
	data = append(opening, data...)
	for _, center := range []struct {
		name     string
		lat, lon float64
	}{{"Sammamish", 47.616, -122.035}, {"Klahanie Park", parkLat, parkLon}} {
		c.Lat, c.Lon = center.lat, center.lon
		refs := references(c, data)
		bands := map[*pass]int{}
		var total [3]int
		for _, passes := range refs {
			for _, p := range passes {
				d := closestObserved(c, p)
				band := 0
				if d > c.Radius/4 {
					band = 1
				}
				if d > c.Radius*.75 {
					band = 2
				}
				bands[p] = band
				total[band]++
			}
		}
		for _, budget := range []int{15, 90, 180} {
			c.Interval = budget
			for seed := 0; seed <= 64; seed++ {
				var opts trial
				if seed > 0 {
					rng := rand.New(rand.NewSource(int64(seed) + start.Unix()))
					opts.phase = time.Duration(rng.Intn(budget)) * time.Second
					opts.outageLength = time.Duration(30+rng.Intn(571)) * time.Second
					opts.outageAt = time.Duration(rng.Intn(21600-int(opts.outageLength.Seconds())+1)) * time.Second
				}
				for _, outage := range []bool{false, true} {
					if seed == 0 && outage {
						continue
					}
					o := opts
					if !outage {
						o.outageLength = 0
					}
					for _, policy := range policies {
						o.schedule = policy.schedule
						s, _ := simulate(c, data, refs, start, o, nil)
						var hits [3]int
						var latency []float64
						for p := range s.matched {
							hits[bands[p]]++
							if bands[p] == 0 {
								latency = append(latency, s.matchedLatency[p])
							}
						}
						row := []string{start.Format("2006-01-02"), center.name, strconv.Itoa(budget), strconv.Itoa(seed), strconv.FormatBool(outage), policy.name}
						for _, n := range []int{total[0], total[1], total[2], hits[0], hits[1], hits[2], s.requests, s.fp, s.dups} {
							row = append(row, strconv.Itoa(n))
						}
						if err := w.Write(append(row, percentile(latency, .5))); err != nil {
							return err
						}
					}
				}
			}
		}
	}
	return nil
}
