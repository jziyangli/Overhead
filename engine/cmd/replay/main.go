// Offline replay of regional ADS-B Exchange evaluation traces. The scheduler
// receives only reports available at its simulated request time.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"time"

	"overhead/internal/core"
)

type report struct {
	core.Aircraft
	MS int64
}

type pass struct {
	points                    []report
	turn, climb, descend, gap bool
}

func (p *pass) lastMS() int64 { return p.points[len(p.points)-1].MS }

func references(c core.Config, data []report) map[string][]*pass {
	out := map[string][]*pass{}
	last := map[string]report{}
	for _, r := range data {
		prev, ok := last[r.Hex]
		last[r.Hex] = r
		if _, inside := core.Qualify(c, r.Aircraft); !inside {
			continue
		}
		group := out[r.Hex]
		if len(group) == 0 || r.MS-group[len(group)-1].lastMS() >= int64(c.Reentry)*60000 {
			group = append(group, &pass{})
			out[r.Hex] = group
		}
		p := group[len(group)-1]
		p.points = append(p.points, r)
		if !ok {
			continue
		}
		seconds := float64(r.MS-prev.MS) / 1000
		if seconds > 30 {
			p.gap = true
			continue
		}
		if seconds <= 0 {
			continue
		}
		if r.Track != nil && prev.Track != nil {
			change := math.Abs(math.Mod(*r.Track-*prev.Track+540, 360) - 180)
			p.turn = p.turn || change >= 5
		}
		var a, b float64
		if json.Unmarshal(prev.Baro, &a) == nil && json.Unmarshal(r.Baro, &b) == nil && string(prev.Baro) != "null" && string(r.Baro) != "null" {
			rate := (b - a) * 60 / seconds
			p.climb = p.climb || rate >= 500
			p.descend = p.descend || rate <= -500
		}
	}
	return out
}

// A fixed data cursor makes future records inaccessible to the poller. Scoring
// uses reference observations only after Detect and DesiredInterval return.
type feed struct {
	data        []report
	cursor      int
	latest      map[string]report
	searchScale float64
}

func (f *feed) snapshot(c core.Config, now time.Time) ([]core.Aircraft, map[string]report) {
	for f.cursor < len(f.data) && f.data[f.cursor].MS <= now.UnixMilli() {
		r := f.data[f.cursor]
		f.latest[r.Hex] = r
		f.cursor++
	}
	var planes []core.Aircraft
	selected := map[string]report{}
	search := (math.Ceil(core.SearchRadius(c)/1.15077945) + 1) * 1.15077945
	if f.searchScale > 0 {
		search = min(250*1.15077945, search*f.searchScale)
	}
	for id, r := range f.latest {
		age := float64(now.UnixMilli()-r.MS) / 1000
		if age > 30 {
			delete(f.latest, id)
			continue
		}
		if core.Distance(c.Lat, c.Lon, *r.Lat, *r.Lon) > search {
			continue
		}
		r.SeenPos = &age
		planes = append(planes, r.Aircraft)
		selected[id] = r
	}
	return planes, selected
}

type score struct {
	requests, hits, fp, dups, estimated int
	rowsReturned                        int
	latency, radialError                []float64
	positionError                       []float64
	matched                             map[*pass]bool
	matchedLatency                      map[*pass]float64
}

