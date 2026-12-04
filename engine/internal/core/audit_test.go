package core

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestQualificationEdges(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Config, *Aircraft)
		want bool
	}{
		{"exact radius and altitude", func(c *Config, a *Aircraft) {
			c.Radius = Distance(47, -122, 47, -121.99)
			a.Lon = ptr(-121.99)
			c.MinAlt = 7500
			c.MaxAlt = 7500
		}, true},
		{"invalid latitude", func(c *Config, a *Aircraft) { a.Lat = ptr(91) }, false},
		{"NaN position", func(c *Config, a *Aircraft) { a.Lat = ptr(math.NaN()) }, false},
		{"infinite position", func(c *Config, a *Aircraft) { a.Lon = ptr(math.Inf(1)) }, false},
		{"missing longitude", func(c *Config, a *Aircraft) { a.Lon = nil }, false},
		{"invalid ID", func(c *Config, a *Aircraft) { a.Hex = "plane" }, false},
		{"non ICAO ID", func(c *Config, a *Aircraft) { a.Hex = "~abc123" }, true},
		{"negative age", func(c *Config, a *Aircraft) { a.SeenPos = ptr(-1) }, false},
		{"NaN age", func(c *Config, a *Aircraft) { a.SeenPos = ptr(math.NaN()) }, false},
		{"maximum age", func(c *Config, a *Aircraft) { a.SeenPos = ptr(30) }, true},
		{"null altitude falls back", func(c *Config, a *Aircraft) { a.Baro = json.RawMessage("null"); a.Geom = ptr(4000) }, true},
		{"unknown altitude rejected", func(c *Config, a *Aircraft) { a.Baro = json.RawMessage(`"unknown"`); a.Geom = ptr(math.NaN()) }, false},
		{"ground excluded despite GNSS", func(c *Config, a *Aircraft) {
			a.Baro = json.RawMessage(`"ground"`)
			a.Geom = ptr(7500)
			c.IncludeUnknown = true
		}, false},
		{"zero altitude not missing", func(c *Config, a *Aircraft) { a.Baro = json.RawMessage("0") }, true},
		{"below site altitude", func(c *Config, a *Aircraft) { c.AGL = true; c.Elevation = 8000 }, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, a := config(), plane()
			tt.edit(&c, &a)
			if _, ok := Qualify(c, a); ok != tt.want {
				t.Fatalf("got %v want %v", ok, tt.want)
			}
		})
	}
}
func TestSnapshotEdges(t *testing.T) {
	now := time.Now().UnixMilli()
	tests := []struct {
		name, body string
		ok         bool
	}{
		{"empty list", `{"ac":[],"total":0}`, true}, {"explicit empty", `{"ac":null,"total":0}`, true},
		{"empty object", `{}`, false}, {"null", `null`, false}, {"error", `{"ac":[],"total":0,"msg":"rate limit"}`, false},
		{"partial", `{"ac":[],"total":4}`, false}, {"trailing garbage", `{"ac":[]}x`, false}, {"two documents", `{"ac":[]} {}`, false},
		{"stale", `{"ac":[],"now":` + jsonNum(now-100000) + `}`, false}, {"future", `{"ac":[],"now":` + jsonNum(now+60000) + `}`, false},
		{"milliseconds", `{"ac":[],"now":` + jsonNum(now) + `}`, true}, {"seconds", `{"ac":[],"now":` + jsonNum(now/1000) + `}`, true},
		{"oversize", `{"ac":[],"padding":"` + strings.Repeat("x", 8<<20) + `"}`, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(tt.body)) }))
			defer srv.Close()
			cl := NewClient()
			cl.LiveBase = srv.URL
			s, e := cl.Snapshot(context.Background(), config())
			if (e == nil) != tt.ok {
				t.Fatalf("snapshot %v err %v", s, e)
			}
		})
	}
}
func jsonNum(n int64) string { b, _ := json.Marshal(n); return string(b) }
func TestDuplicateAndReorderedSnapshots(t *testing.T) {
	c := config()
	tr := Tracker{}
	now := time.Now()
	a, b := plane(), plane()
	a.SeenPos = ptr(20)
	b.SeenPos = ptr(1)
	b.Hex = " ABC123 "
	p := tr.Detect(c, []Aircraft{a, b}, now)
	if len(p) != 1 || *p[0].SeenPos != 1 {
		t.Fatal(p)
	}
	tr.Detect(c, nil, now.Add(time.Minute))
	tr.Detect(c, nil, now.Add(time.Minute))
	tr.Detect(c, nil, now)
	if tr.Aircraft["abc123"].Outside {
		t.Fatal("duplicate snapshot confirmed exit")
	}
	tr.Detect(c, nil, now.Add(2*time.Minute))
	if len(tr.Detect(c, []Aircraft{a}, now.Add(5*time.Minute))) != 0 {
		t.Fatal("cooldown counted before first absence")
	}
}
func TestClockRollback(t *testing.T) {
	c := config()
	tr := Tracker{}
	n := time.Now()
	tr.Detect(c, []Aircraft{plane()}, n)
	tr.Detect(c, nil, n.Add(-time.Hour))
	if tr.Aircraft["abc123"].Misses != 0 {
		t.Fatal("old snapshot advanced absence")
	}
}
func TestTrackerLongGapFirstMiss(t *testing.T) {
	c := config()
	tr := Tracker{}
	n := time.Now()
	tr.Detect(c, []Aircraft{plane()}, n)
	tr.Detect(c, nil, n.Add(time.Hour))
	tr.Detect(c, nil, n.Add(time.Hour+time.Second))
	if len(tr.Detect(c, []Aircraft{plane()}, n.Add(time.Hour+2*time.Second))) != 0 {
		t.Fatal("blind time counted as confirmed absence")
	}
}
func TestProviderRedirectDoesNotLeakKey(t *testing.T) {
	var called bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "secret" {
			t.Error("missing header")
		}
		http.Redirect(w, r, target.URL, 302)
	}))
	defer srv.Close()
	c := config()
	c.APIKey = "secret"
	cl := NewClient()
	cl.LiveBase = srv.URL
	if _, e := cl.Nearby(context.Background(), c); e == nil {
		t.Fatal("redirect accepted")
	}
	if called {
		t.Fatal("redirect followed")
	}
}
func TestStorageOverwriteAndMalformed(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	t.Setenv("APPDATA", d)
	if e := Save("test.json", map[string]int{"a": 1}); e != nil {
		t.Fatal(e)
	}
	if e := Save("test.json", map[string]int{"a": 2}); e != nil {
		t.Fatal(e)
	}
	var v map[string]int
	if e := Load("test.json", &v); e != nil || v["a"] != 2 {
		t.Fatal(v, e)
	}
	dir, err := Dir()
	if err != nil {
		t.Fatal(err)
	}
	for _, invalid := range []string{"{", " null\n"} {
		if e := os.WriteFile(filepath.Join(dir, "test.json"), []byte(invalid), 0600); e != nil {
			t.Fatal(e)
		}
		if Load("test.json", &v) == nil {
			t.Fatal("invalid file accepted")
		}
	}
}
func TestFormattingUntrustedNewlines(t *testing.T) {
	a := plane()
	a.Desc = "Boeing\n737\r-900"
	a.Reg = "N123\nXX"
	a.Speed = ptr(-2)
	s, _ := Qualify(config(), a)
	e := Event{Sample: s, Detail: Detail{Route: &Route{Origin: Airport{IATA: "SEA\n"}, Destination: Airport{IATA: "LAX\r\n"}}}}
	lines := strings.Split(e.Lines(), "\n")
	if len(lines) != 3 || strings.Contains(e.Lines(), "-2 kt") {
		t.Fatal(e.Lines())
	}
}
func FuzzIdentity(f *testing.F) {
	for _, s := range []string{"abc123", " ABC123 ", "~abc123", "", "abc/12", "ééé"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		id := Identity(s)
		if id != "" && Identity(id) != id {
			t.Fatal("not idempotent")
		}
	})
}
func FuzzDistance(f *testing.F) {
	f.Add(47., -122., 48., -123.)
	f.Add(0., 179.9, 0., -179.9)
	f.Fuzz(func(t *testing.T, a, b, c, d float64) {
		if !finite(a) || !finite(b) || !finite(c) || !finite(d) || math.Abs(a) > 90 || math.Abs(c) > 90 || math.Abs(b) > 180 || math.Abs(d) > 180 {
			return
		}
		x, y := Distance(a, b, c, d), Distance(c, d, a, b)
		if !finite(x) || x < 0 || x > math.Pi*3958.7613+1e-8 || math.Abs(x-y) > 1e-6 {
			t.Fatalf("%v %v", x, y)
		}
	})
}
