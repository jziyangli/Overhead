package replay

import (
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"math/rand"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"overhead/internal/core"
)

const (
	sourceBudget = 8
	apiBudget    = 120
	liveAgeS     = 10
)

type trafficPolicy struct {
	name                         string
	direct, due, fifo, buffer    bool
	observedOnly, adaptive, fair bool
}

var trafficPolicies = []trafficPolicy{
	{name: "direct-pooled", direct: true},
	{name: "miss-fifo", fifo: true},
	{name: "due-fifo", due: true, fifo: true},
	{name: "due-cache-first", due: true},
	{name: "due-cache-first-buffer", due: true, buffer: true},
	{name: "due-adaptive", due: true, adaptive: true},
	{name: "due-fair", due: true, adaptive: true, fair: true},
	{name: "due-fair-buffer", due: true, adaptive: true, fair: true, buffer: true},
	{name: "due-fair-observed-only", due: true, adaptive: true, fair: true, observedOnly: true},
	{name: "due-observed-only", due: true, observedOnly: true},
}

type trafficRegion struct {
	lat, lon float64
	due      int
	frames   []trafficFrame
	demandAt int
}
type trafficFrame struct {
	at, epoch, sequence int
	rows                map[string]report
}
type trafficUser struct {
	config            core.Config
	region            int
	join, leave, next int
	stallAt, stallFor int
}
type trafficRun struct {
	name    string
	regions []trafficRegion
	users   []trafficUser
	outage  int
	seconds int
}

// Keep identical plans across policies. Vary session churn and poll phase, not
// the observations used as ground truth. These are synthetic user schedules.
func trafficScenario(name string, seed int64, seconds int) trafficRun {
	r := rand.New(rand.NewSource(seed))
	run := trafficRun{name: name, seconds: seconds, outage: -1000,
		regions: []trafficRegion{{lat: 47.616, lon: -122.035}, {lat: parkLat, lon: parkLon}}}
	count := 24
	switch name {
	case "burst":
		count = 72
	case "dispersed-outage":
		run.regions = append(run.regions, trafficRegion{lat: 47.4502, lon: -122.3088}, trafficRegion{lat: 47.6062, lon: -122.3321})
		run.outage = seconds/2 + r.Intn(91) - 45
	}
	for i := 0; i < count; i++ {
		region := i % len(run.regions)
		c := core.Defaults()
		base := run.regions[region]
		c.Lat, c.Lon = base.lat+(r.Float64()-.5)*.032, base.lon+(r.Float64()-.5)*.04
		c.Provider, c.Interval, c.Adaptive, c.Configured = "flyitalyadsb.com", 15, false, true
		c.Radius = []float64{1, 2, 2, 5}[i%4]
		c.MinAlt = []float64{0, 1000, 3000}[i%3]
		join, leave := r.Intn(seconds*2/3), seconds
		if name == "burst" {
			// Several concentrated arrivals, including an opening burst.
			join = (i%3)*seconds/4 + r.Intn(6)
			leave = min(seconds, join+seconds/3)
		} else {
			leave = min(seconds, join+seconds/4+r.Intn(seconds/3))
		}
		u := trafficUser{config: c, region: region, join: join, leave: leave, next: join + r.Intn(5)}
		if i%4 == 0 {
			u.stallAt = join + (leave-join)/2 + r.Intn(90) - 45
			u.stallFor = 35 + r.Intn(31)
		}
		run.users = append(run.users, u)
	}
	return run
}

type trafficCounts struct {
	total, inner, hits, innerHits, falseHits, duplicates, estimates int
	banners, innerBanners, historyOnly, quiet                       int
	api, rejected, calls, failed, capped, shared, unchanged, rows   int
	waited, expired, queuePeak, neverLive, buffered                 int
	lag, innerLag, waitS                                            []float64
}
type trafficClient struct {
	trafficUser
	tracker                  core.Tracker
	refs                     map[string][]*pass
	scored                   score
	previous                 map[string]report
	sequence, epoch, waiting int
	everLive, admitted       bool
	bannerTimes              []int
	bannerByPass             map[*pass]bool
}

