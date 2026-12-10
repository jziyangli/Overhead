package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/golang/geo/s2"
	"overhead/internal/core"
)

func TestLegacyMigrationPreservesCacheTicketAndBudget(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "legacy.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	q := query(47.61, -122.33)
	parent := s2.CellIDFromToken(q.Cell).Parent(8).ToToken()
	at := c.now().Add(-345 * time.Microsecond)
	s := core.Snapshot{At: at, Aircraft: []core.Aircraft{}}
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	n := c.now().UnixMilli()
	exec(schema)
	exec(`INSERT INTO policy(id,settings,clock) VALUES(1,'100:10:5:50:5',?)`, n)
	exec(`INSERT INTO monthly VALUES(?,50)`, c.now().Format("2006-01"))
	exec(`INSERT INTO heads(parent,band,generation,lease,at,published,payload) VALUES(?,16,7,0,?,7,?)`, parent, at.UnixMilli(), raw)
	exec(`INSERT INTO waiting(seq,client,query,expires) VALUES(11,'reader',?,?)`, q.Cell+":16:monitor", n+queueTTL)
	if other, err := openBroker(path, limits{99, 10, 5, 50, 5}, c.now, nil); err == nil {
		other.db.Close()
		t.Fatal("migrated with an incompatible policy")
	}
	var version int
	if err := db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 0 {
		t.Fatal("partial migration", version, err)
	}
	b := lab(t, path, limits{100, 10, 5, 50, 5}, c, func(context.Context, circle) (core.Snapshot, error) {
		t.Fatal("migration lost cache or quota")
		return core.Snapshot{}, nil
	})
	q.Last = fmt.Sprintf("%s:16:monitor:%s:16:%d", q.Cell, parent, at.UnixNano())
	q.Ticket = 11
	r := observe(t, b, "reader", q)
	expect(t, r, 200, "unchanged")
	if r.Sequence != 7 || r.Version != q.Last {
		t.Fatal("legacy version lost", r)
	}
	q.Last = ""
	q.Ticket = 0
	r = observe(t, b, "reader", q)
	expect(t, r, 200, "live")
	if !r.Snapshot.At.Equal(at) {
		t.Fatal("source time lost on migration", r)
	}
	expect(t, observe(t, b, "reader", query(-50, 90)), 429, "provider_limited")
	var integrity string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatal(integrity, err)
	}
}

