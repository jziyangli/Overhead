package core

import (
	"errors"
	"math"
	"strings"
	"time"
)

const milesPerNM = 1.15077945

// Interval is the target long-run rate, not a promise of fixed spacing.
func BaseInterval(c Config) time.Duration {
	n := c.Interval
	if c.Provider == "adsb.lol" {
		if strings.TrimSpace(c.APIKey) == "" {
			n = max(n, 180)
		} else if c.FeederKey {
			n = max(n, 15)
		} else {
			n = max(n, 90)
		}
	}
	return time.Duration(n) * time.Second
}
func Quota(c Config, now time.Time) (int, time.Time) {
	u := now.UTC()
	y, m, d := u.Date()
	switch c.Provider {
	case "adsb.lol":
		n := 500
		if strings.TrimSpace(c.APIKey) != "" {
			n = 1000
			if c.FeederKey {
				n = 7200
			}
		}
		return n, time.Date(y, m, d+1, 0, 0, 0, 0, time.UTC)
	case "flyitalyadsb.com":
		return 300000, time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC)
	}
	return 0, time.Time{}
}

// A small persisted token bucket limits average request rate; a hard UTC window
// separately enforces published daily/monthly quotas. All attempts count.
// No key is stored here; switching keys does not reset the local budget.
type Budget struct {
	Tokens               float64
	Updated, Last, Reset time.Time
	Used                 int
	RateSeconds          float64
}

func (b *Budget) refresh(c Config, now time.Time) {
	rate := BaseInterval(c).Seconds()
	_, reset := Quota(c, now)
	if b.Updated.IsZero() {
		b.Tokens = 1
		b.Updated = now
		b.RateSeconds = rate
	}
	if !finite(b.Tokens) || b.Tokens < 0 {
		b.Tokens = 0
	}
	if !now.Before(b.Updated) {
		old := b.RateSeconds
		if old <= 0 || !finite(old) {
			old = rate
		}
		b.Tokens = min(3, b.Tokens+now.Sub(b.Updated).Seconds()/max(old, rate))
		b.Updated = now
		b.RateSeconds = rate
	}
	if !reset.IsZero() && (b.Reset.IsZero() || (!now.Before(b.Reset) && reset.After(b.Reset))) {
		b.Used = 0
		b.Reset = reset
	}
}
func (b *Budget) Ready(c Config, now time.Time) time.Time {
	b.refresh(c, now)
	next := now
	if b.Updated.After(now) {
		next = b.Updated
	}
	if b.Last.Add(10 * time.Second).After(next) {
		next = b.Last.Add(10 * time.Second)
	}
	if !c.Adaptive && b.Last.Add(BaseInterval(c)).After(next) {
		next = b.Last.Add(BaseInterval(c))
	}
	if b.Tokens < 1 {
		next = maxTime(next, b.Updated.Add(time.Duration(math.Ceil((1-b.Tokens)*BaseInterval(c).Seconds()*1e9))))
	}
	if cap, _ := Quota(c, now); cap > 0 && b.Used >= cap {
		next = maxTime(next, b.Reset)
	}
	return next
}
func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
func (b *Budget) Reserve(c Config, now time.Time) bool {
	if b.Ready(c, now).After(now) {
		return false
	}
	b.Tokens = max(0, b.Tokens-1)
	b.Last = now
	b.Used++
	return true
}
func SearchRadius(c Config) float64 {
	if !c.Adaptive && !c.EstimatedCrossings {
		return c.Radius
	}
	lookahead := BaseInterval(c)
	if c.Adaptive {
		lookahead = QuietInterval(c)
	}
	return c.Radius + min(150, max(5, 650*milesPerNM*(lookahead.Seconds()+30)/3600))
}
func QuietInterval(c Config) time.Duration { return min(600*time.Second, 2*BaseInterval(c)) }

// Azimuthal local coordinates handle longitude wrap and polar locations.
func xy(c Config, a Aircraft) (float64, float64) {
	r := math.Pi / 180
	p, q := c.Lat*r, *a.Lat*r
	dl := (*a.Lon - c.Lon) * r
	bearing := math.Atan2(math.Sin(dl)*math.Cos(q), math.Cos(p)*math.Sin(q)-math.Sin(p)*math.Cos(q)*math.Cos(dl))
	d := Distance(c.Lat, c.Lon, *a.Lat, *a.Lon)
	return d * math.Sin(bearing), d * math.Cos(bearing)
}
func motion(a Aircraft) bool {
	return a.Speed != nil && a.Track != nil && finite(*a.Speed) && finite(*a.Track) && *a.Speed >= 15 && *a.Speed <= 750 && *a.Track >= 0 && *a.Track <= 360
}
func validPosition(a Aircraft) bool {
	return Identity(a.Hex) != "" && a.Lat != nil && a.Lon != nil && finite(*a.Lat) && finite(*a.Lon) && math.Abs(*a.Lat) <= 90 && math.Abs(*a.Lon) <= 180 && a.SeenPos != nil && finite(*a.SeenPos) && *a.SeenPos >= 0 && *a.SeenPos <= 30
}
func altitudeCandidate(c Config, a Aircraft) (Sample, bool) {
	c.Radius = math.Pi * 3958.7613
	return Qualify(c, a)
}

// Predictions only prioritize requests, never generate a notification.
func DesiredInterval(c Config, s Snapshot) time.Duration {
	return desiredInterval(c, s, true)
}