func trafficClients(run trafficRun, data []report, start time.Time) []trafficClient {
	clients := make([]trafficClient, len(run.users))
	for i, u := range run.users {
		lo := start.UnixMilli() + int64(u.join)*1000
		hi := start.UnixMilli() + int64(u.leave)*1000
		a := sort.Search(len(data), func(k int) bool { return data[k].MS >= lo })
		b := sort.Search(len(data), func(k int) bool { return data[k].MS >= hi })
		clients[i] = trafficClient{trafficUser: u, refs: references(u.config, data[a:b]), waiting: -1,
			scored: score{matched: map[*pass]bool{}, matchedLatency: map[*pass]float64{}}, bannerByPass: map[*pass]bool{}}
	}
	return clients
}

// Fixed rolling windows bound the modeled API and upstream independently.
func permit(times *[]int, now, cap int) bool {
	if remaining(times, now, cap) == 0 {
		return false
	}
	*times = append(*times, now)
	return true
}

func remaining(times *[]int, now, cap int) int {
	i := sort.Search(len(*times), func(i int) bool { return (*times)[i] > now-60 })
	*times = (*times)[i:]
	return cap - len(*times)
}

type trafficOrigin struct {
	data        []report
	cursor      int
	latest      map[string]report
	tokens      []int
	epoch       int
	outage      int
	unavailable bool
	counts      *trafficCounts
}

func (o *trafficOrigin) sample(at time.Time, sec, sequence int, lat, lon, radius float64) (trafficFrame, bool) {
	if !permit(&o.tokens, sec, sourceBudget) {
		return trafficFrame{}, false
	}
	o.counts.calls++
	if sec >= o.outage && sec < o.outage+90 {
		o.counts.failed++
		if !o.unavailable {
			o.epoch++
			o.unavailable = true
		}
		return trafficFrame{}, false
	}
	o.unavailable = false
	for o.cursor < len(o.data) && o.data[o.cursor].MS <= at.UnixMilli() {
		r := o.data[o.cursor]
		o.latest[r.Hex] = r
		o.cursor++
	}
	frame := trafficFrame{sec, o.epoch, sequence, make(map[string]report)}
	for id, r := range o.latest {
		if r.MS < at.UnixMilli()-30000 {
			delete(o.latest, id)
		} else if core.Distance(lat, lon, *r.Lat, *r.Lon) <= radius {
			frame.rows[id] = r
		}
	}
	return frame, true
}

