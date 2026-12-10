package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/golang/geo/s2"
	"overhead/internal/core"
)

type cacheHead struct {
	parent          string
	band, published int
	at              int64
	chosenAt        int64
	nextDue         int64
	sourceNS        sql.NullInt64 // A legacy head has only a millisecond timestamp until its next refresh.
}

func (r request) ttl() int64 {
	if r.Purpose == "advisory" {
		return advisoryMS
	}
	return liveMS
}

func headQuery(parentCount int) string {
	return `SELECT parent,band,at,published,source_ns,next_due FROM heads WHERE parent IN (?` + strings.Repeat(",?", parentCount-1) + `)
		AND band>=? AND at BETWEEN ? AND ? AND payload IS NOT NULL ORDER BY at DESC,parent,band`
}

func cached(tx *sql.Tx, r request, cell s2.CellID, n int64) (*cacheHead, error) {
	parent := cell.Parent(8)
	candidates := append([]s2.CellID{parent}, parent.AllNeighbors(8)...)
	args := make([]any, 0, len(candidates)+3)
	for _, id := range candidates {
		args = append(args, id.ToToken())
	}
	args = append(args, r.Band, n-r.ttl(), n)
	rows, err := tx.Query(headQuery(len(candidates)), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	want := footprint(cell, r.Band)
	for rows.Next() {
		var h cacheHead
		if err := rows.Scan(&h.parent, &h.band, &h.at, &h.published, &h.sourceNS, &h.nextDue); err != nil {
			return nil, err
		}
		if covers(fetchCircle(s2.CellIDFromToken(h.parent), h.band), want) {
			h.chosenAt = n
			return &h, nil
		}
	}
	return nil, rows.Err()
}

func (h *cacheHead) version(r request, ns int64) string {
	return fmt.Sprintf("%s:%d:%s:%s:%d:%d", r.Cell, r.Band, r.Purpose, h.parent, h.band, ns)
}

// Only fetch the chosen generation. A replacement between admission and read
// asks the client to retry, never serves different bytes under the old version.
func (b *broker) deliver(ctx context.Context, r request, h *cacheHead, snap *core.Snapshot) (reply, error) {
	if err := ctx.Err(); err != nil {
		return reply{}, err
	}
	v := ""
	if h.sourceNS.Valid {
		if time.Unix(0, h.sourceNS.Int64).UnixMilli() != h.at {
			return reply{}, errors.New("inconsistent cached source timestamp")
		}
		v = h.version(r, h.sourceNS.Int64)
	}
	if snap == nil && (v == "" || r.Last != v) {
		var raw []byte
		err := b.db.QueryRowContext(ctx, `SELECT payload FROM heads WHERE parent=? AND band=? AND published=? AND at=? AND payload IS NOT NULL`,
			h.parent, h.band, h.published, h.at).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return state(202, "refreshing", 1000), nil
		}
		if err != nil {
			return reply{}, err
		}
		snap = new(core.Snapshot)
		if err = json.Unmarshal(raw, snap); err != nil {
			return reply{}, err
		}
		if snap.At.UnixMilli() != h.at || snap.Aircraft == nil || (h.sourceNS.Valid && snap.At.UnixNano() != h.sourceNS.Int64) {
			return reply{}, errors.New("inconsistent cached snapshot")
		}
		v = h.version(r, snap.At.UnixNano())
	}
	served := b.now().UTC()
	if served.UnixMilli() < h.chosenAt {
		return state(503, "clock_rollback", h.chosenAt-served.UnixMilli()), nil
	}
	age := served.UnixMilli() - h.at
	if age < 0 || age > r.ttl() {
		return state(503, "snapshot_expired", 1000), nil
	}
	out := reply{Code: 200, State: "live", Source: "synthetic", Schema: 1, Version: v, Stream: fmt.Sprintf("%s:%d", h.parent, h.band),
		Sequence: h.published, ServedAt: &served, NextPoll: max(1000, h.nextDue-served.UnixMilli())}
	if r.Last == v {
		out.State = "unchanged"
		return out, nil
	}
	want := footprint(s2.CellIDFromToken(r.Cell), r.Band)
	ac := make([]core.Aircraft, 0, len(snap.Aircraft))
	for _, a := range snap.Aircraft {
		if a.Lat == nil || a.Lon == nil || math.Abs(*a.Lat) > 90 || math.Abs(*a.Lon) > 180 || core.Distance(want.Lat, want.Lon, *a.Lat, *a.Lon) > want.Miles {
			continue
		}
		if r.Purpose == "monitor" && (a.SeenPos == nil || *a.SeenPos < 0 || *a.SeenPos+float64(age)/1000 > 30) {
			continue
		}
		ac = append(ac, a)
	}
	s := &core.Snapshot{At: snap.At, Aircraft: ac}
	if r.Purpose == "advisory" {
		out.State = "advisory"
		out.Advisory = s
	} else {
		out.Snapshot = s
	}
	return out, nil
}
