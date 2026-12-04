package core

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestProviderRules(t *testing.T) {
	for _, v := range []struct {
		provider, key       string
		feeder              bool
		interval, base, cap int
		valid               bool
	}{
		{"adsb.lol", "", false, 10, 180, 500, true}, {"adsb.lol", "k", false, 10, 90, 1000, true}, {"adsb.lol", "k", true, 10, 15, 7200, true}, {"adsb.lol", "", true, 10, 180, 500, true}, {"adsb.fi", "", false, 10, 10, 0, true}, {"flyitalyadsb.com", "k", false, 10, 10, 300000, true}, {"flyitalyadsb.com", "", false, 10, 10, 300000, false}, {"airplanes.live", "", false, 600, 600, 0, true}, {"unknown", "", false, 10, 10, 0, false},
	} {
		t.Run(fmt.Sprintf("%s-%d-%v-%v", v.provider, v.base, v.feeder, v.valid), func(t *testing.T) {
			c := Defaults()
			c.Provider = v.provider
			c.APIKey = v.key
			c.FeederKey = v.feeder
			c.Interval = v.interval
			limit, _ := Quota(c, time.Now())
			if int(BaseInterval(c).Seconds()) != v.base || limit != v.cap || (c.Validate() == nil) != v.valid {
				t.Fatal(c, limit, BaseInterval(c), c.Validate())
			}
		})
	}
}
func TestProviderEndpointAndCredentials(t *testing.T) {
	for _, v := range []struct{ provider, path, key, wantKey string }{{"adsb.lol", "/point/0.000000/0.000000/3", "lol", "lol"}, {"adsb.fi", "/lat/0.000000/lon/0.000000/dist/3", "do not send", ""}, {"flyitalyadsb.com", "/point/0.000000/0.000000/3", "fia", "fia"}, {"airplanes.live", "/point/0.000000/0.000000/3", "do not send", ""}} {
		t.Run(v.provider, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != v.path || r.Header.Get("x-api-key") != v.wantKey {
					t.Errorf("path=%s key=%q", r.URL.Path, r.Header.Get("x-api-key"))
				}
				fmt.Fprint(w, `{"ac":[],"total":0,"msg":"No error"}`)
			}))
			defer srv.Close()
			c := Defaults()
			c.Provider = v.provider
			c.APIKey = v.key
			c.Adaptive = false
			c.EstimatedCrossings = false
			cl := NewClient()
			cl.LiveBase = srv.URL
			if _, e := cl.Snapshot(context.Background(), c); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestBudgetRateAndSerialization(t *testing.T) {
	c := Defaults()
	now := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	b := Budget{}
	if !b.Reserve(c, now) || b.Reserve(c, now) || b.Reserve(c, now.Add(179*time.Second)) {
		t.Fatal("initial allowance")
	}
	// Idle time can earn a small burst, but cannot exceed three tokens.
	later := now.Add(2 * time.Hour)
	if !b.Reserve(c, later) || !b.Reserve(c, later.Add(10*time.Second)) || !b.Reserve(c, later.Add(20*time.Second)) || b.Reserve(c, later.Add(30*time.Second)) {
		t.Fatal("burst not bounded")
	}
	raw, _ := json.Marshal(b)
	var restored Budget
	if json.Unmarshal(raw, &restored) != nil || restored.Reserve(c, later.Add(30*time.Second)) {
		t.Fatal("restart reset quota")
	}
	if restored.Reserve(c, now) {
		t.Fatal("clock rollback minted quota")
	}
}
func TestBudgetHardLimits(t *testing.T) {
	for _, provider := range []string{"adsb.lol", "flyitalyadsb.com"} {
		t.Run(provider, func(t *testing.T) {
			c := Defaults()
			c.Provider = provider
			c.APIKey = "key"
			now := time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC)
			cap, reset := Quota(c, now)
			b := Budget{Tokens: 3, Updated: now, Reset: reset, Used: cap - 1, RateSeconds: BaseInterval(c).Seconds()}
			if !b.Reserve(c, now) || b.Reserve(c, now.Add(10*time.Second)) || !b.Ready(c, now).Equal(reset) {
				t.Fatal(b, reset)
			}
			if !b.Reserve(c, reset) || b.Used != 1 {
				t.Fatal("UTC reset failed", b)
			}
		})
	}
}
func TestBudgetLongRunAndFixed(t *testing.T) {
	for _, adaptive := range []bool{false, true} {
		c := Defaults()
		c.Adaptive = adaptive
		start := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
		var b Budget
		count := 0
		var last time.Time
		for s := 0; s < 86400; s++ {
			n := start.Add(time.Duration(s) * time.Second)
			if b.Reserve(c, n) {
				if !last.IsZero() && !adaptive && n.Sub(last) < BaseInterval(c) {
					t.Fatal("fixed interval violated")
				}
				last = n
				count++
			}
		}
		if count > 480 || count < 479 {
			t.Fatal(count)
		}
	}
}
func TestBudgetChangingPlan(t *testing.T) {
	c := Defaults()
	c.APIKey = "feeder"
	c.FeederKey = true
	c.Interval = 10
	n := time.Now()
	b := Budget{}
	b.Reserve(c, n)
	c.FeederKey = false
	c.APIKey = ""
	if b.Reserve(c, n.Add(15*time.Second)) {
		t.Fatal("downgrade minted quota")
	}
	if !b.Reserve(c, n.Add(180*time.Second)) {
		t.Fatal("downgrade blocked valid request")
	}
}
func atMiles(c Config, x, y, knots, heading float64) Aircraft {
	a := plane()
	a.Hex = "abc123"
	a.Lat = ptr(c.Lat + y/3958.7613*180/math.Pi)
	a.Lon = ptr(c.Lon + x/3958.7613*180/math.Pi/math.Cos(c.Lat*math.Pi/180))
	a.Speed = ptr(knots)
	a.Track = ptr(heading)
	a.SeenPos = ptr(1)
	return a
}
func smartConfig() Config { c := Defaults(); c.Lat = 0; c.Lon = 0; c.Radius = 2; return c }
func TestSearchRadiusAndSchedule(t *testing.T) {
	c := smartConfig()
	if SearchRadius(c) < 60 || SearchRadius(c) > 202 {
		t.Fatal(SearchRadius(c))
	}
	n := time.Now()
	for _, tt := range []struct {
		name string
		a    []Aircraft
		want time.Duration
	}{{"quiet", nil, 360 * time.Second}, {"inbound", []Aircraft{atMiles(c, -5, 0, 450, 90)}, 30 * time.Second}, {"outbound", []Aircraft{atMiles(c, -5, 0, 450, 270)}, 360 * time.Second}, {"inside", []Aircraft{atMiles(c, 0, 0, 450, 90)}, 180 * time.Second}, {"invalid", []Aircraft{{}}, 360 * time.Second}, {"passing far", []Aircraft{atMiles(c, -5, 15, 450, 90)}, 360 * time.Second}} {
		t.Run(tt.name, func(t *testing.T) {
			got := DesiredInterval(c, Snapshot{tt.a, n})
			if math.Abs((got - tt.want).Seconds()) > 2 {
				t.Fatal(got, tt.want)
			}
		})
	}
	c.Adaptive = false
	c.EstimatedCrossings = false
	if SearchRadius(c) != 2 || DesiredInterval(c, Snapshot{}) != 180*time.Second {
		t.Fatal("disabled feature changes behavior")
	}
}
func TestScheduleChecksForTurnsTowardOverhead(t *testing.T) {
	c := smartConfig()
	now := time.Unix(180000, 0)
	for _, test := range []struct {
		name        string
		x, y, track float64
		age         float64
		want        time.Duration
	}{
		{"closing but projected to miss", -10, 6, 90, 1, 98 * time.Second},
		{"could not arrive soon enough", -25, 15, 90, 1, 360 * time.Second},
		{"nearly tangential", -5, 15, 90, 1, 360 * time.Second},
		{"moving away", -10, 6, 270, 1, 360 * time.Second},
		{"stale", -10, 6, 90, 31, 360 * time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			a := atMiles(c, test.x, test.y, 350, test.track)
			a.SeenPos = &test.age
			snapshot := Snapshot{Aircraft: []Aircraft{a}, At: now}
			if got := DesiredInterval(c, snapshot); got != test.want {
				t.Fatalf("wait = %v, want %v", got, test.want)
			}
			var tracker Tracker
			if events := tracker.Detect(c, snapshot.Aircraft, now); len(events) != 0 {
				t.Fatalf("outside observation generated an alert: %v", events)
			}
		})
	}
	c.Provider, c.Interval = "adsb.fi", 90
	snapshot := Snapshot{Aircraft: []Aircraft{atMiles(c, -10, 6, 350, 90)}, At: now}
	if got := DesiredInterval(c, snapshot); got != 180*time.Second {
		t.Fatalf("shorter request budget changed its quiet interval: %v", got)
	}
}

