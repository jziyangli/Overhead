package core

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func ptr(v float64) *float64 { return &v }
func plane() Aircraft {
	return Aircraft{Hex: "abc123", Flight: "ASA123 ", Lat: ptr(47), Lon: ptr(-122), Baro: json.RawMessage("7500"), SeenPos: ptr(2)}
}
func config() Config { c := Defaults(); c.Lat = 47; c.Lon = -122; c.Configured = true; return c }
func TestDistance(t *testing.T) {
	if d := Distance(0, 0, 0, 1); math.Abs(d-69.0934) > .01 {
		t.Fatal(d)
	}
	if d := Distance(0, 179.9, 0, -179.9); math.Abs(d-13.8187) > .01 {
		t.Fatal(d)
	}
}
func TestQualification(t *testing.T) {
	c := config()
	a := plane()
	s, ok := Qualify(c, a)
	if !ok || *s.Alt != 7500 || s.Distance != 0 {
		t.Fatal(s, ok)
	}
	a.Lon = ptr(-121.9)
	if _, ok := Qualify(c, a); ok {
		t.Fatal("outside radius")
	}
	a = plane()
	a.Baro = json.RawMessage(`"ground"`)
	if _, ok := Qualify(c, a); ok {
		t.Fatal("ground")
	}
	a = plane()
	a.SeenPos = ptr(31)
	if _, ok := Qualify(c, a); ok {
		t.Fatal("stale")
	}
	a = plane()
	a.SeenPos = nil
	if _, ok := Qualify(c, a); ok {
		t.Fatal("missing freshness")
	}
	a = plane()
	a.Baro = nil
	if _, ok := Qualify(c, a); ok {
		t.Fatal("unknown")
	}
	c.IncludeUnknown = true
	if _, ok := Qualify(c, a); !ok {
		t.Fatal("unknown opted in")
	}
	a = plane()
	c.AGL = true
	c.Elevation = 500
	c.MaxAlt = 7100
	s, ok = Qualify(c, a)
	if !ok || *s.Alt != 7000 {
		t.Fatal(s, ok)
	}
	c.MaxAlt = 6999
	if _, ok := Qualify(c, a); ok {
		t.Fatal("altitude")
	}
}
func TestTracker(t *testing.T) {
	c := config()
	tr := Tracker{}
	p := []Aircraft{plane(), plane()}
	departed := plane()
	departed.Lat = ptr(47.1)
	outside := []Aircraft{departed}
	now := time.Now()
	for _, v := range []struct {
		minutes int
		planes  []Aircraft
		want    int
	}{
		{0, p, 1}, {1, p, 0}, {2, nil, 0}, {3, p, 0},
		{9, p, 0}, {30, p, 0}, // no repeat, even after long polling gap
		{31, nil, 0}, {32, p, 0}, // single missed observation
		{33, nil, 0}, {34, nil, 0}, {35, p, 0}, // returns before cooldown
		{36, nil, 0}, {37, nil, 0}, {41, p, 0}, // tracking interruption
		{43, outside, 0}, {44, outside, 0}, {49, p, 1}, // observed departure and return
		{50, p, 0},
	} {
		if n := len(tr.Detect(c, v.planes, now.Add(time.Duration(v.minutes)*time.Minute))); n != v.want {
			t.Fatalf("minute %d: got %d, want %d", v.minutes, n, v.want)
		}
	}
}
func TestTrackerRestart(t *testing.T) {
	c := config()
	now := time.Now()
	tr := Tracker{}
	p := []Aircraft{plane()}
	if len(tr.Detect(c, p, now)) != 1 {
		t.Fatal("first encounter")
	}
	b, err := json.Marshal(TrackerState{Version: 1, Lat: c.Lat, Lon: c.Lon, Tracker: tr})
	if err != nil {
		t.Fatal(err)
	}
	var saved TrackerState
	if err = json.Unmarshal(b, &saved); err != nil {
		t.Fatal(err)
	}
	restored := saved.For(c)
	if len(restored.Detect(c, p, now.Add(8*time.Minute))) != 0 {
		t.Fatal("restart duplicated active encounter")
	}
	c.Lon += 1
	if saved.For(c).Aircraft != nil {
		t.Fatal("new center inherited old state")
	}
}

