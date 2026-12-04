package core

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Lat, Lon, Radius, MinAlt, MaxAlt, Elevation       float64
	Configured, AGL, IncludeUnknown, Enabled, Startup bool
	Interval, Reentry                                 int
	Provider, APIKey                                  string
	EncryptedAPIKey                                   string
	LookupDepartures                                  bool
	EncryptedHistoryKey                               string
	HistoryKey                                        string `json:"-"`
	Adaptive, EstimatedCrossings, FeederKey           bool
}

func Defaults() Config {
	return Config{Radius: 2, MaxAlt: 40000, Interval: 180, Reentry: 5, Enabled: true, Startup: true, Provider: "adsb.lol", Adaptive: true, EstimatedCrossings: true}
}
func (c Config) Validate() error {
	for _, v := range []float64{c.Lat, c.Lon, c.Radius, c.MinAlt, c.MaxAlt, c.Elevation} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("Values must be finite")
		}
	}
	if c.Lat < -90 || c.Lat > 90 || c.Lon < -180 || c.Lon > 180 {
		return fmt.Errorf("Latitude must be -90 to 90; longitude -180 to 180")
	}
	if c.Radius < .1 || c.Radius > 50 {
		return fmt.Errorf("Radius must be 0.1–50 statute miles")
	}
	if c.MinAlt < -1500 || c.MaxAlt > 100000 || c.MinAlt > c.MaxAlt {
		return fmt.Errorf("Altitude range must be ordered, between -1500 and 100000 ft")
	}
	if c.Elevation < -1500 || c.Elevation > 30000 {
		return fmt.Errorf("Site elevation must be -1500 to 30000 ft")
	}
	if c.Interval < 10 || c.Interval > 600 || c.Reentry < 1 || c.Reentry > 120 {
		return fmt.Errorf("Polling: 10–600 seconds; re-entry: 1–120 minutes")
	}
	if c.Provider != "adsb.lol" && c.Provider != "airplanes.live" && c.Provider != "adsb.fi" && c.Provider != "flyitalyadsb.com" {
		return fmt.Errorf("Unknown provider")
	}
	if c.Provider == "flyitalyadsb.com" && strings.TrimSpace(c.APIKey) == "" {
		return fmt.Errorf("FlyItalyADSB requires an API key")
	}
	if c.LookupDepartures && strings.TrimSpace(c.DepartureKey()) == "" {
		return fmt.Errorf("A FlyItalyADSB key is required for departure lookups")
	}
	return nil
}
func Dir() (string, error) {
	d, e := os.UserConfigDir()
	if e != nil {
		return "", e
	}
	return filepath.Join(d, "Overhead"), nil
}
func Load(name string, v any) error {
	dir, e := Dir()
	if e != nil {
		return e
	}
	b, e := os.ReadFile(filepath.Join(dir, name))
	if e != nil {
		return e
	}
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return fmt.Errorf("Empty saved data in %s", name)
	}
	return json.Unmarshal(b, v)
}
func Save(name string, v any) error {
	dir, e := Dir()
	if e != nil {
		return e
	}
	if e := os.MkdirAll(dir, 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(v, "", "  ")
	if e != nil {
		return e
	}
	f, e := os.CreateTemp(dir, ".tmp-")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e != nil {
		f.Close()
		return e
	}
	if e = f.Sync(); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

type Aircraft struct {
	Hex     string          `json:"hex"`
	Flight  string          `json:"flight"`
	Reg     string          `json:"r"`
	Type    string          `json:"t"`
	Desc    string          `json:"desc"`
	Lat     *float64        `json:"lat"`
	Lon     *float64        `json:"lon"`
	Baro    json.RawMessage `json:"alt_baro"`
	Geom    *float64        `json:"alt_geom"`
	Speed   *float64        `json:"gs"`
	Track   *float64        `json:"track"`
	Climb   *float64        `json:"baro_rate,omitempty"`
	SeenPos *float64        `json:"seen_pos"`
	Seen    *float64        `json:"seen"`
}
type Sample struct {
	Aircraft
	InferredOrigin string `json:",omitempty"`
	Distance       float64
	Alt            *float64
	AltBasis       string
	Estimated      bool
}

func Distance(lat1, lon1, lat2, lon2 float64) float64 {
	r := math.Pi / 180
	a := math.Pow(math.Sin((lat2-lat1)*r/2), 2) + math.Cos(lat1*r)*math.Cos(lat2*r)*math.Pow(math.Sin((lon2-lon1)*r/2), 2)
	return 3958.7613 * 2 * math.Asin(math.Sqrt(math.Min(1, a)))
}
func finite(n float64) bool { return !math.IsNaN(n) && !math.IsInf(n, 0) }

// ICAO or provider-assigned non-ICAO address; never use flight number as identity.
func Identity(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	raw := strings.TrimPrefix(h, "~")
	if len(raw) != 6 {
		return ""
	}
	for _, r := range raw {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return ""
		}
	}
	return h
}
func Qualify(c Config, a Aircraft) (Sample, bool) {
	s := Sample{Aircraft: a}
	if Identity(a.Hex) == "" || a.Lat == nil || a.Lon == nil || !finite(*a.Lat) || !finite(*a.Lon) || math.Abs(*a.Lat) > 90 || math.Abs(*a.Lon) > 180 {
		return s, false
	}
	if a.SeenPos == nil || !finite(*a.SeenPos) || *a.SeenPos > 30 || *a.SeenPos < 0 {
		return s, false
	}
	if string(a.Baro) == `"ground"` {
		return s, false
	}
	s.Distance = Distance(c.Lat, c.Lon, *a.Lat, *a.Lon)
	if s.Distance > c.Radius {
		return s, false
	}
	var n float64
	if len(a.Baro) > 0 && string(a.Baro) != "null" && json.Unmarshal(a.Baro, &n) == nil && finite(n) {
		s.Alt = &n
		s.AltBasis = "pressure alt."
	} else if a.Geom != nil && finite(*a.Geom) {
		n = *a.Geom
		s.Alt = &n
		s.AltBasis = "GNSS"
	}
	if s.Alt == nil {
		return s, c.IncludeUnknown
	}
	if c.AGL {
		n -= c.Elevation
		s.AltBasis = "above site (est.)"
	}
	return s, n >= c.MinAlt && n <= c.MaxAlt
}

// Presence is keyed by ICAO aircraft identity, not by callsign or flight number.
// Only successful snapshots advance the exit state. Failed API calls do not.
type Presence struct {
	LastSeen            time.Time
	FirstMiss           time.Time
	Misses              int
	Outside             bool
	LastExitObservation time.Time
}
type Tracker struct {
	Aircraft     map[string]Presence
	LastSnapshot time.Time
	previous     map[string]observation
	departures   map[string]departureEvidence
}

// A saved tracker is specific to its monitoring center, but survives changes
// to filters, polling intervals and providers at that center.
type TrackerState struct {
	Version  int
	Lat, Lon float64
	Tracker  Tracker
}

func (s TrackerState) For(c Config) Tracker {
	if (s.Version == 1 || s.Version == 2) && Distance(s.Lat, s.Lon, c.Lat, c.Lon) < 0.01 {
		return s.Tracker
	}
	return Tracker{}
}
func (t *Tracker) ClearObservations() { t.previous = nil; t.departures = nil }
func (t *Tracker) Detect(c Config, planes []Aircraft, now time.Time) []Sample {
	if !t.LastSnapshot.IsZero() && !now.After(t.LastSnapshot) {
		return nil
	}
	t.LastSnapshot = now
	if t.Aircraft == nil {
		t.Aircraft = map[string]Presence{}
	}
	// Keep only the freshest valid observation per identity, even outside the alert radius.
	current := map[string]observation{}
	var identities []string
	for _, a := range planes {
		if !validPosition(a) {
			continue
		}
		k := Identity(a.Hex)
		old, ok := current[k]
		if !ok {
			identities = append(identities, k)
		}
		if !ok || *a.SeenPos < *old.Aircraft.SeenPos {
			current[k] = observation{a, now}
		}
	}
	previous := t.previous
	t.previous = current
	departures := make(map[string]departureEvidence)
	// One deterministic observation per identity, with direct observations taking priority.
	seen := map[string]Sample{}
	var order []string
	for _, k := range identities {
		o := current[k]
		last, tracked := previous[k]
		firstFix := !tracked || now.Sub(last.At) > 90*time.Second
		departure, hasDeparture := updateDeparture(t.departures[k], o.Aircraft, now, firstFix)
		if hasDeparture {
			departures[k] = departure
		}
		s, ok := Qualify(c, o.Aircraft)
		if !ok && c.EstimatedCrossings {
			if p, exists := previous[k]; exists {
				s, ok = crossing(c, p, o.Aircraft, now)
			}
		}
		if ok {
			if hasDeparture && departure.confirmedClimb && !s.Estimated {
				s.InferredOrigin = departure.runway.airport
			}
			seen[k] = s
			order = append(order, k)
		}
	}
	t.departures = departures
	// A 24-hour blind period cannot reasonably identify the same encounter.
	for k, p := range t.Aircraft {
		if now.Sub(p.LastSeen) >= 24*time.Hour {
			delete(t.Aircraft, k)
			continue
		}
		if _, ok := seen[k]; ok {
			continue
		}
		// A missing aircraft (even in a successful response) provides no
		// evidence that it left. Count distinct fixes beyond the alert boundary.
		fix, ok := current[k]
		if !ok {
			continue
		}
		a := fix.Aircraft
		if Distance(c.Lat, c.Lon, *a.Lat, *a.Lon) <= c.Radius && string(a.Baro) != `"ground"` {
			continue
		}
		at := now.Add(-time.Duration(*a.SeenPos * float64(time.Second)))
		if !at.After(p.LastSeen) || !at.After(p.LastExitObservation) {
			continue
		}
		if p.LastExitObservation.IsZero() {
			// Older journals counted absent reports. Start fresh on actual evidence.
			p.Misses = 0
			p.Outside = false
			p.FirstMiss = at
		}
		p.LastExitObservation = at
		if p.Misses < 2 {
			p.Misses++
		}
		if p.Misses >= 2 {
			p.Outside = true
		}
		t.Aircraft[k] = p
	}
	var out []Sample
	for _, k := range order {
		p, exists := t.Aircraft[k]
		if !exists || (p.Outside && !p.LastExitObservation.IsZero() && now.Sub(p.FirstMiss) >= time.Duration(c.Reentry)*time.Minute) {
			out = append(out, seen[k])
		}
		// A continuously present aircraft never alerts just because time passed.
		t.Aircraft[k] = Presence{LastSeen: now}
	}
	return out
}

type Airport struct {
	IATA string `json:"iata_code"`
	ICAO string `json:"icao_code"`
	City string `json:"municipality"`
	Name string `json:"name"`
}

func (a Airport) Code() string { return First(a.IATA, a.ICAO, "?") }

type Route struct {
	IATA    string `json:"callsign_iata"`
	ICAO    string `json:"callsign_icao"`
	Airline *struct {
		Name string `json:"name"`
	} `json:"airline"`
	Origin      Airport `json:"origin"`
	Destination Airport `json:"destination"`
}
type Model struct {
	Type         string `json:"type"`
	Manufacturer string `json:"manufacturer"`
	Reg          string `json:"registration"`
}
type Detail struct {
	Route *Route
	Model *Model
}
type Event struct {
	Time           time.Time
	Sample         Sample
	Detail         Detail
	TrackRequested bool `json:",omitempty"`
	FromTrack      bool `json:",omitempty"`
}

// Normalize provider text before it reaches the line-oriented notification protocol.
func Clean(s string) string { return strings.Join(strings.Fields(s), " ") }
func First(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return Clean(s)
		}
	}
	return ""
}
func (e Event) Title() string {
	a := e.Sample
	f := strings.TrimSpace(a.Flight)
	title := First(f, a.Reg, strings.ToUpper(a.Hex), "Aircraft")
	if r := e.Detail.Route; r != nil && f != "" && strings.EqualFold(f, Clean(r.ICAO)) {
		reference := Clean(r.IATA)
		if r.Airline != nil {
			reference = Clean(r.Airline.Name + " " + reference)
		}
		if reference != "" {
			title += " · " + reference + " (callsign reference)"
		}
	}
	if a.Estimated {
		return "Estimated · " + title
	}
	return title
}
func (e Event) Lines() string {
	s := e.Sample
	model := First(s.Desc, s.Type, "Unknown aircraft model")
	reg := Clean(s.Reg)
	if m := e.Detail.Model; m != nil && (reg == "" || m.Reg == "" || strings.EqualFold(reg, Clean(m.Reg))) {
		model = First(strings.TrimSpace(m.Manufacturer+" "+m.Type), model)
		reg = First(reg, m.Reg)
	}
	route := "Route unavailable"
	if r := e.Detail.Route; r != nil {
		route = fmt.Sprintf("%s → %s (route lookup)", r.Origin.Code(), r.Destination.Code())
	}
	alt := "Altitude unknown"
	if s.Alt != nil {
		alt = fmt.Sprintf("%.0f ft %s", *s.Alt, s.AltBasis)
	}
	speed := ""
	if s.Speed != nil && finite(*s.Speed) && *s.Speed >= 0 {
		speed = fmt.Sprintf(" · %.0f kt", *s.Speed)
	}
	position := fmt.Sprintf("%.2f mi away", s.Distance)
	if s.Estimated {
		position = fmt.Sprintf("Estimated crossing · %.2f mi closest approach", s.Distance)
	}
	return fmt.Sprintf("%s\n%s%s\n%s · %s%s", route, model, optionalReg(reg), position, alt, speed)
}
func optionalReg(s string) string {
	if s == "" {
		return ""
	}
	return " · " + s
}
func (e Event) Full() string {
	x := e.Time.Local().Format("Jan 02 15:04:05") + "  " + e.Title() + "\n" + e.Lines()
	if r := e.Detail.Route; r != nil {
		x += "\n" + First(r.Origin.City, r.Origin.Name, "Unknown origin") + " → " + First(r.Destination.City, r.Destination.Name, "Unknown destination")
	}
	return x + "\nCallsign: " + First(e.Sample.Flight, "unknown") + " · ICAO: " + strings.ToUpper(e.Sample.Hex)
}

