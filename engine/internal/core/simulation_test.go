package core

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"time"
)

// Deterministic idealized replay. No network data; all paths are straight and
// positions exact. Includes true crossings and non-crossing nearby traffic.
func TestSyntheticAirspaceReplay(t *testing.T) {
	type path struct {
		id                 string
		mid, offset, speed float64
		cross              bool
	}
	r := rand.New(rand.NewSource(42))
	var paths []path
	for i := 0; i < 240; i++ {
		mid := 600 + r.Float64()*85200
		offset := r.Float64()*6 - 3
		speed := 180 + r.Float64()*320
		paths = append(paths, path{fmt.Sprintf("%06x", i+1), mid, offset, speed, math.Abs(offset) <= 2})
	}
	start := time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)
	type result struct{ polls, confirmed, estimated, falsePos, actual int }
	run := func(adaptive, estimated bool) result {
		c := smartConfig()
		c.Adaptive = adaptive
		c.EstimatedCrossings = estimated
		var tr Tracker
		var budget Budget
		next := start
		var out result
		seen := map[string]bool{}
		actual := map[string]bool{}
		for _, p := range paths {
			actual[p.id] = p.cross
			if p.cross {
				out.actual++
			}
		}
		for sec := 0; sec < 86400; sec++ {
			now := start.Add(time.Duration(sec) * time.Second)
			if now.Before(next) || !budget.Reserve(c, now) {
				continue
			}
			out.polls++
			var planes []Aircraft
			for _, p := range paths {
				x := (float64(sec) - p.mid) * p.speed * milesPerNM / 3600
				if math.Hypot(x, p.offset) > SearchRadius(c) {
					continue
				}
				a := atMiles(c, x, p.offset, p.speed, 90)
				a.Hex = p.id
				a.SeenPos = ptr(0)
				planes = append(planes, a)
			}
			for _, s := range tr.Detect(c, planes, now) {
				if seen[s.Hex] {
					t.Fatalf("duplicate %s", s.Hex)
				}
				seen[s.Hex] = true
				if !actual[s.Hex] {
					out.falsePos++
				} else if s.Estimated {
					out.estimated++
				} else {
					out.confirmed++
				}
			}
			next = now.Add(DesiredInterval(c, Snapshot{planes, now}))
			next = maxTime(next, budget.Ready(c, now))
		}
		return out
	}
	fixed := run(false, false)
	interpolated := run(false, true)
	smart := run(true, true)
	t.Logf("fixed=%+v; fixed+interpolation=%+v; adaptive+interpolation=%+v", fixed, interpolated, smart)
	if fixed.polls != 480 || smart.polls > fixed.polls+2 || interpolated.polls != fixed.polls || fixed.falsePos != 0 || interpolated.falsePos != 0 || smart.falsePos != 0 {
		t.Fatal("quota or false positive regression")
	}
	if interpolated.confirmed+interpolated.estimated <= fixed.confirmed || smart.confirmed+smart.estimated <= fixed.confirmed {
		t.Fatal("no improvement over baseline in straight-path replay")
	}
}
