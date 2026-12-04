package core

import (
	"encoding/json"
	"math"
	"strings"
	"time"
)

// Regional catalogue: open runway endpoints, field elevations and widths from
// OurAirports runways.csv, retrieved 2026-11-30. Coordinates use WGS84.
type runway struct {
	airport                                      string
	lat1, lon1, lat2, lon2, elevationFt, widthFt float64
}

var runways = []runway{
	{"KBFI", 47.538025, -122.307480, 47.529200, -122.300020, 21, 100},
	{"KBFI", 47.540549, -122.311372, 47.516745, -122.291252, 17, 200},
	{"KPAE", 47.906429, -122.271708, 47.898197, -122.271619, 597, 75},
	{"KPAE", 47.921343, -122.285874, 47.896643, -122.285324, 558, 150},
	{"KRNT", 47.500482, -122.216878, 47.485796, -122.214651, 24, 200},
	{"KSEA", 47.463799, -122.310997, 47.438000, -122.310997, 430, 150},
	{"KSEA", 47.463799, -122.307999, 47.431198, -122.307999, 432, 150},
	{"KSEA", 47.463799, -122.318001, 47.440498, -122.318001, 430, 150},
	{"KS50", 47.332298, -122.226997, 47.323002, -122.226997, 63, 75},
	{"KBVS", 48.463031, -122.426559, 48.467575, -122.416255, 97, 60},
	{"KBVS", 48.477798, -122.431000, 48.468899, -122.413002, 144, 100},
	{"KIAH", 30.007200, -95.358803, 30.007200, -95.330399, 95, 150},
	{"KIAH", 29.993401, -95.355003, 29.993401, -95.325302, 95, 150},
	{"KIAH", 29.977600, -95.334099, 29.977600, -95.302498, 91, 150},
	{"KIAH", 29.987900, -95.357903, 29.958799, -95.339996, 97, 150},
	{"KIAH", 29.987801, -95.361397, 29.963499, -95.346497, 95, 150},
	{"KHHR", 33.922501, -118.343002, 33.923199, -118.327004, 66, 100},
}

func (r runway) aligned(lat, lon float64, track *float64) bool {
	const meters = 111195.0
	x := meters * math.Cos(r.lat1*math.Pi/180)
	dx, dy := (r.lon2-r.lon1)*x, (r.lat2-r.lat1)*meters
	px, py := (lon-r.lon1)*x, (lat-r.lat1)*meters
	length := math.Hypot(dx, dy)
	along := (px*dx + py*dy) / length
	cross := math.Abs(px*dy-py*dx) / length
	if track == nil {
		return along >= 0 && along <= length && cross <= r.widthFt*.3048/2
	}
	bearing := math.Atan2(dx, dy) * 180 / math.Pi
	diff := math.Abs(math.Remainder(*track-bearing, 360))
	if diff > 90 {
		along = length - along
		diff = 180 - diff
	}
	// Allow a small distance beyond the departure end, never the approach end.
	return diff <= 7 && along >= 0 && along <= length+150 && cross <= r.widthFt*.3048/2+15
}

type departureEvidence struct {
	runway           runway
	callsign, reg    string
	last, lift       time.Time
	lat, lon, alt    float64
	confirmedClimb   bool
	liftAlt          float64
	liftLat, liftLon float64
}

func initialClimb(a Aircraft, altitude float64, at time.Time, call, reg string) (departureEvidence, bool) {
	height := altitude
	if a.Geom != nil {
		height = *a.Geom
		if math.Abs(altitude-height) > 1200 {
			return departureEvidence{}, false
		}
	}
	var candidate runway
	for _, r := range runways {
		if !finite(height) || height < r.elevationFt-100 || height > r.elevationFt+350 || !r.aligned(*a.Lat, *a.Lon, a.Track) {
			continue
		}
		if candidate.airport != "" && candidate.airport != r.airport {
			return departureEvidence{}, false
		}
		candidate = r
	}
	if candidate.airport == "" {
		return departureEvidence{}, false
	}
	return departureEvidence{
		runway: candidate, callsign: call, reg: reg, last: at, lat: *a.Lat, lon: *a.Lon, alt: altitude,
		lift: at, liftAlt: altitude, liftLat: *a.Lat, liftLon: *a.Lon,
	}, true
}

