package replay

import (
	"bytes"
	"encoding/csv"
	"testing"
	"time"

	"overhead/internal/core"
)

func TestFeedOnlyExposesAvailableObservations(t *testing.T) {
	lat, lon := 47.616, -122.035
	a := core.Aircraft{Hex: "abc123", Lat: &lat, Lon: &lon}
	data := []report{{a, 1000}, {a, 31000}}
	data[1].Flight = "future"
	f := feed{data: data, latest: map[string]report{}}
	c := core.Defaults()
	c.Lat = lat
	c.Lon = lon
	for _, tt := range []struct {
		ms     int64
		count  int
		flight string
	}{{999, 0, ""}, {1000, 1, ""}, {30000, 1, ""}, {31000, 1, "future"}, {62001, 0, ""}} {
		planes, _ := f.snapshot(c, time.UnixMilli(tt.ms))
		if len(planes) != tt.count || tt.count > 0 && planes[0].Flight != tt.flight {
			t.Fatal(tt, planes)
		}
	}
}

func TestOpeningSnapshotCanRecoverAnOriginalEncounter(t *testing.T) {
	c := core.Defaults()
	c.Lat, c.Lon = parkLat, parkLon
	start := time.Unix(180000, 0).UTC()
	age := 0.
	a := core.Aircraft{Hex: "abc123", Lat: &c.Lat, Lon: &c.Lon, SeenPos: &age, Baro: []byte("5000")}
	data := []report{{a, start.Add(10 * time.Second).UnixMilli()}}
	opening := []report{{a, start.Add(-time.Second).UnixMilli()}}
	var output bytes.Buffer
	w := csv.NewWriter(&output)
	if err := compareOpening(w, c, data, opening, start, "Klahanie Park"); err != nil {
		t.Fatal(err)
	}
	w.Flush()
	row, err := csv.NewReader(&output).Read()
	if err != nil {
		t.Fatal(err)
	}
	// One original reference, missed cold, matched with the opening fix;
	// one early gain and no separate opening-only encounter.
	want := []string{"1", "0", "1", "1", "0", "1", "0"}
	for i, n := range want {
		if row[i+2] != n {
			t.Fatalf("unexpected opening comparison %v", row)
		}
	}
}

func TestMissAuditDistinguishesAbsentReportsFromLongSegments(t *testing.T) {
	c := core.Defaults()
	c.Lat, c.Lon = parkLat, parkLon
	lat, lon := parkLat+.1, parkLon
	speed, course, age := 180., 90., 0.
	outside := core.Aircraft{Hex: "abc123", Lat: &lat, Lon: &lon, Speed: &speed, Track: &course, SeenPos: &age, Baro: []byte("5000")}
	one := time.Unix(1000, 0)
	two := one.Add(360 * time.Second)
	p := pass{points: []report{{MS: one.Add(time.Minute).UnixMilli()}}}
	frames := []poll{{at: one}, {at: two, selected: map[string]report{"abc123": {outside, two.UnixMilli()}}}}
	if _, n, why := auditPass(c, &p, "abc123", frames); n != 0 || why != "no consecutive aircraft fixes bracket a reference observation" {
		t.Fatal(n, why)
	}
	frames[0].selected = map[string]report{"abc123": {outside, one.UnixMilli()}}
	if _, n, why := auditPass(c, &p, "abc123", frames); n != 1 || why != "fix separation exceeds 180 s" {
		t.Fatal(n, why)
	}
}