func (c *trafficClient) consume(frame trafficFrame, at, delivered time.Time, sec int, observedOnly, catchUp bool, out *trafficCounts) {
	if frame.sequence == c.sequence {
		return
	}
	if frame.epoch != c.epoch || frame.sequence != c.sequence+1 {
		c.tracker.ClearObservations()
		c.previous = nil
	}
	c.epoch, c.sequence = frame.epoch, frame.sequence
	cfg := c.config
	cfg.EstimatedCrossings = !observedOnly
	rows := make(map[string]report, len(frame.rows))
	planes := make([]core.Aircraft, 0, len(frame.rows))
	joinMS := at.Add(time.Duration(c.join-frame.at) * time.Second).UnixMilli()
	freshAt := at
	if !catchUp {
		freshAt = delivered
	}
	radius := core.SearchRadius(cfg)
	for id, r := range frame.rows {
		if r.MS < joinMS || freshAt.UnixMilli()-r.MS > 30000 || core.Distance(cfg.Lat, cfg.Lon, *r.Lat, *r.Lon) > radius {
			continue
		}
		age := float64(at.UnixMilli()-r.MS) / 1000
		r.SeenPos = &age
		rows[id] = r
		planes = append(planes, r.Aircraft)
	}
	// A fixed ID order makes simultaneous burst decisions reproducible.
	sort.Slice(planes, func(i, j int) bool { return planes[i].Hex < planes[j].Hex })
	out.rows += len(rows)
	for _, ev := range c.tracker.Detect(cfg, planes, at) {
		row := rows[ev.Hex]
		prior := c.previous[ev.Hex]
		if ev.Estimated && prior.MS == 0 {
			panic("an estimated crossing needs a previous fix")
		}
		hits := c.scored.hits
		c.scored.record(ev, delivered, row, prior, c.refs[ev.Hex], cfg)
		// Old catch-up frames update history only. No enqueue-and-toast backlog.
		if delivered.Sub(at) > liveAgeS*time.Second || delivered.UnixMilli()-row.MS > 30000 {
			out.historyOnly++
			continue
		}
		j := sort.SearchInts(c.bannerTimes, sec-14)
		c.bannerTimes = c.bannerTimes[j:]
		if len(c.bannerTimes) >= 3 {
			out.quiet++
			continue
		}
		c.bannerTimes = append(c.bannerTimes, sec)
		out.banners++
		if c.scored.hits > hits {
			from := row.MS
			if ev.Estimated {
				from = prior.MS
			}
			for _, p := range c.refs[ev.Hex] {
				i := sort.Search(len(p.points), func(i int) bool { return p.points[i].MS >= from })
				if i < len(p.points) && p.points[i].MS <= row.MS {
					c.bannerByPass[p] = true
					break
				}
			}
		}
	}
	c.previous = rows
}