func TestRetrospectiveCrossingEdges(t *testing.T) {
	c := smartConfig()
	n := time.Now()
	a, b := atMiles(c, -5, 0, 300, 90), atMiles(c, 5, 0, 300, 90)
	elapsed := 104 * time.Second
	for _, tt := range []struct {
		name string
		edit func(*Config, *Aircraft, *Aircraft, *time.Duration)
		want bool
	}{
		{"straight", func(*Config, *Aircraft, *Aircraft, *time.Duration) {}, true},
		{"tangent", func(c *Config, a, b *Aircraft, d *time.Duration) {
			*a = atMiles(*c, -5, 1.95, 300, 90)
			*b = atMiles(*c, 5, 1.95, 300, 90)
		}, false},
		{"miss", func(c *Config, a, b *Aircraft, d *time.Duration) {
			*a = atMiles(*c, -5, 3, 300, 90)
			*b = atMiles(*c, 5, 3, 300, 90)
		}, false},
		{"turn", func(c *Config, a, b *Aircraft, d *time.Duration) { b.Track = ptr(115) }, false},
		{"implausible speed", func(c *Config, a, b *Aircraft, d *time.Duration) { b.Speed = ptr(700) }, false},
		{"stale", func(c *Config, a, b *Aircraft, d *time.Duration) { b.SeenPos = ptr(20) }, false},
		{"missing track", func(c *Config, a, b *Aircraft, d *time.Duration) { b.Track = nil }, false},
		{"long gap", func(c *Config, a, b *Aircraft, d *time.Duration) { *d = 181 * time.Second }, false},
		{"rollback", func(c *Config, a, b *Aircraft, d *time.Duration) { *d = -time.Second }, false},
		{"ground", func(c *Config, a, b *Aircraft, d *time.Duration) { b.Baro = json.RawMessage(`"ground"`) }, false},
		{"unknown altitude", func(c *Config, a, b *Aircraft, d *time.Duration) { c.IncludeUnknown = true; b.Baro = nil; b.Geom = nil }, false},
		{"mixed alt basis", func(c *Config, a, b *Aircraft, d *time.Duration) { b.Baro = nil; b.Geom = ptr(7500) }, false},
		{"altitude outside", func(c *Config, a, b *Aircraft, d *time.Duration) { b.Baro = json.RawMessage(`45000`) }, false},
		{"vertical jump", func(c *Config, a, b *Aircraft, d *time.Duration) { b.Baro = json.RawMessage(`20000`) }, false},
		{"inside endpoint", func(c *Config, a, b *Aircraft, d *time.Duration) { *b = atMiles(*c, 0, 0, 300, 90) }, false},
		{"stationary", func(c *Config, a, b *Aircraft, d *time.Duration) { *b = *a }, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			cc, aa, bb, dd := c, a, b, elapsed
			tt.edit(&cc, &aa, &bb, &dd)
			sample, ok := crossing(cc, observation{aa, n}, bb, n.Add(dd))
			if ok != tt.want {
				t.Fatal(ok, tt.want)
			}
			if ok && (!sample.Estimated || sample.Distance > .01) {
				t.Fatal(sample)
			}
		})
	}
}
func TestTrackerInferredAndObservedDedup(t *testing.T) {
	c := smartConfig()
	n := time.Now()
	a, b := atMiles(c, -5, 0, 300, 90), atMiles(c, 5, 0, 300, 90)
	var tr Tracker
	if len(tr.Detect(c, []Aircraft{a}, n)) != 0 {
		t.Fatal("future prediction emitted")
	}
	found := tr.Detect(c, []Aircraft{b, b}, n.Add(104*time.Second))
	if len(found) != 1 || !found[0].Estimated || !strings.Contains((Event{Sample: found[0]}).Title(), "Estimated") || !strings.Contains((Event{Sample: found[0]}).Lines(), "Estimated crossing") {
		t.Fatal(found)
	}
	if len(tr.Detect(c, []Aircraft{atMiles(c, 0, 0, 300, 90)}, n.Add(120*time.Second))) != 0 {
		t.Fatal("double alert")
	}
	tr = Tracker{}
	tr.Detect(c, []Aircraft{a}, n)
	tr.ClearObservations()
	if len(tr.Detect(c, []Aircraft{b}, n.Add(104*time.Second))) != 0 {
		t.Fatal("inferred across error")
	}
	tr = Tracker{}
	c.EstimatedCrossings = false
	tr.Detect(c, []Aircraft{a}, n)
	if len(tr.Detect(c, []Aircraft{b}, n.Add(104*time.Second))) != 0 {
		t.Fatal("disabled estimates")
	}
}
func TestObservedTakesPrecedence(t *testing.T) {
	c := smartConfig()
	n := time.Now()
	var tr Tracker
	tr.Detect(c, []Aircraft{atMiles(c, -5, 0, 300, 90)}, n)
	s := tr.Detect(c, []Aircraft{atMiles(c, 0, 0, 300, 90)}, n.Add(52*time.Second))
	if len(s) != 1 || s[0].Estimated {
		t.Fatal(s)
	}
	if len(tr.Detect(c, []Aircraft{atMiles(c, 5, 0, 300, 90)}, n.Add(104*time.Second))) != 0 {
		t.Fatal("duplicate confirmed encounter")
	}
}
func TestAntimeridianCrossing(t *testing.T) {
	c := smartConfig()
	c.Lon = 179.99
	n := time.Now()
	a, b := atMiles(c, -5, 0, 300, 90), atMiles(c, 5, 0, 300, 90)
	*b.Lon -= 360
	s, ok := crossing(c, observation{a, n}, b, n.Add(104*time.Second))
	if !ok || s.Distance > .01 {
		t.Fatal(s, ok)
	}
}

