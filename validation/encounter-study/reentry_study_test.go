package main

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"overhead/internal/core"
)

func TestReentryStudy(t *testing.T) {
	dir := os.Getenv("REENTRY_DATA")
	out, err := os.Create(os.Getenv("REENTRY_OUT"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	w := csv.NewWriter(out)
	w.Write(strings.Fields("area month radius seconds scenario requests unmatched duplicates matched inner returns"))
	for _, area := range []string{"Cerritos", "Klahanie"} {
		for m, month := range []string{"april", "may", "june"} {
			base := filepath.Join(dir, month+"-final.jsonl")
			if area == "Cerritos" {
				base = filepath.Join(dir, "cerritos", fmt.Sprintf("2025-%02d-01.jsonl", m+4))
			}
			rows, err := load(base)
			if err != nil {
				t.Fatal(err)
			}
			start := time.UnixMilli(rows[0].MS).UTC().Truncate(time.Hour)
			open, err := load(filepath.Join(filepath.Dir(base), start.Format("2006-01-02")+"-opening.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			rows = append(open, rows...)
			c := core.Defaults()
			c.Lat, c.Lon, c.Provider = parkLat, parkLon, "adsb.fi"
			if area == "Cerritos" {
				c.Lat, c.Lon = 33.8787, -118.0498
			}
			for _, radius := range []float64{.5, 1, 2, 5} {
				c.Radius = radius
				c.EstimatedCrossings = os.Getenv("REENTRY_DIRECT") != "1" || radius != .5
				ref := references(c, rows)
				for _, sec := range []int{15, 90, 180} {
					c.Interval = sec
					for i := 0; i < 9; i++ {
						opts := trial{phase: time.Duration(((i+1)/2)*sec/5) * time.Second}
						if i > 0 && i%2 == 0 {
							opts.outageAt = time.Duration(i*30) * time.Minute
							opts.outageLength = 5 * time.Minute
						}
						result, _ := simulate(c, rows, ref, start, opts, nil)
						var matched, inner, returns []string
						for id, ps := range ref {
							for j, p := range ps {
								if !result.matched[p] {
									continue
								}
								key := fmt.Sprintf("%s-%d", id, p.points[0].MS)
								matched = append(matched, key)
								if closestObserved(c, p) <= radius/4 {
									inner = append(inner, key)
								}
								if j > 0 {
									returns = append(returns, key)
								}
							}
						}
						sort.Strings(matched)
						sort.Strings(inner)
						sort.Strings(returns)
						w.Write([]string{area, month, fmt.Sprint(radius), fmt.Sprint(sec), fmt.Sprint(i), fmt.Sprint(result.requests), fmt.Sprint(result.fp), fmt.Sprint(result.dups), strings.Join(matched, " "), strings.Join(inner, " "), strings.Join(returns, " ")})
					}
				}
			}
			w.Flush()
			if err := w.Error(); err != nil {
				t.Fatal(err)
			}
		}
	}
}
