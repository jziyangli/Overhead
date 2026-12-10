package main

import (
	"context"
	"database/sql"
	"time"

	"github.com/golang/geo/s2"
	"overhead/internal/core"
)

const (
	minPollMS     = 15_000
	demandGraceMS = 45_000
	maxDemand     = 128
)

// Count recently requested refresh keys, not users or reads. Keep the work
// bounded even when clients request distinct cells and search bands.
func pollSpacing(tx *sql.Tx, parent string, band, rate int, now int64) (int64, error) {
	if _, err := tx.Exec(`DELETE FROM poll_demand WHERE expires<=?`, now); err != nil {
		return 0, err
	}
	var active int
	var known bool
	if err := tx.QueryRow(`SELECT (SELECT count(*) FROM poll_demand),
		EXISTS(SELECT 1 FROM poll_demand WHERE parent=? AND band=?)`, parent, band).Scan(&active, &known); err != nil {
		return 0, err
	}
	if !known {
		if active >= maxDemand {
			return 0, nil
		}
		active++
	}
	spacing := max(minPollMS, (int64(active)*minute+int64(rate)-1)/int64(rate))
	if err := retainDemand(tx, parent, band, now+spacing+demandGraceMS); err != nil {
		return 0, err
	}
	return spacing, nil
}

func retainDemand(tx *sql.Tx, parent string, band int, until int64) error {
	_, err := tx.Exec(`INSERT INTO poll_demand VALUES(?,?,?)
		ON CONFLICT(parent,band) DO UPDATE SET expires=max(expires,excluded.expires)`, parent, band, until)
	return err
}

func (b *broker) poll(ctx context.Context, q request, cell s2.CellID, generation int) (reply, error) {
	region := fetchCircle(cell.Parent(8), q.Band)
	// Once reserved, the bounded refresh may benefit others even if the
	// first client disconnects. Never hold a transaction over I/O.
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	snap, err := b.fetch(work, region)
	var discovery int64
	if err == nil && q.Band == 16 {
		cfg := core.Defaults()
		cfg.Provider, cfg.Interval, cfg.Lat, cfg.Lon, cfg.Radius = "flyitalyadsb.com", 15, region.Lat, region.Lon, 7
		// The coarse envelope is only a scheduling hint. It never replaces
		// per-client filters or qualifies an observation.
		discovery = core.DesiredInterval(cfg, snap).Milliseconds()
	}
	h, result, err := b.publish(cell.Parent(8).ToToken(), q.Band, generation, snap, err, discovery)
	if err != nil || result.Code != 0 {
		return result, err
	}
	return b.deliver(ctx, q, h, &snap)
}