type Client struct {
	HTTP             *http.Client
	LiveBase, DBBase string
	HistoryBase      string
}

func NewClient() *Client {
	return &Client{HTTP: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}, DBBase: "https://api.adsbdb.com/v0"}
}

type HTTPError struct {
	Code  int
	Retry time.Duration
}

func (e HTTPError) Error() string { return fmt.Sprintf("HTTP %d", e.Code) }
func (c *Client) get(ctx context.Context, endpoint string, v any, key ...string) error {
	req, e := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if e != nil {
		return e
	}
	req.Header.Set("User-Agent", "Overhead/2.2 (personal aircraft alerts)")
	req.Header.Set("Accept", "application/json")
	if len(key) > 0 && key[0] != "" {
		req.Header.Set("x-api-key", key[0])
	}
	resp, e := c.HTTP.Do(req)
	if e != nil {
		// net/http includes the complete location-bearing URL in its error.
		if requestError, ok := e.(*url.Error); ok {
			return requestError.Err
		}
		return e
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		d := time.Duration(0)
		if n, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil {
			if n > 0 && n <= 366*24*3600 {
				d = time.Duration(n) * time.Second
			} else if n > 0 {
				d = 366 * 24 * time.Hour
			}
		} else if t, e := http.ParseTime(resp.Header.Get("Retry-After")); e == nil {
			d = max(0, min(366*24*time.Hour, time.Until(t)))
		}
		return HTTPError{resp.StatusCode, d}
	}
	const limit = 8 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return err
	}
	if len(b) > limit {
		return fmt.Errorf("Provider response too large")
	}
	return json.Unmarshal(b, v)
}