// StraightTrackInterval preserves the previous scheduler for replay comparisons.
func StraightTrackInterval(c Config, s Snapshot) time.Duration {
	return desiredInterval(c, s, false)
}

func desiredInterval(c Config, s Snapshot, checkTurns bool) time.Duration {
	base := BaseInterval(c)
	if !c.Adaptive {
		return base
	}
	// At shorter budgets the replay found little near-overhead benefit from
	// these extra checks. Use them when the normal quiet wait is longest.
	checkTurns = checkTurns && base >= 180*time.Second
	best := QuietInterval(c)
	for _, a := range s.Aircraft {
		if !validPosition(a) || string(a.Baro) == `"ground"` {
			continue
		}
		x, y := xy(c, a)
		d := math.Hypot(x, y)
		if d <= c.Radius {
			best = min(best, base)
			continue
		}
		if !motion(a) {
			if d < c.Radius+5 {
				best = min(best, base)
			}
			continue
		}
		v := *a.Speed * milesPerNM / 3600
		h := *a.Track * math.Pi / 180
		vx, vy := v*math.Sin(h), v*math.Cos(h)
		t := -(x*vx+y*vy)/(v*v) - *a.SeenPos
		cross := math.Abs(x*vy-y*vx) / v
		if t < 0 {
			continue
		}
		if cross > c.Radius+min(1, max(.25, d*.03)) {
			// A closing aircraft could turn inward. Recheck around the earliest
			// it could reach the inner quarter-radius at its observed speed.
			// Limit the lookahead and skip nearly tangential traffic.
			if checkTurns && cross <= .8*d {
				earliest := (d-c.Radius/4)/v - *a.SeenPos
				if earliest <= 150 {
					best = min(best, time.Duration(max(10, earliest))*time.Second)
				}
			}
			continue
		}
		// Aim near the center of the crossing, not well before entry: a scarce
		// token spent too early may prevent a confirming observation.
		halfDwell := math.Sqrt(max(0, c.Radius*c.Radius-cross*cross)) / v
		target := t - min(10, halfDwell*.25)
		best = min(best, time.Duration(max(10, target))*time.Second)
	}
	return best
}

type observation struct {
	Aircraft Aircraft
	At       time.Time
}

func angleDiff(a, b float64) float64 { return math.Abs(math.Mod(a-b+540, 360) - 180) }

// Retrospective inference only: two fresh consecutive observations, compatible
// speed/track/altitude, endpoints outside and a conservative interior margin.
func crossing(c Config, prev observation, a Aircraft, now time.Time) (Sample, bool) {
	var empty Sample
	if !validPosition(prev.Aircraft) || !validPosition(a) || !motion(prev.Aircraft) || !motion(a) || *prev.Aircraft.SeenPos > 15 || *a.SeenPos > 15 {
		return empty, false
	}
	p, ok := altitudeCandidate(c, prev.Aircraft)
	if !ok || p.Alt == nil {
		return empty, false
	}
	q, ok := altitudeCandidate(c, a)
	if !ok || q.Alt == nil || p.AltBasis != q.AltBasis {
		return empty, false
	}
	if c.AGL {
		raw := c
		raw.AGL = false
		raw.MinAlt = -1e6
		raw.MaxAlt = 1e6
		p0, _ := altitudeCandidate(raw, prev.Aircraft)
		q0, _ := altitudeCandidate(raw, a)
		if p0.AltBasis != q0.AltBasis {
			return empty, false
		}
	}
	elapsed := now.Sub(prev.At).Seconds() + *prev.Aircraft.SeenPos - *a.SeenPos
	if elapsed < 5 || elapsed > 180 {
		return empty, false
	}
	x, y := xy(c, prev.Aircraft)
	u, v := xy(c, a)
	dx, dy := u-x, v-y
	length := math.Hypot(dx, dy)
	if math.Hypot(x, y) <= c.Radius || math.Hypot(u, v) <= c.Radius || length == 0 {
		return empty, false
	}
	speed := length / elapsed * 3600 / milesPerNM
	avg := (*prev.Aircraft.Speed + *a.Speed) / 2
	if math.Abs(speed-avg) > max(15, .15*avg) || math.Abs(*prev.Aircraft.Speed-*a.Speed) > max(20, .15*avg) {
		return empty, false
	}
	heading := math.Mod(math.Atan2(dx, dy)*180/math.Pi+360, 360)
	if angleDiff(heading, *prev.Aircraft.Track) > 10 || angleDiff(heading, *a.Track) > 10 || math.Abs(*p.Alt-*q.Alt) > 2500*elapsed/60 {
		return empty, false
	}
	f := -(x*dx + y*dy) / (length * length)
	if f <= 0 || f >= 1 {
		return empty, false
	}
	d := math.Hypot(x+f*dx, y+f*dy)
	if d+max(.05, .1*c.Radius) > c.Radius {
		return empty, false
	}
	alt := *p.Alt + f*(*q.Alt-*p.Alt)
	q.Alt = &alt
	q.Distance = d
	q.Estimated = true
	return q, true
}

func RetryDelay(base time.Duration, fail int, err error) time.Duration {
	wait := max(base, min(5*time.Minute, base*time.Duration(1<<min(fail, 5))))
	var he HTTPError
	if errors.As(err, &he) {
		wait = max(wait, he.Retry)
		if he.Code == 401 || he.Code == 403 {
			wait = max(wait, 15*time.Minute)
		}
	}
	return wait
}