func (s *score) record(event core.Sample, now time.Time, r report, prior report, refs []*pass, c core.Config) {
	start := r.MS
	if event.Estimated {
		start = prior.MS
		s.estimated++
	}
	for _, p := range refs {
		i := sort.Search(len(p.points), func(i int) bool { return p.points[i].MS >= start })
		if i == len(p.points) || p.points[i].MS > r.MS {
			continue
		}
		if s.matched[p] {
			s.dups++
			return
		}
		s.matched[p] = true
		s.hits++
		latency := float64(now.UnixMilli()-p.points[0].MS) / 1000
		s.latency = append(s.latency, latency)
		if s.matchedLatency != nil {
			s.matchedLatency[p] = latency
		}
		if event.Estimated {
			minimum := math.Inf(1)
			var closest report
			for ; i < len(p.points) && p.points[i].MS <= r.MS; i++ {
				point := p.points[i]
				d := core.Distance(c.Lat, c.Lon, *point.Lat, *point.Lon)
				if d < minimum {
					minimum = d
					closest = point
				}
			}
			s.radialError = append(s.radialError, math.Abs(event.Distance-minimum))
			fraction := float64(closest.MS-prior.MS) / float64(r.MS-prior.MS)
			lat := *prior.Lat + fraction*(*r.Lat-*prior.Lat)
			lon := *prior.Lon + fraction*math.Remainder(*r.Lon-*prior.Lon, 360)
			s.positionError = append(s.positionError, core.Distance(lat, lon, *closest.Lat, *closest.Lon))
		}
		return
	}
	s.fp++
}
func percentile(x []float64, p float64) string {
	if len(x) == 0 {
		return ""
	}
	sort.Float64s(x)
	return fmt.Sprintf("%.3f", x[int(math.Ceil(float64(len(x))*p))-1])
}
func ratio(n, d int) string {
	if d == 0 {
		return ""
	}
	return fmt.Sprintf("%.4f", float64(n)/float64(d))
}

type trial struct {
	phase, outageAt, outageLength time.Duration
	quietCap                      time.Duration // experimental replay only; the default uses production scheduling
	schedule                      func(core.Config, core.Snapshot) time.Duration
	adjust                        func(core.Config, core.Snapshot, map[string]report, core.Budget, time.Duration) time.Duration
	searchScale                   float64
	history                       time.Duration
	alternate                     bool // only used for simulated independent provider outages
	fixedOutage                   bool // keep attempts evenly spaced inside the outage
	stream                        bool
}
type poll struct {
	at        time.Time
	requested time.Duration
	selected  map[string]report
}

func simulate(c core.Config, data []report, refs map[string][]*pass, start time.Time, options trial, trace *[]poll) (score, int) {
	f := feed{data: data, latest: map[string]report{}, searchScale: options.searchScale}
	s := score{matched: map[*pass]bool{}}
	var tracker core.Tracker
	var budget core.Budget
	origins := 0
	failures := 0
	var previous map[string]report
	schedule := options.schedule
	if schedule == nil {
		schedule = core.DesiredInterval
	}
	if options.schedule != nil || options.history > 0 || options.stream {
		s.matchedLatency = make(map[*pass]float64)
	}
	var batch batchDetector
	if options.stream {
		batch.consume(c, data, start.Add(6*time.Hour), 6*time.Hour+30*time.Second, refs, &s, start)
		return s, 0
	}
	for now := start.Add(options.phase); now.Before(start.Add(6 * time.Hour)); {
		if ready := budget.Ready(c, now); ready.After(now) {
			now = ready
			continue
		}
		if !budget.Reserve(c, now) {
			panic("inconsistent budget")
		}
		s.requests++
		if elapsed := now.Sub(start); elapsed >= options.outageAt && elapsed < options.outageAt+options.outageLength &&
			(!options.alternate || s.requests%2 == 1) {
			tracker.ClearObservations()
			previous = nil
			failures++
			if options.fixedOutage {
				now = now.Add(schedule(c, core.Snapshot{}))
			} else {
				now = now.Add(core.RetryDelay(core.BaseInterval(c), failures, nil))
			}
			continue
		}
		failures = 0
		lo := f.cursor
		planes, current := f.snapshot(c, now)
		s.rowsReturned += len(planes)
		snapshot := core.Snapshot{Aircraft: planes, At: now}
		wait := schedule(c, snapshot)
		if options.adjust != nil {
			wait = options.adjust(c, snapshot, previous, budget, wait)
		}
		if options.quietCap > 0 && wait == core.QuietInterval(c) {
			wait = min(wait, options.quietCap)
		}
		next := now.Add(wait)
		if options.history > 0 {
			batch.consume(c, data[lo:f.cursor], now, options.history, refs, &s, time.Time{})
		} else {
			for _, event := range tracker.Detect(c, planes, now) {
				if event.InferredOrigin != "" {
					origins++
				}
				s.record(event, now, current[event.Hex], previous[event.Hex], refs[event.Hex], c)
			}
		}
		if trace != nil {
			*trace = append(*trace, poll{now, next.Sub(now), current})
		}
		previous = current
		now = next
	}
	return s, origins
}
func run(c core.Config, data []report, refs map[string][]*pass, start time.Time, outage bool) {
	options := trial{}
	if outage {
		options.outageAt = 30 * time.Minute
		options.outageLength = 10 * time.Minute
	}
	s, origins := simulate(c, data, refs, start, options, nil)
	var total int
	var groups, hits [4]int
	for _, passes := range refs {
		for _, p := range passes {
			total++
			for i, flag := range []bool{p.turn, p.climb, p.descend, p.gap} {
				if flag {
					groups[i]++
					if s.matched[p] {
						hits[i]++
					}
				}
			}
		}
	}
	fmt.Printf("%s,%g,%d,%t,%t,%t,%d,%d,%d,%d,%d,%d,%s,%s,%s,%s,%s,%s", start.Format("2006-01-02"), c.Radius, c.Interval, c.Adaptive, c.EstimatedCrossings, outage, total, s.requests, s.hits, s.fp, s.dups, s.estimated, ratio(s.hits, total), ratio(s.hits, s.hits+s.fp+s.dups), ratio(s.requests, s.hits), percentile(s.latency, .5), percentile(s.latency, .95), percentile(s.radialError, .5))
	for i, n := range groups {
		fmt.Printf(",%d/%d", hits[i], n)
	}
	fmt.Printf(",%d,%s\n", origins, percentile(s.positionError, .5))
}

