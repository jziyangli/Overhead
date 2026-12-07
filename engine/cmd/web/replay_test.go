package main

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestSeattleReplay(t *testing.T) {
	b, err := os.ReadFile("../../../web/sample.json")
	if err != nil {
		t.Fatal(err)
	}
	var r request
	if err = json.Unmarshal(b, &r.Snapshots); err != nil {
		t.Fatal(err)
	}
	result, err := replay(r)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, f := range result.Flights {
		if ids[f.AircraftId] || f.EncounterId == "" || f.Route != "Route unavailable" {
			t.Fatal(f)
		}
		ids[f.AircraftId] = true
	}
	if len(ids) != 7 || !strings.HasPrefix(result.Flights[5].Title, "Estimated") {
		t.Fatal(ids)
	}
	r.Filters = &result.Filters
	r.Filters.EstimatedCrossings = false
	direct, _ := replay(r)
	if len(direct.Flights) != 6 {
		t.Fatal(direct)
	}
	r.Filters.Radius = 0.5
	close, _ := replay(r)
	if len(close.Flights) != 2 {
		t.Fatal(close)
	}
	r.Filters.MinAlt = 5000
	high, _ := replay(r)
	if len(high.Flights) != 1 || high.Flights[0].Callsign != "ASA328" {
		t.Fatal(high)
	}
	r.Filters.MaxAlt = 100
	if _, err := replay(r); err == nil {
		t.Fatal("invalid settings accepted")
	}
	r.Filters = nil
	r.Snapshots[1].At = r.Snapshots[0].At
	if _, err := replay(r); err == nil {
		t.Fatal("out-of-order input accepted")
	}
}
