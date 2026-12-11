package replay

import (
	"testing"
	"time"

	"overhead/internal/core"
)

func TestHistoryBatchesUsePastPositionsAndDeliveryTime(t *testing.T) {
	c := core.Defaults()
	age := 0.0
	plane := core.Aircraft{Hex: "abc123", Lat: &c.Lat, Lon: &c.Lon, SeenPos: &age, Baro: []byte("5000")}
	now := time.Unix(180000, 0)
	rows := []report{
		{MS: now.Add(-181 * time.Second).UnixMilli(), Aircraft: plane},
		{MS: now.Add(-60 * time.Second).UnixMilli(), Aircraft: plane},
		{MS: now.Add(time.Second).UnixMilli(), Aircraft: plane},
	}
	refs := references(c, rows)
	var tracker batchDetector
	s := score{matched: make(map[*pass]bool)}
	tracker.consume(c, rows, now, 180*time.Second, refs, &s, time.Time{})
	if s.rowsReturned != 1 || s.hits != 1 || len(s.latency) != 1 || s.latency[0] != 181 || s.fp != 0 {
		t.Fatalf("unexpected first response %+v", s)
	}
	tracker.consume(c, rows[2:], now.Add(time.Second), 180*time.Second, refs, &s, time.Time{})
	if s.rowsReturned != 2 || s.hits != 1 || s.dups != 0 {
		t.Fatalf("second response duplicated the same encounter %+v", s)
	}
}
