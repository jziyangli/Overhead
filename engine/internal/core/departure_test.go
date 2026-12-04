package core

import (
	"testing"
	"time"
)

func TestObservedRunwayAndClimb(t *testing.T) {
	start := time.Unix(1700000000, 0)
	c := config()
	c.Lat = 47.48
	c.Lon = -122.308
	c.Radius = .4
	ground := plane()
	ground.Flight = "TEST123"
	ground.Lat = ptr(47.45)
	ground.Lon = ptr(-122.308)
	ground.Baro = []byte(`"ground"`)
	ground.SeenPos = ptr(0)
	air := ground
	air.Lat = ptr(47.471)
	air.Baro = []byte("850")
	air.Speed = ptr(150)
	climb := air
	climb.Lat = ptr(47.48)
	climb.Baro = []byte("1400")
	for _, tt := range []struct {
		name   string
		change func(*Aircraft, *Aircraft, *Aircraft)
		wait   time.Duration
		want   string
	}{
		{"continuous", func(*Aircraft, *Aircraft, *Aircraft) {}, 30 * time.Second, "KSEA"},
		{"nearby road", func(g, a, b *Aircraft) { g.Lon = ptr(-122.305) }, 30 * time.Second, ""},
		{"callsign change", func(g, a, b *Aircraft) { b.Flight = "OTHER" }, 30 * time.Second, ""},
		{"registration change", func(g, a, b *Aircraft) { b.Reg = "DIFFERENT" }, 30 * time.Second, ""},
		{"level flight", func(g, a, b *Aircraft) { b.Baro = a.Baro }, 30 * time.Second, ""},
		{"stale position", func(g, a, b *Aircraft) { a.SeenPos = ptr(29) }, 30 * time.Second, ""},
		{"tracking gap", func(*Aircraft, *Aircraft, *Aircraft) {}, 3 * time.Minute, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			g, a, b := ground, air, climb
			tt.change(&g, &a, &b)
			tr := Tracker{}
			tr.Detect(c, []Aircraft{g}, start)
			tr.Detect(c, []Aircraft{a}, start.Add(tt.wait))
			found := tr.Detect(c, []Aircraft{b}, start.Add(tt.wait+20*time.Second))
			if len(found) != 1 || found[0].InferredOrigin != tt.want {
				t.Fatalf("unexpected encounter %+v", found)
			}
		})
	}
}

func TestRunwayAlignedClimb(t *testing.T) {
	// Coordinates and initial track from the archived Auburn RV-12. Subsequent
	// observations exercise the same tracker entry point as the worker.
	start := time.Unix(1700000000, 0)
	first := plane()
	first.Lat, first.Lon = ptr(47.328077), ptr(-122.226703)
	first.Reg, first.Flight = "TESTREG", ""
	first.SeenPos, first.Speed, first.Track, first.Climb = ptr(0), ptr(75), ptr(0), ptr(576)
	first.Baro, first.Geom = []byte("50"), ptr(75)
	c := config()
	c.Lat, c.Lon, c.Radius = 47.34, -122.2267, .1
	for _, tt := range []struct {
		name  string
		edit  func(*Aircraft)
		prior bool
		want  string
	}{
		{"aligned climb with registration", func(*Aircraft) {}, false, "KS50"},
		{"already observed approach", func(*Aircraft) {}, true, ""},
		{"crosswise", func(a *Aircraft) { a.Track = ptr(90) }, false, ""},
		{"approach end", func(a *Aircraft) { a.Lat = ptr(47.322) }, false, ""},
		{"parallel road", func(a *Aircraft) { a.Lon = ptr(-122.224) }, false, ""},
		{"cruising over runway", func(a *Aircraft) { a.Geom = ptr(7100) }, false, ""},
		{"missing climb rate", func(a *Aircraft) { a.Climb = nil }, false, ""},
		{"descent", func(a *Aircraft) { a.Climb = ptr(-500) }, false, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var tracker Tracker
			a := first
			tt.edit(&a)
			if tt.prior {
				p := a
				p.Lat, p.Climb = ptr(47.31), ptr(-500)
				tracker.Detect(c, []Aircraft{p}, start.Add(-25*time.Second))
			}
			tracker.Detect(c, []Aircraft{a}, start)
			// Small changes from a high-resolution receiver accumulate.
			a.Lat, a.Baro = ptr(47.329), []byte("75")
			tracker.Detect(c, []Aircraft{a}, start.Add(4*time.Second))
			a.Lat, a.Lon, a.Baro, a.Geom = ptr(c.Lat), ptr(c.Lon), []byte("550"), ptr(575)
			got := tracker.Detect(c, []Aircraft{a}, start.Add(35*time.Second))
			if len(got) != 1 || got[0].InferredOrigin != tt.want {
				t.Fatalf("got %+v, want %q", got, tt.want)
			}
		})
	}
}
