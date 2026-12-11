package replay

import (
	"testing"
	"time"

	"overhead/internal/core"
)

func TestTrafficBudgetedCadenceReservesCapacityForActiveRegions(t *testing.T) {
	regions := []trafficRegion{{due: 95, demandAt: 95}, {due: 96, demandAt: 96}, {due: 90, demandAt: 98}, {due: 97, demandAt: 99}}
	if fairCadence(regions, 100) != 30 || !earlierRegion(regions, 0, 100) || earlierRegion(regions, 2, 100) {
		t.Fatal("four competing regions did not share the common budget in due order")
	}
	regions[2].demandAt = 1
	regions[3].demandAt = 1
	if fairCadence(regions, 100) != 15 || earlierRegion(regions, 0, 100) {
		t.Fatal("idle regions reserved a live refresh")
	}
}

func TestTrafficOriginDoesNotUseFutureFixesOrHideSpentFailures(t *testing.T) {
	start := time.Unix(100000, 0).UTC()
	lat, lon := 47.616, -122.035
	a := core.Aircraft{Hex: "abc123", Lat: &lat, Lon: &lon, Baro: []byte("8100")}
	rows := []report{{Aircraft: a, MS: start.UnixMilli() + 1000}, {Aircraft: a, MS: start.UnixMilli() + 92000}}
	var counts trafficCounts
	origin := trafficOrigin{data: rows, latest: map[string]report{}, outage: 2, counts: &counts}
	frame, ok := origin.sample(start, 0, 1, lat, lon, 20)
	if !ok || len(frame.rows) != 0 {
		t.Fatal("future observation appeared in opening response")
	}
	frame, ok = origin.sample(start.Add(time.Second), 1, 2, lat, lon, 20)
	if !ok || frame.rows[a.Hex].MS != rows[0].MS {
		t.Fatal("observation missing at its original time")
	}
	for sec := 2; sec < sourceBudget; sec++ {
		if _, ok := origin.sample(start.Add(time.Duration(sec)*time.Second), sec, 3, lat, lon, 20); ok {
			t.Fatal("failed origin fabricated a response")
		}
	}
	if _, ok := origin.sample(start.Add(8*time.Second), 8, 3, lat, lon, 20); ok ||
		counts.calls != sourceBudget || counts.failed != sourceBudget-2 || origin.epoch != 1 {
		t.Fatal("outage attempts were not charged exactly once", counts)
	}
	frame, ok = origin.sample(start.Add(92*time.Second), 92, 3, lat, lon, 20)
	if !ok || frame.epoch != 1 || frame.rows[a.Hex].MS != rows[1].MS {
		t.Fatal("recovery lost the discontinuity or returned a stale fix", frame)
	}
}

func TestTrafficCatchUpPreservesHistoryWithoutStaleOrDuplicateBanner(t *testing.T) {
	start := time.Unix(100000, 0).UTC()
	cfg := core.Defaults()
	cfg.Lat, cfg.Lon = 47.616, -122.035
	age := 0.
	a := core.Aircraft{Hex: "abc123", Lat: &cfg.Lat, Lon: &cfg.Lon, Baro: []byte("8100"), SeenPos: &age}
	r := report{a, start.Add(time.Second).UnixMilli()}
	run := trafficRun{users: []trafficUser{{config: cfg, join: 0, leave: 100}}}
	c := trafficClients(run, []report{r}, start)[0]
	f := trafficFrame{at: 1, sequence: 1, rows: map[string]report{a.Hex: r}}
	var counts trafficCounts
	c.consume(f, start.Add(time.Second), start.Add(40*time.Second), 40, false, true, &counts)
	c.consume(f, start.Add(time.Second), start.Add(41*time.Second), 41, false, true, &counts)
	if c.scored.hits != 1 || c.scored.dups != 0 || counts.historyOnly != 1 || counts.banners != 0 {
		t.Fatal("catch-up did not preserve exactly one history entry without a banner", c.scored, counts)
	}
}