func TestTrackingLossAcrossSleepAndUpgrade(t *testing.T) {
	c := config()
	start := time.Unix(1700000000, 0)
	a := plane()
	tr := Tracker{}
	tr.Detect(c, []Aircraft{a}, start)
	for i := 1; i <= 4; i++ {
		tr.Detect(c, nil, start.Add(time.Duration(i)*time.Minute))
	}
	// Old journal recorded absence only. A resume must not promote that to an exit.
	p := tr.Aircraft["abc123"]
	p.Outside = true
	p.Misses = 2
	p.FirstMiss = start.Add(time.Minute)
	tr.Aircraft["abc123"] = p
	b, err := json.Marshal(tr)
	if err != nil {
		t.Fatal(err)
	}
	var restarted Tracker
	if err = json.Unmarshal(b, &restarted); err != nil {
		t.Fatal(err)
	}
	if got := restarted.Detect(c, []Aircraft{a}, start.Add(3*time.Hour)); len(got) != 0 {
		t.Fatal(got)
	}
}
func TestDifferentAircraftSameCallsign(t *testing.T) {
	a, b := plane(), plane()
	b.Hex = "def456"
	tr := Tracker{}
	if len(tr.Detect(config(), []Aircraft{a, b}, time.Now())) != 2 {
		t.Fatal("different aircraft must alert independently")
	}
}
func TestTrackerExpiresAfterLongBlindPeriod(t *testing.T) {
	tr := Tracker{}
	c := config()
	now := time.Now()
	p := []Aircraft{plane()}
	tr.Detect(c, p, now)
	if len(tr.Detect(c, p, now.Add(25*time.Hour))) != 1 {
		t.Fatal("stale encounter not expired")
	}
}
func TestHTTP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/point/47.000000/-122.000000/3":
			w.Write([]byte(`{"ac":[{"hex":"abc123","flight":"ASA123 ","lat":47,"lon":-122,"alt_baro":7500,"seen_pos":2}],"total":1,"msg":"No error"}`))
		case "/callsign/ASA123":
			w.Write([]byte(`{"response":{"flightroute":{"callsign_iata":"AS123","airline":{"name":"Alaska Airlines"},"origin":{"iata_code":"SEA","municipality":"Seattle"},"destination":{"iata_code":"LAX","municipality":"Los Angeles"}}}}`))
		case "/aircraft/abc123":
			w.Write([]byte(`{"response":{"aircraft":{"manufacturer":"Boeing","type":"737-900","registration":"N123XX"}}}`))
		default:
			t.Errorf("bad path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	client := NewClient()
	client.LiveBase = srv.URL
	client.DBBase = srv.URL
	c := config()
	c.Adaptive = false
	c.EstimatedCrossings = false
	a, e := client.Nearby(context.Background(), c)
	if e != nil || len(a) != 1 {
		t.Fatal(a, e)
	}
	d := client.Lookup(context.Background(), a[0])
	s, _ := Qualify(config(), a[0])
	event := Event{Sample: s, Detail: d}
	if event.Title() != "ASA123" || !strings.Contains(event.Full(), "SEA → LAX") || !strings.Contains(event.Full(), "Boeing 737-900") {
		t.Fatal(event.Full())
	}
}
func TestRateLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Retry-After", "60"); w.WriteHeader(429) }))
	defer srv.Close()
	client := NewClient()
	client.LiveBase = srv.URL
	_, e := client.Nearby(context.Background(), config())
	h, ok := e.(HTTPError)
	if !ok || h.Retry != time.Minute {
		t.Fatal(e)
	}
}
func TestValidation(t *testing.T) {
	c := Defaults()
	if e := c.Validate(); e != nil {
		t.Fatal(e)
	}
	c.Lat = math.NaN()
	if c.Validate() == nil {
		t.Fatal("NaN")
	}
	c = Defaults()
	c.MinAlt = 50000
	if c.Validate() == nil {
		t.Fatal("range")
	}
	c = Defaults()
	c.Interval = 0
	if c.Validate() == nil {
		t.Fatal("interval")
	}
}