func load(path string) ([]report, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	scan := bufio.NewScanner(file)
	var rows []report
	zero := 0.0
	for scan.Scan() {
		var r report
		if err := json.Unmarshal(scan.Bytes(), &r); err != nil {
			return nil, err
		}
		if core.Identity(r.Hex) != r.Hex || r.Hex == "" || r.Lat == nil || r.Lon == nil || r.MS <= 0 || len(rows) > 0 && r.MS < rows[len(rows)-1].MS {
			return nil, fmt.Errorf("invalid or unordered report on line %d", len(rows)+1)
		}
		r.SeenPos = &zero
		rows = append(rows, r)
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty trace file")
	}
	return rows, scan.Err()
}
func main() {
	outage := flag.Bool("outage", false, "drop requests between minutes 30 and 40 (production network backoff)")
	study := flag.String("study", "", "focused study: sammamish-misses, opening, quiet-cap, klahanie, cerritos, overhead, budget or traffic")
	trafficPolicy := flag.String("traffic-policy", "", "run only the named policy in the traffic study")
	flag.Parse()
	if *trafficPolicy != "" && *study != "traffic" {
		fmt.Fprintln(os.Stderr, "-traffic-policy requires -study traffic")
		os.Exit(2)
	}
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "supply at least one regional evaluation JSONL file")
		os.Exit(2)
	}
	if *study != "" {
		var err error
		if *study == "traffic" {
			err = runTrafficStudy(os.Stdout, flag.Args(), *trafficPolicy)
		} else {
			err = runStudy(*study, flag.Args())
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	fmt.Println("utc_day,radius_mi,budget_s,adaptive,interpolate,outage,reference,requests,matched,false_positive,duplicate,estimated,recall,precision,requests_per_hit,latency_p50_s,latency_p95_s,estimated_cpa_radial_abs_error_p50_mi,turn_hits_total,climb_hits_total,descent_hits_total,gap_hits_total,inferred_departures,estimated_position_error_p50_mi")
	for _, path := range flag.Args() {
		rows, err := load(path)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		start := time.UnixMilli(rows[0].MS).UTC().Truncate(time.Hour)
		c := core.Defaults()
		c.Provider = "adsb.fi"
		c.Lat = 47.616
		c.Lon = -122.035
		for _, radius := range []float64{.5, 1, 2, 5} {
			c.Radius = radius
			refs := references(c, rows)
			for _, sec := range []int{15, 90, 180} {
				c.Interval = sec
				for _, adaptive := range []bool{false, true} {
					c.Adaptive = adaptive
					for _, interpolate := range []bool{false, true} {
						c.EstimatedCrossings = interpolate
						run(c, rows, refs, start, *outage)
					}
				}
			}
		}
	}
}