func TestLongProviderRetryAfter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "2592000")
		w.WriteHeader(429)
	}))
	defer srv.Close()
	c := Defaults()
	cl := NewClient()
	cl.LiveBase = srv.URL
	_, e := cl.Snapshot(context.Background(), c)
	h, ok := e.(HTTPError)
	if !ok || h.Retry != 30*24*time.Hour {
		t.Fatal(e, h)
	}
}
func TestFreshestOutsideSuppressesStaleInside(t *testing.T) {
	c := smartConfig()
	n := time.Now()
	inside := atMiles(c, 0, 0, 300, 90)
	outside := atMiles(c, 5, 0, 300, 90)
	inside.SeenPos = ptr(5)
	outside.SeenPos = ptr(1)
	var tr Tracker
	if len(tr.Detect(c, []Aircraft{inside, outside}, n)) != 0 {
		t.Fatal("stale duplicate qualified")
	}
}
func FuzzCrossing(f *testing.F) {
	f.Add(-5., 0., 5., 0., 300., 90., 104.)
	f.Add(-2., 2., 2., 2., 200., 90., 60.)
	f.Fuzz(func(t *testing.T, x, y, u, v, speed, track, seconds float64) {
		for _, v := range []float64{x, y, u, v, speed, track, seconds} {
			if !finite(v) || math.Abs(v) > 10000 {
				return
			}
		}
		c := smartConfig()
		a, b := atMiles(c, x, y, speed, track), atMiles(c, u, v, speed, track)
		n := time.Now()
		s, ok := crossing(c, observation{a, n}, b, n.Add(time.Duration(seconds*float64(time.Second))))
		if ok && (!s.Estimated || !finite(s.Distance) || s.Distance < 0 || s.Distance > c.Radius || s.Alt == nil || !finite(*s.Alt)) {
			t.Fatal(s)
		}
	})
}
