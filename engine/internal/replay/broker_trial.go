package replay

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"overhead/internal/core"
)

// BrokerTrial supplies timestamped observations to the real broker and scores
// its responses with the same workload and reference passes as the model.
type BrokerTrial struct {
	Start  time.Time
	run    trafficRun
	origin trafficOrigin
}

func NewBrokerTrial(path, scenario string, seed int64, seconds int) (*BrokerTrial, error) {
	if scenario != "clustered" && scenario != "burst" && scenario != "dispersed-outage" {
		return nil, fmt.Errorf("unknown traffic scenario %q", scenario)
	}
	if seconds < 300 || seconds > 21600 {
		return nil, errors.New("historical window must be 300 to 21600 seconds")
	}
	rows, start, err := loadTrafficArchive(path)
	if err != nil {
		return nil, err
	}
	run := trafficScenario(scenario, seed, seconds)
	return &BrokerTrial{Start: start, run: run, origin: trafficOrigin{data: rows, latest: map[string]report{}, counts: &trafficCounts{}, outage: run.outage}}, nil
}

var ErrReplayOutage = errors.New("archived source: injected outage")

func (t *BrokerTrial) Snapshot(at time.Time, lat, lon, radius float64) (core.Snapshot, error) {
	sec := int(at.Sub(t.Start) / time.Second)
	if sec < 0 || sec >= t.run.seconds {
		return core.Snapshot{}, fmt.Errorf("poll outside trial: %v", at)
	}
	before := t.origin.counts.calls
	f, ok := t.origin.sample(at, sec, 0, lat, lon, radius)
	if !ok {
		if t.origin.counts.calls == before {
			return core.Snapshot{}, errors.New("broker exceeded shared origin budget")
		}
		return core.Snapshot{}, ErrReplayOutage
	}
	s := core.Snapshot{At: at, Aircraft: make([]core.Aircraft, 0, len(f.rows))}
	for _, r := range f.rows {
		age := float64(at.UnixMilli()-r.MS) / 1000
		r.SeenPos = &age
		s.Aircraft = append(s.Aircraft, r.Aircraft)
	}
	sort.Slice(s.Aircraft, func(i, j int) bool { return s.Aircraft[i].Hex < s.Aircraft[j].Hex })
	return s, nil
}

type BrokerResult struct {
	State, Stream, Version string
	Sequence               int
	Ticket, WaitMS         int64
	Snapshot               *core.Snapshot
}

type TrialScore struct {
	Policy                                                                     string
	Users, References, Hits, Inner, InnerHits, InnerBanners                    int
	Unmatched, Duplicates, Calls, Failed, Requests, NeverLive, Queued, Expired int
	P50, P95, InnerP95                                                         string
}

func (t *BrokerTrial) score(policy string, s trafficCounts) TrialScore {
	return TrialScore{Policy: policy, Users: len(t.run.users), References: s.total, Hits: s.hits, Inner: s.inner, InnerHits: s.innerHits,
		InnerBanners: s.innerBanners, Unmatched: s.falseHits, Duplicates: s.duplicates, Calls: s.calls, Failed: s.failed, Requests: s.api,
		NeverLive: s.neverLive, Queued: s.waited, Expired: s.expired, P50: percentile(s.lag, .5), P95: percentile(s.lag, .95), InnerP95: percentile(s.innerLag, .95)}
}

func (t *BrokerTrial) Baselines() []TrialScore {
	var out []TrialScore
	for _, p := range []trafficPolicy{{name: "direct-observed", direct: true, observedOnly: true}, {name: "due-fair-observed-only", due: true, adaptive: true, fair: true, observedOnly: true}} {
		out = append(out, t.score(p.name, simulateTraffic(t.run, p, t.origin.data, t.Start)))
	}
	return out
}

func (t *BrokerTrial) Drive(poll func(time.Time, int, core.Config, string, int64) (BrokerResult, error)) (TrialScore, error) {
	clients := trafficClients(t.run, t.origin.data, t.Start)
	type cursor struct {
		stream, version string
		ticket          int64
	}
	cursors := make([]cursor, len(clients))
	var out trafficCounts
	for sec := 0; sec < t.run.seconds; sec++ {
		at := t.Start.Add(time.Duration(sec) * time.Second)
		for i := range clients {
			c, k := &clients[i], &cursors[i]
			if c.next != sec || sec >= c.leave {
				continue
			}
			if sec >= c.stallAt && sec < c.stallAt+c.stallFor {
				c.next = c.stallAt + c.stallFor
				c.tracker.ClearObservations()
				c.previous = nil
				continue
			}
			r, err := poll(at, i, c.config, k.version, k.ticket)
			if err != nil {
				return TrialScore{}, err
			}
			out.api++
			c.next = sec + max(1, int((r.WaitMS+999)/1000))
			switch r.State {
			case "queued":
				if r.Ticket <= 0 || (k.ticket != 0 && k.ticket != r.Ticket) {
					return TrialScore{}, errors.New("unstable queue ticket")
				}
				if k.ticket == 0 {
					out.waited++
				}
				k.ticket = r.Ticket
			case "ticket_gone":
				out.expired++
				c.next = c.leave
			case "refreshing", "poll_scheduled", "api_limited", "provider_limited", "ingress_limited", "queue_full", "region_capacity", "budget_limited", "provider_unavailable":
				if r.State == "refreshing" || r.State == "provider_unavailable" {
					k.ticket = 0
				}
				if r.State == "provider_unavailable" || r.State == "provider_limited" {
					c.tracker.ClearObservations()
					c.previous = nil
				}
			case "unchanged":
				if k.version == "" || r.Version != k.version || r.Stream != k.stream || r.Sequence != c.sequence {
					return TrialScore{}, errors.New("invalid unchanged response")
				}
				k.ticket = 0
			case "live":
				s := r.Snapshot
				if s == nil || s.At.After(at) || at.Sub(s.At) > liveAgeS*time.Second || r.Version == "" || r.Sequence < 1 || r.Stream == "" {
					return TrialScore{}, errors.New("invalid live evidence")
				}
				if k.stream != r.Stream {
					c.tracker.ClearObservations()
					c.previous = nil
					c.sequence = 0
				}
				if !c.tracker.LastSnapshot.IsZero() && !s.At.After(c.tracker.LastSnapshot) {
					// Overlapping coverage can select an equal/older observation from another stream.
					c.tracker.ClearObservations()
					c.previous = nil
					c.sequence = r.Sequence
				} else {
					f := trafficFrame{at: int(s.At.Sub(t.Start) / time.Second), sequence: r.Sequence, rows: map[string]report{}}
					for _, a := range s.Aircraft {
						if a.SeenPos == nil || *a.SeenPos < 0 || at.Sub(s.At).Seconds()+*a.SeenPos > 30 {
							return TrialScore{}, errors.New("stale live fix")
						}
						f.rows[a.Hex] = report{a, s.At.UnixMilli() - int64(math.Round(*a.SeenPos*1000))}
					}
					c.consume(f, s.At, at, sec, true, false, &out)
				}
				c.everLive = true
				k.stream, k.version, k.ticket = r.Stream, r.Version, 0
			default:
				return TrialScore{}, fmt.Errorf("unexpected replay response %q", r.State)
			}
			if r.State != "live" && r.Snapshot != nil {
				return TrialScore{}, errors.New("non-live response included observation payload")
			}
		}
	}
	out.calls = t.origin.counts.calls
	out.failed = t.origin.counts.failed
	return t.score("http-broker", summarizeClients(clients, out)), nil
}