type Snapshot struct {
	Aircraft []Aircraft
	At       time.Time
}

func (c *Client) Nearby(ctx context.Context, cfg Config) ([]Aircraft, error) {
	s, e := c.Snapshot(ctx, cfg)
	return s.Aircraft, e
}
func (c *Client) Snapshot(ctx context.Context, cfg Config) (Snapshot, error) {
	base := c.LiveBase
	if base == "" {
		switch cfg.Provider {
		case "adsb.fi":
			base = "https://opendata.adsb.fi/api/v3"
		case "flyitalyadsb.com":
			base = "https://api.flyitalyadsb.com/api/aircraft/v2"
		default:
			base = "https://api." + cfg.Provider + "/v2"
		}
	}
	var r struct {
		AC    []Aircraft `json:"ac"`
		Total *int       `json:"total"`
		Msg   string     `json:"msg"`
		Now   float64    `json:"now"`
	}
	key := ""
	if cfg.Provider == "adsb.lol" || cfg.Provider == "flyitalyadsb.com" {
		key = cfg.APIKey
	}
	radius := int(math.Ceil(SearchRadius(cfg)/milesPerNM)) + 1
	path := fmt.Sprintf("%s/point/%.6f/%.6f/%d", base, cfg.Lat, cfg.Lon, radius)
	if cfg.Provider == "adsb.fi" {
		path = fmt.Sprintf("%s/lat/%.6f/lon/%.6f/dist/%d", base, cfg.Lat, cfg.Lon, radius)
	}
	e := c.get(ctx, path, &r, key)
	if e != nil {
		return Snapshot{}, e
	}
	if r.AC == nil && (r.Total == nil || *r.Total != 0) {
		return Snapshot{}, fmt.Errorf("Missing aircraft data")
	}
	if r.Msg != "" && !strings.EqualFold(r.Msg, "No error") {
		return Snapshot{}, fmt.Errorf("Provider: %s", r.Msg)
	}
	if r.Now > 1e12 {
		r.Now /= 1000
	}
	if r.Now > 0 && (float64(time.Now().Unix())-r.Now > 30 || r.Now-float64(time.Now().Unix()) > 30) {
		return Snapshot{}, fmt.Errorf("Provider snapshot is stale")
	}
	if r.Total != nil && *r.Total != len(r.AC) {
		return Snapshot{}, fmt.Errorf("Incomplete aircraft snapshot")
	}
	at := time.Now().UTC()
	if r.Now > 0 {
		at = time.Unix(0, int64(r.Now*1e9)).UTC()
	}
	lag := max(0, time.Since(at).Seconds())
	for i := range r.AC {
		if age := r.AC[i].SeenPos; age != nil && *age >= 0 && *age+lag > 30 {
			r.AC[i].SeenPos = nil
		}
	}
	return Snapshot{r.AC, at}, nil
}
func (c *Client) Lookup(ctx context.Context, a Aircraft) Detail {
	var result Detail
	var response struct {
		Response struct {
			Aircraft *Model `json:"aircraft"`
			Route    *Route `json:"flightroute"`
		} `json:"response"`
	}
	f := strings.TrimSpace(a.Flight)
	if f != "" {
		if c.get(ctx, c.DBBase+"/callsign/"+url.PathEscape(f), &response) == nil {
			result.Route = response.Response.Route
		}
	}
	if a.Desc == "" && a.Hex != "" && !strings.HasPrefix(a.Hex, "~") {
		response.Response.Aircraft = nil
		if c.get(ctx, c.DBBase+"/aircraft/"+url.PathEscape(a.Hex), &response) == nil {
			result.Model = response.Response.Aircraft
		}
	}
	return result
}