func simulateTraffic(run trafficRun, p trafficPolicy, data []report, start time.Time) trafficCounts {
	var out trafficCounts
	clients := trafficClients(run, data, start)
	regions := append([]trafficRegion(nil), run.regions...)
	for i := range regions {
		regions[i].demandAt = -1000
	}
	origin := trafficOrigin{data: data, latest: map[string]report{}, outage: run.outage, counts: &out}
	var ingress, api []int
	nextSeq := make([]int, len(regions))
	for sec := 0; sec < run.seconds; sec++ {
		at := start.Add(time.Duration(sec) * time.Second)
		var first = -1
		queued := 0
		for i := range clients {
			c := &clients[i]
			if c.waiting >= 0 && (sec >= c.leave || sec-c.waiting >= 120) {
				c.waiting = -1
				c.next = c.leave
				out.expired++
			}
			if c.waiting >= 0 {
				queued++
				if first < 0 || c.waiting < clients[first].waiting {
					first = i
				}
			}
		}
		for i := range clients {
			c := &clients[i]
			if c.next != sec || sec >= c.leave {
				continue
			}
			if sec >= c.stallAt && sec < c.stallAt+c.stallFor {
				c.next = c.stallAt + c.stallFor
				if !p.buffer {
					c.tracker.ClearObservations()
					c.previous = nil
				}
				continue
			}
			out.api++
			c.next = sec + c.config.Interval
			if !permit(&ingress, sec, 4*apiBudget) {
				out.rejected++
				c.next = sec + 4 + i%5
				continue
			}
			region := &regions[c.region]
			region.demandAt = sec
			var last trafficFrame
			if len(region.frames) != 0 {
				last = region.frames[len(region.frames)-1]
			}
			fresh := !p.direct && last.sequence != 0 && sec-last.at <= liveAgeS
			left := remaining(&api, sec, apiBudget)
			if left == 0 || (p.fifo && first >= 0 && ((!c.admitted && first != i) || (c.admitted && left == 1))) {
				out.rejected++
				c.wait(sec, i, &out, &queued)
				continue
			}
			if !fresh && !(p.due && sec < region.due) {
				if p.fair && earlierRegion(regions, c.region, sec) {
					out.capped++
					c.wait(sec, i, &out, &queued)
					continue
				}
				seq := nextSeq[c.region] + 1
				lat, lon, radius := region.lat, region.lon, 24.
				if p.direct {
					seq, lat, lon, radius = c.sequence+1, c.config.Lat, c.config.Lon, core.SearchRadius(c.config)
				}
				failedBefore := out.failed
				frame, ok := origin.sample(at, sec, seq, lat, lon, radius)
				if !ok {
					if out.failed == failedBefore {
						out.capped++
					}
					c.tracker.ClearObservations()
					c.previous = nil
					if p.due {
						region.due = sec + 3
					}
					c.wait(sec, i, &out, &queued)
					continue
				}
				last, fresh = frame, true
				if !p.direct {
					nextSeq[c.region] = seq
					region.due = sec + 15
					if p.adaptive {
						cfg := core.Defaults()
						cfg.Provider, cfg.Interval, cfg.Lat, cfg.Lon, cfg.Radius = "flyitalyadsb.com", 15, region.lat, region.lon, 7
						s := core.Snapshot{At: at}
						for _, row := range frame.rows {
							age := float64(at.UnixMilli()-row.MS) / 1000
							row.SeenPos = &age
							s.Aircraft = append(s.Aircraft, row.Aircraft)
						}
						region.due = sec + int(core.DesiredInterval(cfg, s)/time.Second)
					}
					if p.fair {
						region.due = max(region.due, sec+fairCadence(regions, sec))
					}
					region.frames = append(region.frames, frame)
					for len(region.frames) > 0 && sec-region.frames[0].at > 90 {
						region.frames = region.frames[1:]
					}
				}
			} else if fresh {
				out.shared++
			}
			if !fresh {
				c.next = max(sec+1, region.due)
				continue
			}
			if c.waiting >= 0 {
				out.waitS = append(out.waitS, float64(sec-c.waiting))
				c.waiting = -1
			}
			api = append(api, sec)
			c.everLive, c.admitted = true, true
			if c.sequence == last.sequence {
				out.unchanged++
				if p.due {
					c.next = max(sec+1, region.due)
					if p.fair {
						c.next += i % 3
					}
				}
				continue
			}
			if p.buffer && c.sequence != 0 {
				for _, f := range region.frames {
					if f.sequence > c.sequence && f.sequence < last.sequence && f.at >= c.join && sec-f.at <= 90 {
						out.buffered++
						c.consume(f, start.Add(time.Duration(f.at)*time.Second), at, sec, p.observedOnly, true, &out)
					}
				}
			}
			c.consume(last, start.Add(time.Duration(last.at)*time.Second), at, sec, p.observedOnly, false, &out)
			if p.due {
				c.next = max(sec+1, region.due)
			}
		}
		out.queuePeak = max(out.queuePeak, queued)
	}
	return summarizeClients(clients, out)
}

func summarizeClients(clients []trafficClient, out trafficCounts) trafficCounts {
	for _, c := range clients {
		if !c.everLive {
			out.neverLive++
		}
		out.hits += c.scored.hits
		out.falseHits += c.scored.fp
		out.duplicates += c.scored.dups
		out.estimates += c.scored.estimated
		out.lag = append(out.lag, c.scored.latency...)
		for _, group := range c.refs {
			for _, ref := range group {
				out.total++
				if closestObserved(c.config, ref) <= c.config.Radius/4 {
					out.inner++
					if c.scored.matched[ref] {
						out.innerHits++
						out.innerLag = append(out.innerLag, c.scored.matchedLatency[ref])
					}
					if c.bannerByPass[ref] {
						out.innerBanners++
					}
				}
			}
		}
	}
	return out
}

// Only recent demand counts. Do not select a region based on future sessions
// or private device settings. The oldest due active region gets precedence.
func earlierRegion(regions []trafficRegion, requester, now int) bool {
	for i, r := range regions {
		if i != requester && now-r.demandAt <= 45 && now-r.demandAt >= 0 && r.due <= now &&
			(r.due < regions[requester].due || (r.due == regions[requester].due && i < requester)) {
			return true
		}
	}
	return false
}

