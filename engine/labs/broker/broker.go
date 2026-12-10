// Standalone offline lab. Neither the native worker nor the web app imports this module.
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/golang/geo/s2"
	_ "github.com/mattn/go-sqlite3"
	"overhead/internal/core"
)

const (
	minute      = int64(60_000)
	queueTTL    = 2 * minute
	sessionTTL  = 2 * minute
	leaseMS     = int64(8_000)
	liveMS      = int64(10_000)
	advisoryMS  = int64(90_000)
	maxInFlight = 64 // Per replica; the durable per-client admission limits are separate.
)

type limits struct {
	API, PerClient, Provider, Monthly, Queue int
}

type circle struct{ Lat, Lon, Miles float64 }

func footprint(id s2.CellID, band int) circle {
	c := s2.CellFromCellID(id).CapBound()
	ll := s2.LatLngFromPoint(c.Center())
	return circle{ll.Lat.Degrees(), ll.Lng.Degrees(), c.Radius().Radians()*3958.7613 + float64(band)}
}
func covers(outer, inner circle) bool {
	return core.Distance(outer.Lat, outer.Lon, inner.Lat, inner.Lon)+inner.Miles <= outer.Miles
}

// A parent's bounding cap covers the child cells, not necessarily every point
// of the children's bounding caps. Fetch enough for all four request caps.
func fetchCircle(parent s2.CellID, band int) circle {
	c := footprint(parent, band)
	for _, id := range parent.Children() {
		child := footprint(id, band)
		c.Miles = max(c.Miles, core.Distance(c.Lat, c.Lon, child.Lat, child.Lon)+child.Miles)
	}
	c.Miles = math.Ceil(c.Miles/1.15077945) * 1.15077945
	return c
}

type request struct {
	Cell    string `json:"cellToken"`
	Band    int    `json:"searchBandMi"`
	Purpose string `json:"purpose"`
	Last    string `json:"lastVersion,omitempty"`
	Ticket  int64  `json:"ticket,omitempty"`
}

func (r request) valid() bool {
	id := s2.CellIDFromToken(r.Cell)
	return id.IsValid() && id.Level() == 9 && id.ToToken() == r.Cell && slices.Contains([]int{16, 32, 64, 128, 200}, r.Band) &&
		(r.Purpose == "monitor" || r.Purpose == "advisory") && r.Ticket >= 0 && len(r.Last) <= 100
}

type reply struct {
	Code     int            `json:"-"`
	State    string         `json:"state"`
	Retry    int64          `json:"-"`
	Ticket   int64          `json:"ticket,omitempty"`
	Position int            `json:"position,omitempty"`
	Expires  int64          `json:"expiresUnixMs,omitempty"`
	Version  string         `json:"version,omitempty"`
	Stream   string         `json:"stream,omitempty"`
	Sequence int            `json:"sequence,omitempty"`
	ServedAt *time.Time     `json:"servedAt,omitempty"`
	Source   string         `json:"source,omitempty"`
	Schema   int            `json:"schemaVersion,omitempty"`
	NextPoll int64          `json:"nextPollAfterMs,omitempty"`
	Snapshot *core.Snapshot `json:"snapshot,omitempty"`
	Advisory *core.Snapshot `json:"advisory,omitempty"`
}

func state(code int, name string, retry int64) reply {
	return reply{Code: code, State: name, Retry: retry}
}

// A poll returns a complete observation of the requested footprint. It does
// not choose when to poll, decide what is fresh, or publish client responses.
type pollSource func(context.Context, circle) (core.Snapshot, error)
type broker struct {
	db     *sql.DB
	limits limits
	now    func() time.Time
	fetch  pollSource
	slots  chan struct{}
}

const schema = `
CREATE TABLE IF NOT EXISTS policy (id INTEGER PRIMARY KEY CHECK(id=1), settings TEXT NOT NULL, clock INTEGER NOT NULL DEFAULT 0, cooldown INTEGER NOT NULL DEFAULT 0);
CREATE TABLE IF NOT EXISTS usage (kind TEXT NOT NULL, who TEXT NOT NULL, at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS usage_time ON usage(at);
CREATE INDEX IF NOT EXISTS usage_window ON usage(kind,at);
CREATE INDEX IF NOT EXISTS usage_client ON usage(kind,who,at);
CREATE TABLE IF NOT EXISTS monthly (month TEXT PRIMARY KEY, used INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS sessions (client TEXT PRIMARY KEY, expires INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS sessions_expiry ON sessions(expires);
CREATE TABLE IF NOT EXISTS waiting (seq INTEGER PRIMARY KEY AUTOINCREMENT, client TEXT NOT NULL UNIQUE, query TEXT NOT NULL, expires INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS heads (parent TEXT NOT NULL, band INTEGER NOT NULL, generation INTEGER NOT NULL, lease INTEGER NOT NULL,
    at INTEGER NOT NULL DEFAULT 0, published INTEGER NOT NULL DEFAULT 0, payload BLOB, PRIMARY KEY(parent,band));
CREATE INDEX IF NOT EXISTS heads_expiry ON heads(at) WHERE payload IS NOT NULL;`

