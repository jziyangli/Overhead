package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/golang/geo/s2"
	"overhead/internal/core"
)

func (b *broker) observe(ctx context.Context, client string, q request) (reply, error) {
	if !q.valid() {
		return state(400, "invalid_observation_request", 0), nil
	}
	cell := s2.CellIDFromToken(q.Cell)
	parent := cell.Parent(8)
	key := fmt.Sprintf("%s:%d:%s", q.Cell, q.Band, q.Purpose)
	var generation int
	var selected *cacheHead
	r, err := b.transaction(ctx, func(tx *sql.Tx, n int64) (reply, error) {
		if _, err := tx.Exec(`DELETE FROM sessions WHERE expires<=?`, n); err != nil {
			return reply{}, err
		}
		if _, err := tx.Exec(`DELETE FROM waiting WHERE expires<=?`, n); err != nil {
			return reply{}, err
		}
		var active bool
		var head int64
		err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM sessions WHERE client=?),coalesce((SELECT min(seq) FROM waiting),0)`, client).Scan(&active, &head)
		if err != nil {
			return reply{}, err
		}
		var w waiter
		if err = tx.QueryRow(`SELECT seq,expires,query FROM waiting WHERE client=?`, client).Scan(&w.seq, &w.expires, &w.query); err != nil && !errors.Is(err, sql.ErrNoRows) {
			return reply{}, err
		}
		if q.Ticket != 0 && q.Ticket != w.seq {
			return state(410, "ticket_gone", 0), nil
		}
		if w.seq != 0 && w.query != key {
			return state(409, "already_queued_for_another_request", 0), nil
		}
		all, windowWait, err := window(tx, "api", "", b.limits.API, n)
		if err != nil {
			return reply{}, err
		}
		personal, personWait, err := window(tx, "api", client, b.limits.PerClient, n)
		if err != nil {
			return reply{}, err
		}
		var wait int64
		if all <= 0 {
			wait = windowWait
		}
		if personal <= 0 {
			wait = max(wait, personWait)
		}
		if !active && (wait > 0 || (head != 0 && w.seq != head)) {
			return b.queue(tx, n, client, key, w, wait)
		}
		if active && (wait > 0 || (head != 0 && all == 1)) {
			return state(429, "api_limited", max(wait, 1000)), nil
		}
		selected, err = cached(tx, q, cell, n)
		if err != nil {
			return reply{}, err
		}
		var hit reply
		if selected == nil {
			// A fenced generation identifies the only worker allowed to publish.
			var lease int64
			err = tx.QueryRow(`SELECT lease FROM heads WHERE parent=? AND band=?`, parent.ToToken(), q.Band).Scan(&lease)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return reply{}, err
			}
			if lease > n {
				hit = state(202, "refreshing", min(1000, lease-n))
			} else {
				delay, err := providerWait(tx, b.limits, n, active && head != 0)
				if err != nil {
					return reply{}, err
				}
				if delay > 0 {
					if !active {
						return b.queue(tx, n, client, key, w, delay)
					}
					return state(429, "provider_limited", delay), nil
				}
				if err = charge(tx, "provider", "", n); err != nil {
					return reply{}, err
				}
				if _, err = tx.Exec(`UPDATE heads SET payload=NULL WHERE payload IS NOT NULL AND at<?`, n-5*minute); err != nil {
					return reply{}, err
				}
				if _, err = tx.Exec(`INSERT INTO monthly VALUES(?,1) ON CONFLICT(month) DO UPDATE SET used=used+1`, time.UnixMilli(n).UTC().Format("2006-01")); err != nil {
					return reply{}, err
				}
				err = tx.QueryRow(`INSERT INTO heads(parent,band,generation,lease) VALUES(?,?,1,?)
					ON CONFLICT(parent,band) DO UPDATE SET generation=generation+1,lease=excluded.lease RETURNING generation`,
					parent.ToToken(), q.Band, n+leaseMS).Scan(&generation)
				if err != nil {
					return reply{}, err
				}
			}
		}
		if err = charge(tx, "api", client, n); err != nil {
			return reply{}, err
		}
		if _, err = tx.Exec(`INSERT INTO sessions VALUES(?,?) ON CONFLICT(client) DO UPDATE SET expires=excluded.expires`, client, n+sessionTTL); err != nil {
			return reply{}, err
		}
		if w.seq != 0 {
			if _, err = tx.Exec(`DELETE FROM waiting WHERE seq=?`, w.seq); err != nil {
				return reply{}, err
			}
		}
		return hit, nil
	})
	if err != nil || r.Code != 0 {
		return r, err
	}
	if selected != nil {
		return b.deliver(ctx, q, selected, nil)
	}
	// Once reserved, the bounded shared refresh can benefit other waiters even
	// if the first client disconnects. Never hold a SQLite transaction over I/O.
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	snap, fetchErr := b.fetch(work, fetchCircle(parent, q.Band))
	return b.publish(ctx, q, cell, generation, snap, fetchErr)
}

func (b *broker) publish(ctx context.Context, q request, cell s2.CellID, generation int, snap core.Snapshot, fetchErr error) (reply, error) {
	parent := cell.Parent(8)
	var raw []byte
	if fetchErr == nil {
		var err error
		raw, err = json.Marshal(snap)
		if err != nil {
			return reply{}, fmt.Errorf("encode provider snapshot: %w", err)
		}
	}
	var selected *cacheHead
	var loaded *core.Snapshot
	publish, stop := context.WithTimeout(context.Background(), 2*time.Second)
	defer stop()
	r, err := b.transaction(publish, func(tx *sql.Tx, n int64) (reply, error) {
		var cooldown int64
		var he core.HTTPError
		if errors.As(fetchErr, &he) && (he.Code == 429 || he.Code == 403 || he.Code == 401) {
			cooldown = max(minute, he.Retry.Milliseconds())
			if he.Code != 429 {
				cooldown = max(cooldown, 15*minute)
			}
			// A genuine upstream throttle applies even if this lease has since expired.
			if _, err := tx.Exec(`UPDATE policy SET cooldown=max(cooldown,?) WHERE id=1`, n+cooldown); err != nil {
				return reply{}, err
			}
		}
		var previous, lease int64
		var owner int
		if err := tx.QueryRow(`SELECT generation,at,lease FROM heads WHERE parent=? AND band=?`, parent.ToToken(), q.Band).Scan(&owner, &previous, &lease); err != nil {
			return reply{}, err
		}
		if owner != generation || lease <= n {
			return state(503, "refresh_superseded", 1000), nil
		}
		if _, err := tx.Exec(`UPDATE heads SET lease=0 WHERE parent=? AND band=?`, parent.ToToken(), q.Band); err != nil {
			return reply{}, err
		}
		if fetchErr != nil {
			if cooldown > 0 {
				return state(503, "provider_cooldown", cooldown), nil
			}
			return state(503, "provider_unavailable", 1000), nil
		}
		at := snap.At.UnixMilli()
		if snap.At.IsZero() || snap.Aircraft == nil || at > n || n-at > liveMS || at < previous {
			return state(503, "invalid_source_snapshot", 1000), nil
		}
		if at == previous {
			// Equal source time is not a new observation, even if a duplicate
			// response carries different rows.
			var err error
			selected, err = cached(tx, q, cell, n)
			if err == nil && selected == nil {
				return state(503, "no_new_observation", 1000), nil
			}
			return reply{}, err
		}
		if len(raw) > 8<<20 {
			return state(503, "oversize_snapshot", 1000), nil
		}
		ns := snap.At.UnixNano()
		if _, err := tx.Exec(`UPDATE heads SET at=?,source_ns=?,published=generation,payload=? WHERE parent=? AND band=?`, at, ns, raw, parent.ToToken(), q.Band); err != nil {
			return reply{}, err
		}
		selected = &cacheHead{parent: parent.ToToken(), band: q.Band, published: generation, at: at, chosenAt: n, sourceNS: sql.NullInt64{Int64: ns, Valid: true}}
		loaded = &snap
		return reply{}, nil
	})
	if err != nil || r.Code != 0 {
		return r, err
	}
	return b.deliver(ctx, q, selected, loaded)
}