func fairCadence(regions []trafficRegion, now int) int {
	active := 0
	for _, r := range regions {
		if now-r.demandAt <= 45 && now-r.demandAt >= 0 {
			active++
		}
	}
	return max(15, int(math.Ceil(float64(60*active)/sourceBudget)))
}

func (c *trafficClient) wait(sec, id int, out *trafficCounts, queued *int) {
	c.next = sec + 4 + id%5
	if !c.admitted && c.waiting < 0 && *queued < 128 {
		c.waiting = sec
		out.waited++
		(*queued)++
	}
}

func runTrafficStudy(dst io.Writer, paths []string, selected string) error {
	policies := trafficPolicies
	if selected != "" {
		policies = nil
		for _, policy := range trafficPolicies {
			if policy.name == selected {
				policies = []trafficPolicy{policy}
				break
			}
		}
		if len(policies) == 0 {
			return fmt.Errorf("unknown traffic policy %q", selected)
		}
	}
	w := csv.NewWriter(dst)
	if err := w.Write([]string{"day", "traffic", "seed", "policy", "users", "references", "inner_refs", "hits", "inner_hits",
		"false_hits", "duplicates", "estimates", "banner_attempts", "inner_banners", "history_only", "silent",
		"p50_s", "p95_s", "inner_p95_s", "api_requests", "ingress_or_admission_deferred", "provider_attempts", "provider_failed", "provider_deferred",
		"cache_hits", "unchanged", "observation_rows", "queued", "queue_p95_s", "queue_peak", "expired", "never_live", "buffered_frames"}); err != nil {
		return err
	}
	for _, path := range paths {
		rows, start, err := loadTrafficArchive(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		for _, name := range []string{"clustered", "burst", "dispersed-outage"} {
			for seed := int64(1); seed <= 4; seed++ {
				run := trafficScenario(name, seed, 6*3600)
				for _, policy := range policies {
					s := simulateTraffic(run, policy, rows, start)
					row := []string{start.Format("2006-01-02"), name, strconv.FormatInt(seed, 10), policy.name, strconv.Itoa(len(run.users))}
					for _, value := range []int{s.total, s.inner, s.hits, s.innerHits, s.falseHits, s.duplicates, s.estimates, s.banners, s.innerBanners, s.historyOnly, s.quiet} {
						row = append(row, strconv.Itoa(value))
					}
					row = append(row, percentile(s.lag, .5), percentile(s.lag, .95), percentile(s.innerLag, .95))
					for _, value := range []int{s.api, s.rejected, s.calls, s.failed, s.capped, s.shared, s.unchanged, s.rows, s.waited} {
						row = append(row, strconv.Itoa(value))
					}
					row = append(row, percentile(s.waitS, .95), strconv.Itoa(s.queuePeak), strconv.Itoa(s.expired), strconv.Itoa(s.neverLive), strconv.Itoa(s.buffered))
					if err := w.Write(row); err != nil {
						return err
					}
				}
			}
		}
	}
	w.Flush()
	return w.Error()
}

func loadTrafficArchive(path string) ([]report, time.Time, error) {
	rows, err := load(path)
	if err != nil {
		return nil, time.Time{}, err
	}
	start := time.UnixMilli(rows[0].MS).UTC().Truncate(time.Hour)
	opening, err := load(strings.TrimSuffix(path, ".jsonl") + "-opening.jsonl")
	if err == nil {
		for _, r := range opening {
			if r.MS > start.UnixMilli() {
				return nil, time.Time{}, fmt.Errorf("%s: future opening fix", path)
			}
		}
		rows = append(opening, rows...)
		sort.SliceStable(rows, func(i, j int) bool { return rows[i].MS < rows[j].MS })
	} else if !os.IsNotExist(err) {
		return nil, time.Time{}, fmt.Errorf("opening %s: %w", path, err)
	}
	return rows, start, nil
}
