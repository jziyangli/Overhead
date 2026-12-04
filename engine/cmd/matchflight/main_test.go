package main

import (
	"testing"
	"time"
)

func TestFlightInstanceEvidence(t *testing.T) {
	now := time.Date(2025, 4, 1, 18, 0, 0, 0, time.UTC)
	lat, lon := 47.6, -122.1
	obs := observation{"abc123", "N123XX", "EXM100", now, &lat, &lon, ""}
	base := candidate{Provider: "fixture", InstanceID: "leg-1", Hex: "abc123", Registration: "N123XX", OperatingCallsign: "EXM100", OperatingIATA: "E1100", MarketingNumber: "ZZ200", Origin: "AAA", FiledDestination: "BBB", Status: "airborne", ActualTakeoff: now.Add(-time.Hour), PositionTime: now, Lat: &lat, Lon: &lon}
	if got := match(obs, []candidate{base, base}); got.InstanceID != "leg-1" {
		t.Fatal(got)
	}
	for _, change := range []func(*candidate){
		func(c *candidate) { c.Status = "diverted" }, func(c *candidate) { c.Status = "cancelled" },
		func(c *candidate) { c.Status = "landed" }, func(c *candidate) { c.ActualTakeoff = time.Time{} },
		func(c *candidate) { c.PositionTime = now.Add(-3 * time.Minute) }, func(c *candidate) { c.PositionTime = now.Add(time.Second) },
		func(c *candidate) { c.Hex = "def456" }, func(c *candidate) { c.Registration = "N000XX" }, func(c *candidate) { c.Lat = &lon },
		func(c *candidate) { c.OperatingCallsign = "DIFFERENT"; c.MarketingNumber = obs.Callsign },
		func(c *candidate) { c.InstanceID = "" }, func(c *candidate) { c.ActualTakeoff = now.Add(time.Hour) },
	} {
		r := base
		change(&r)
		if got := match(obs, []candidate{r}); got.InstanceID != "" {
			t.Fatal(got, r)
		}
	}
	second := base
	second.InstanceID = "leg-2"
	if got := match(obs, []candidate{base, second}); got.Status != "ambiguous" {
		t.Fatal(got)
	}
	second.PositionTime = now.Add(-24 * time.Hour)
	if got := match(obs, []candidate{second, base}); got.InstanceID != "leg-1" {
		t.Fatal(got)
	}
	second = base
	second.Status = "diverted"
	if got := match(obs, []candidate{base, second}); got.InstanceID != "" {
		t.Fatal(got)
	}
	obs.ObservedOrigin = "CCC"
	if got := match(obs, []candidate{base}); got.InstanceID != "" {
		t.Fatal(got)
	}
}
