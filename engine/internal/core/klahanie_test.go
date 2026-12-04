package core

import (
	"encoding/json"
	"math"
	"testing"
	"time"
)

func FuzzKlahanieEncounters(f *testing.F) {
	fuzzEncountersAt(f, 47.576470, -122.006670)
}

func FuzzCerritosParkEastEncounters(f *testing.F) {
	// Lower San Gabriel River Watershed Management Program, table 3-6.
	fuzzEncountersAt(f, 33.8787, -118.0498)
}

// Each frame describes elapsed seconds, east/north quarter-miles, track,
// speed, position age, altitude and a data fault.
func fuzzEncountersAt(f *testing.F, lat, lon float64) {
	f.Helper()
	f.Add(uint8(2), []byte{1, 244, 0, 64, 100, 0, 75, 0, 63, 12, 0, 64, 100, 0, 75, 0}) // supported eastbound crossing
	f.Add(uint8(2), []byte{1, 244, 0, 64, 100, 0, 75, 0, 63, 0, 0, 64, 100, 0, 75, 1, 20, 12, 0, 64, 100, 0, 75, 0})
	f.Add(uint8(0), []byte{1, 0, 0, 0, 10, 0, 15, 0, 100, 0, 0, 0, 10, 0, 15, 0})
	f.Fuzz(func(t *testing.T, radiusIndex uint8, data []byte) {
		c := Defaults()
		c.Lat, c.Lon = lat, lon
		c.Radius = []float64{.5, 1, 2, 5}[radiusIndex%4]
		c.MinAlt, c.MaxAlt = 1000, 20000
		var tr Tracker
		now := time.Unix(1700000000, 0)
		var previous *Aircraft
		var priorTime time.Time
		continuous := false
		for i := 0; i+8 <= len(data) && i < 256; i += 8 {
			b := data[i : i+8]
			now = now.Add(time.Duration(1+int(b[0])) * time.Second)
			a := atMiles(c, float64(int8(b[1]))/4, float64(int8(b[2]))/4, float64(b[4])*3, float64(b[3])*360/256)
			age := float64(b[5] % 41)
			a.SeenPos = &age
			alt := int(b[6]) * 100
			a.Baro, _ = json.Marshal(alt)
			switch b[7] % 8 {
			case 1:
				tr.ClearObservations()
				previous = nil
				continuous = false
				continue // failed poll
			case 2:
				tr.Detect(c, nil, now)
				previous = nil
				continuous = false
				continue // missing aircraft
			case 3:
				a.Baro = json.RawMessage(`"ground"`)
			case 4:
				a.Track = nil
			case 5:
				a.Baro = nil
			case 6:
				a.SeenPos = nil
			case 7:
				a.Speed = nil
			}
			events := tr.Detect(c, []Aircraft{a}, now)
			inside := a.SeenPos != nil && age <= 30 && len(a.Baro) > 0 && string(a.Baro) != `"ground"` && float64(alt) >= c.MinAlt && float64(alt) <= c.MaxAlt && Distance(c.Lat, c.Lon, *a.Lat, *a.Lon) <= c.Radius
			if len(events) > 1 || (continuous && inside && len(events) > 0) {
				t.Fatal("duplicate during continuous presence")
			}
			for _, e := range events {
				if math.IsNaN(e.Distance) || e.Distance < 0 || e.Distance > c.Radius || e.Alt == nil || *e.Alt < c.MinAlt || *e.Alt > c.MaxAlt {
					t.Fatal("event outside configured filters")
				}
				if !e.Estimated {
					if !inside {
						t.Fatal("observed alert without qualifying fix")
					}
					continue
				}
				if previous == nil || previous.SeenPos == nil || *previous.SeenPos > 15 || a.SeenPos == nil || age > 15 || a.Track == nil || previous.Track == nil || a.Speed == nil || previous.Speed == nil || inside {
					t.Fatal("estimate lacks two fresh motion reports")
				}
				gap := now.Sub(priorTime).Seconds() + *previous.SeenPos - age
				if gap < 5 || gap > 180 {
					t.Fatal("estimate spans invalid observation interval")
				}
			}
			if repeated := tr.Detect(c, []Aircraft{a}, now); len(repeated) > 0 {
				t.Fatal("duplicate snapshot emitted another event")
			}
			continuous = inside
			previous = &a
			priorTime = now
		}
	})
}