func openBroker(path string, l limits, clock func() time.Time, fetch pollSource) (*broker, error) {
	if min(l.API, l.PerClient, l.Provider, l.Monthly, l.Queue) < 1 || max(l.API, l.PerClient, l.Provider, l.Monthly, l.Queue) > 10_000_000 {
		return nil, errors.New("limits must be between 1 and 10000000")
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "_busy_timeout=5000&_journal_mode=WAL&_synchronous=FULL&_txlock=immediate"}
	db, err := sql.Open("sqlite3", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err := initializeDB(db, l); err != nil {
		db.Close()
		return nil, err
	}
	return &broker{db: db, limits: l, now: clock, fetch: fetch, slots: make(chan struct{}, maxInFlight)}, nil
}

func initializeDB(db *sql.DB, l limits) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	settings := fmt.Sprintf("%d:%d:%d:%d:%d", l.API, l.PerClient, l.Provider, l.Monthly, l.Queue)
	switch version {
	case 0:
		// Version zero is the original unversioned lab database, or an empty file.
		var existing bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE type='table' AND name NOT GLOB 'sqlite_*')`).Scan(&existing); err != nil {
			return err
		}
		if !existing {
			if _, err := tx.Exec(schema); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO policy(id,settings) VALUES(1,?)`, settings); err != nil {
				return err
			}
		} else {
			var tables int
			if err := tx.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('policy','usage','monthly','sessions','waiting','heads')`).Scan(&tables); err != nil {
				return err
			}
			if tables != 6 {
				return errors.New("unrecognized or incomplete broker database; existing data not migrated")
			}
		}
		if _, err := tx.Exec(`ALTER TABLE heads ADD COLUMN source_ns INTEGER;
			CREATE INDEX heads_lookup ON heads(parent,band,at,published,source_ns) WHERE payload IS NOT NULL;
			CREATE INDEX waiting_expiry ON waiting(expires);
			PRAGMA user_version=1`); err != nil {
			return err
		}
	case 1, 2, 3:
	default:
		return fmt.Errorf("unsupported broker database schema version %d (supported: 3)", version)
	}
	if version < 2 {
		if _, err := tx.Exec(`ALTER TABLE waiting ADD COLUMN upstream INTEGER NOT NULL DEFAULT 0;
			CREATE INDEX waiting_lane ON waiting(upstream,seq);
			ALTER TABLE heads ADD COLUMN next_due INTEGER NOT NULL DEFAULT 0;
			DROP INDEX heads_lookup;
			CREATE INDEX heads_lookup ON heads(parent,band,at,published,source_ns,next_due) WHERE payload IS NOT NULL;
			CREATE TABLE poll_demand (parent TEXT NOT NULL, band INTEGER NOT NULL, expires INTEGER NOT NULL, PRIMARY KEY(parent,band));
			CREATE INDEX poll_demand_expiry ON poll_demand(expires);
			PRAGMA user_version=2`); err != nil {
			return err
		}
	}
	if version < 3 {
		if _, err := tx.Exec(`ALTER TABLE poll_demand ADD COLUMN turn_since INTEGER NOT NULL DEFAULT 0;
				ALTER TABLE poll_demand ADD COLUMN turn_until INTEGER NOT NULL DEFAULT 0;
				PRAGMA user_version=3`); err != nil {
			return err
		}
	}
	var saved string
	if err := tx.QueryRow(`SELECT settings FROM policy WHERE id=1`).Scan(&saved); err != nil {
		return err
	}
	if settings != saved {
		return errors.New("lab database has different limits; use the same policy for all replicas or a new database")
	}
	return tx.Commit()
}

// BEGIN IMMEDIATE serializes short decisions across database connections, not provider I/O or JSON processing.
func (b *broker) transaction(ctx context.Context, f func(*sql.Tx, int64) (reply, error)) (reply, error) {
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return reply{}, err
	}
	defer tx.Rollback()
	n := b.now().UTC().UnixMilli()
	var last int64
	if err = tx.QueryRow(`SELECT clock FROM policy WHERE id=1`).Scan(&last); err != nil {
		return reply{}, err
	}
	if n < last {
		return state(503, "clock_rollback", last-n), nil
	}
	if _, err = tx.Exec(`UPDATE policy SET clock=? WHERE id=1`, n); err != nil {
		return reply{}, err
	}
	r, err := f(tx, n)
	if err != nil {
		return reply{}, err
	}
	return r, tx.Commit()
}

// Rows at the left endpoint of the rolling minute have expired.
func window(tx *sql.Tx, kind, client string, limit int, n int64) (remaining int, retry int64, err error) {
	q := `SELECT count(*), coalesce(min(at),0) FROM usage WHERE kind=? AND at>?`
	args := []any{kind, n - minute}
	if client != "" {
		q += ` AND who=?`
		args = append(args, client)
	}
	var count int
	var oldest int64
	err = tx.QueryRow(q, args...).Scan(&count, &oldest)
	return limit - count, max(1, oldest+minute-n), err
}
func charge(tx *sql.Tx, kind, client string, n int64) error {
	_, err := tx.Exec(`INSERT INTO usage VALUES(?,?,?)`, kind, client, n)
	return err
}
func (b *broker) ingress(ctx context.Context, client string) (reply, error) {
	return b.transaction(ctx, func(tx *sql.Tx, n int64) (reply, error) {
		if _, err := tx.Exec(`DELETE FROM usage WHERE at<=?`, n-minute); err != nil {
			return reply{}, err
		}
		for _, v := range []struct {
			id    string
			limit int
		}{{"", 4 * b.limits.API}, {client, 4 * b.limits.PerClient}} {
			left, wait, err := window(tx, "ingress", v.id, v.limit, n)
			if err != nil {
				return reply{}, err
			}
			if left <= 0 {
				return state(429, "ingress_limited", wait), nil
			}
		}
		return reply{}, charge(tx, "ingress", client, n)
	})
}

type waiter struct {
	seq, expires int64
	query        string
}

func (b *broker) queue(tx *sql.Tx, n int64, client, key string, w waiter, wait int64, upstream bool) (reply, error) {
	if w.seq == 0 {
		var size int
		var earliest int64
		if err := tx.QueryRow(`SELECT count(*),coalesce(min(expires),0) FROM waiting`).Scan(&size, &earliest); err != nil {
			return reply{}, err
		}
		if size >= b.limits.Queue {
			return state(429, "queue_full", min(5000, max(1, earliest-n))), nil
		}
		if wait >= queueTTL {
			return state(429, "budget_limited", wait), nil
		}
		w.expires = n + queueTTL
		res, err := tx.Exec(`INSERT INTO waiting(client,query,expires,upstream) VALUES(?,?,?,?)`, client, key, w.expires, upstream)
		if err != nil {
			return reply{}, err
		}
		w.seq, err = res.LastInsertId()
		if err != nil {
			return reply{}, err
		}
	} else if _, err := tx.Exec(`UPDATE waiting SET upstream=? WHERE seq=? AND upstream<>?`, upstream, w.seq, upstream); err != nil {
		return reply{}, err
	}
	r := state(202, "queued", 0)
	r.Ticket = w.seq
	r.Expires = w.expires
	err := tx.QueryRow(`SELECT count(*) FROM waiting WHERE upstream=? AND seq<=?`, upstream, w.seq).Scan(&r.Position)
	// Approximate the time to serve the clients ahead, not one status poll per
	// second per waiting client. This is a retry hint, never a promised slot.
	rate := b.limits.API
	if upstream {
		rate = b.limits.Provider
	}
	spacing := int64(r.Position-1) * minute / int64(rate)
	r.Retry = min(max(1000, wait, spacing), w.expires-n)
	return r, err
}
func (b *broker) cancel(ctx context.Context, client string, ticket int64) (reply, error) {
	return b.transaction(ctx, func(tx *sql.Tx, n int64) (reply, error) {
		res, err := tx.Exec(`DELETE FROM waiting WHERE client=? AND seq=? AND expires>?`, client, ticket, n)
		if err != nil {
			return reply{}, err
		}
		count, err := res.RowsAffected()
		if count == 0 {
			return state(410, "ticket_gone", 0), err
		}
		return state(200, "cancelled", 0), err
	})
}

func providerWait(tx *sql.Tx, l limits, n int64, reserveForQueue bool) (wait int64, left int, err error) {
	left, wait, err = window(tx, "provider", "", l.Provider, n)
	if err != nil {
		return 0, 0, err
	}
	reserve := 0
	if reserveForQueue {
		reserve = 1
	}
	if left > reserve {
		wait = 0
	}
	t := time.UnixMilli(n).UTC()
	var used int
	var cooldown int64
	if err = tx.QueryRow(`SELECT cooldown, coalesce((SELECT used FROM monthly WHERE month=?),0) FROM policy WHERE id=1`, t.Format("2006-01")).Scan(&cooldown, &used); err != nil {
		return 0, 0, err
	}
	if used >= l.Monthly {
		reset := time.Date(t.Year(), t.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		wait = max(wait, reset.UnixMilli()-n)
	}
	return max(wait, cooldown-n), left, nil
}