func TestFutureDatabaseNotReinitialized(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.db")
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE future(data TEXT); INSERT INTO future VALUES('preserve'); PRAGMA user_version=9`); err != nil {
		t.Fatal(err)
	}
	b, err := openBroker(path, limits{10, 10, 10, 10, 10}, time.Now, nil)
	if err == nil {
		b.db.Close()
		t.Fatal("future database opened")
	}
	var version, count int
	var value string
	if err = db.QueryRow(`SELECT (SELECT user_version FROM pragma_user_version), (SELECT count(*) FROM sqlite_schema WHERE type='table'), data FROM future`).Scan(&version, &count, &value); err != nil || version != 9 || count != 1 || value != "preserve" {
		t.Fatal(version, count, value, err)
	}
}

func TestV1UpgradePreservesUpstreamQuotaAndWaitingTicket(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "v1.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if _, err := old.Exec(schema + `
		ALTER TABLE heads ADD COLUMN source_ns INTEGER;
		CREATE INDEX heads_lookup ON heads(parent,band,at,published,source_ns) WHERE payload IS NOT NULL;
		CREATE INDEX waiting_expiry ON waiting(expires);
		INSERT INTO policy(id,settings) VALUES(1,'100:10:5:50:5');
		INSERT INTO monthly VALUES('2026-01',50);
		PRAGMA user_version=1;`); err != nil {
		t.Fatal(err)
	}
	q := query(47.61, -122.33)
	q.Ticket = 99
	expires := c.ms.Load() + 40000
	if _, err := old.Exec(`INSERT INTO waiting(seq,client,query,expires) VALUES(99,'old',?,?)`,
		q.Cell+":16:monitor", expires); err != nil {
		t.Fatal(err)
	}
	b := lab(t, path, limits{100, 10, 5, 50, 5}, c, func(context.Context, circle) (core.Snapshot, error) {
		t.Fatal("upgrade lost the monthly cap")
		return core.Snapshot{}, nil
	})
	r := observe(t, b, "old", q)
	expect(t, r, 202, "queued")
	var lane, version int
	if err := b.db.QueryRow(`SELECT upstream,(SELECT user_version FROM pragma_user_version) FROM waiting WHERE seq=99`).Scan(&lane, &version); err != nil {
		t.Fatal(err)
	}
	if lane != 1 || version != 3 || r.Ticket != q.Ticket || r.Expires != expires {
		t.Fatal("upgrade or lane transition changed the ticket", lane, version, r)
	}
}

func TestV2UpgradePreservesRegionDueTime(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "v2.db")
	l := limits{100, 10, 5, 50, 5}
	old := lab(t, path, l, c, nil)
	q := query(47.61, -122.33)
	q.Band = 32
	expect(t, observe(t, old, "first", q), 200, "live")
	// Recreate the preceding layout without changing the existing due time.
	if _, err := old.db.Exec(`ALTER TABLE poll_demand DROP COLUMN turn_since;
		ALTER TABLE poll_demand DROP COLUMN turn_until; PRAGMA user_version=2`); err != nil {
		t.Fatal(err)
	}
	if err := old.db.Close(); err != nil {
		t.Fatal(err)
	}
	c.add(11 * time.Second)
	upgraded := lab(t, path, l, c, nil)
	r := observe(t, upgraded, "first", q)
	expect(t, r, 202, "poll_scheduled")
	var version int
	if err := upgraded.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil || version != 3 || r.Retry != 4000 {
		t.Fatal("upgrade discarded the prior due time or did not migrate", version, r, err)
	}
	c.add(4 * time.Second)
	expect(t, observe(t, upgraded, "first", q), 200, "live")
}

func TestCacheDeliveryAfterAdmission(t *testing.T) {
	c := foreverish()
	path := filepath.Join(t.TempDir(), "delivery.db")
	l := limits{100, 10, 5, 50, 5}
	a, b := lab(t, path, l, c, nil), lab(t, path, l, c, nil)
	q := query(47.6062, -122.3321)
	warm := observe(t, a, "a", q)
	expect(t, warm, 200, "live")
	var h *cacheHead
	_, err := a.transaction(context.Background(), func(tx *sql.Tx, n int64) (reply, error) {
		var err error
		h, err = cached(tx, q, s2.CellIDFromToken(q.Cell), n)
		return reply{}, err
	})
	if err != nil || h == nil {
		t.Fatal("could not select source generation", err)
	}
	c.add(11 * time.Second)
	q.Last = warm.Version
	r, err := a.deliver(context.Background(), q, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, r, 503, "snapshot_expired")
	c.add(19 * time.Second)
	q.Last = ""
	newer := observe(t, b, "b", q)
	expect(t, newer, 200, "live")
	if newer.Sequence <= warm.Sequence {
		t.Fatal("fixture did not replace the head")
	}
	r, err = a.deliver(context.Background(), q, h, nil)
	if err != nil {
		t.Fatal(err)
	}
	expect(t, r, 202, "refreshing") // never return the replacement's bytes under the earlier version
	if _, err = b.db.Exec(`UPDATE heads SET payload=x'00' WHERE published=?`, newer.Sequence); err != nil {
		t.Fatal(err)
	}
	if _, err = b.observe(context.Background(), "b", q); err == nil {
		t.Fatal("malformed cached payload treated as a successful response")
	}
}

func TestCacheLookupSeeksByRegion(t *testing.T) {
	c := foreverish()
	b := lab(t, filepath.Join(t.TempDir(), "plan.db"), limits{120, 8, 24, 100, 10}, c, nil)
	if _, err := b.db.Exec(`WITH RECURSIVE keys(i) AS (VALUES(1) UNION ALL SELECT i+1 FROM keys WHERE i<4096)
		INSERT INTO heads(parent,band,generation,lease,at,published,payload,source_ns)
		SELECT printf('%08x',i),16,1,0,?,1,x'7b7d',? FROM keys`, c.now().UnixMilli(), c.now().UnixNano()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.db.Exec(`ANALYZE`); err != nil {
		t.Fatal(err)
	}
	args := []any{"00000001", "00000002", "00000003", "00000004", "00000005", "00000006", "00000007", "00000008", "00000009", 16, c.ms.Load() - liveMS, c.ms.Load()}
	rows, err := b.db.Query("EXPLAIN QUERY PLAN "+headQuery(9), args...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan []string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan = append(plan, detail)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	// A time-only index can still walk every fresh region. Require a parent-key seek,
	// but do not pin a particular index name or require a particular sort strategy.
	for _, step := range plan {
		if strings.Contains(step, "SEARCH heads") && strings.Contains(step, "parent=?") {
			return
		}
	}
	t.Fatalf("cache lookup no longer seeks by region: %v", plan)
}