// Follow a ground observation or an initial runway-aligned climb. Subsequent
// positions must corroborate the departure before a direct encounter can use it.
func updateDeparture(old departureEvidence, a Aircraft, at time.Time, firstFix bool) (departureEvidence, bool) {
	call := strings.ToUpper(strings.TrimSpace(a.Flight))
	reg := strings.ToUpper(strings.TrimSpace(a.Reg))
	if strings.HasPrefix(Identity(a.Hex), "~") || (call == "" && reg == "") || *a.SeenPos > 15 {
		return departureEvidence{}, false
	}
	at = at.Add(-time.Duration(*a.SeenPos * float64(time.Second)))
	if string(a.Baro) == `"ground"` {
		for _, r := range runways {
			if r.aligned(*a.Lat, *a.Lon, nil) {
				return departureEvidence{runway: r, callsign: call, reg: reg, last: at, lat: *a.Lat, lon: *a.Lon, alt: r.elevationFt}, true
			}
		}
		return departureEvidence{}, false
	}
	if firstFix && at.Sub(old.last) > 90*time.Second {
		old = departureEvidence{}
	}
	if old.runway.airport == "" && (!firstFix || !motion(a) || a.Climb == nil || !finite(*a.Climb) || *a.Climb < 300) {
		return departureEvidence{}, false
	}
	var altitude *float64
	if json.Unmarshal(a.Baro, &altitude) != nil || altitude == nil || a.Speed == nil || *a.Speed < 45 || *a.Speed > 750 {
		return departureEvidence{}, false
	}
	if old.runway.airport == "" {
		return initialClimb(a, *altitude, at, call, reg)
	}
	gap := at.Sub(old.last)
	callConflict := old.callsign != "" && call != "" && old.callsign != call
	sameIdentity := (call != "" && call == old.callsign) || (reg != "" && reg == old.reg)
	if !sameIdentity || callConflict || old.reg != reg || gap < 0 || gap > 90*time.Second {
		return departureEvidence{}, false
	}
	if call != "" {
		old.callsign = call
	}
	// High-rate receivers can report adjacent positions at nearly the same
	// time. Allow two seconds of jitter only after the climb is established.
	travel := 750 * milesPerNM * gap.Hours()
	if old.confirmedClimb && gap < 2*time.Second && motion(a) {
		travel += *a.Speed * milesPerNM * 2 / 3600
	}
	if Distance(old.lat, old.lon, *a.Lat, *a.Lon) > .1+travel {
		return departureEvidence{}, false
	}
	if gap == 0 {
		// A repeated timestamp can never confirm a climb.
		if math.Abs(old.alt-*altitude) > 200 {
			return departureEvidence{}, false
		}
		return old, true
	}
	if old.lift.IsZero() {
		if *altitude < old.alt+50 || *altitude > old.alt+1800 || Distance(old.lat, old.lon, *a.Lat, *a.Lon) > 5 {
			return departureEvidence{}, false
		}
		old.lift = at
		old.liftAlt = *altitude
		old.liftLat, old.liftLon = *a.Lat, *a.Lon
	} else if !old.confirmedClimb {
		if at.Sub(old.lift) > 90*time.Second || *altitude < old.alt-50 {
			return departureEvidence{}, false
		}
		old.confirmedClimb = *altitude > old.liftAlt+100 && Distance(old.liftLat, old.liftLon, *a.Lat, *a.Lon) >= .1
	} else if at.Sub(old.lift) > 6*time.Hour || (*altitude < old.runway.elevationFt+50 && (a.Geom == nil || *a.Geom < old.runway.elevationFt+50)) {
		return departureEvidence{}, false
	}
	old.lat, old.lon, old.alt, old.last = *a.Lat, *a.Lon, *altitude, at
	return old, true
}
