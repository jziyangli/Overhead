package main

import (
	"context"
	"fmt"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"overhead/internal/core"
)

func denseSnapshot(b *testing.B, c *labClock, count int) core.Snapshot {
	b.Helper()
	s, err := synthetic(context.Background(), circle{47.6062, -122.3321, 16})
	if err != nil {
		b.Fatal(err)
	}
	s.At = c.now()
	row := s.Aircraft[0]
	s.Aircraft = make([]core.Aircraft, count)
	for i := range s.Aircraft {
		s.Aircraft[i] = row
		s.Aircraft[i].Hex = fmt.Sprintf("%06x", i+1)
	}
	return s
}

// Includes durable ingress and API accounting; excludes HTTP serialization and provider I/O.
func BenchmarkWarmPoll(b *testing.B) {
	for _, count := range []int{1, 2048} {
		for _, unchanged := range []bool{false, true} {
			kind := "live"
			if unchanged {
				kind = "unchanged"
			}
			b.Run(fmt.Sprintf("%s/%d", kind, count), func(b *testing.B) {
				clock := foreverish()
				ctx := context.Background()
				s := denseSnapshot(b, clock, count)
				p := lab(b, filepath.Join(b.TempDir(), "dense.db"), limits{10_000_000, 10_000_000, 24, 1000, 128}, clock,
					func(context.Context, circle) (core.Snapshot, error) { return s, nil })
				q := query(47.6062, -122.3321)
				warm, err := p.observe(ctx, "reader", q)
				if err != nil || warm.Code != 200 || len(warm.Snapshot.Aircraft) != count {
					b.Fatalf("warm-up: %v, %s", err, warm.State)
				}

				if unchanged {
					q.Last = warm.Version
				}
				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					if r, err := p.ingress(ctx, "reader"); err != nil || r.Code != 0 {
						b.Fatalf("ingress: %v, %s", err, r.State)
					}
					if r, err := p.observe(ctx, "reader", q); err != nil || r.State != kind {
						b.Fatalf("poll: %v, %s", err, r.State)
					}
				}
			})
		}
	}
}

// Fixed concurrency and a fixed source clock isolate warm storage contention from tracking latency.
func BenchmarkConcurrentWarmHTTP(b *testing.B) {
	const clients = 16
	c := foreverish()
	s := denseSnapshot(b, c, 2048)
	q := query(47.6062, -122.3321)
	var urls []string
	path := filepath.Join(b.TempDir(), "burst.db")
	for i := 0; i < 2; i++ {
		p := lab(b, path, limits{10_000_000, 10_000_000, 24, 1000, 128}, c, func(context.Context, circle) (core.Snapshot, error) { return s, nil })
		server := httptest.NewServer(p)
		b.Cleanup(server.Close)
		urls = append(urls, server.URL)
	}
	warm := post(urls[0], "warm", q)
	if warm.err != nil || warm.State != "live" || warm.Version == "" {
		b.Fatal("warm-up:", warm.err, warm.State)
	}
	q.Last = warm.Version
	times := make([]time.Duration, b.N)
	var wg sync.WaitGroup
	b.ResetTimer()
	for id := 0; id < min(clients, b.N); id++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			name := fmt.Sprintf("reader-%d", id)
			for i := id; i < b.N; i += clients {
				start := time.Now()
				r := post(urls[id%len(urls)], name, q)
				times[i] = time.Since(start)
				if r.err != nil || r.State != "unchanged" || r.Version != q.Last {
					b.Errorf("conditional poll: %v %s", r.err, r.State)
					return
				}
			}
		}()
	}
	wg.Wait()
	b.StopTimer()
	slices.Sort(times)
	for _, p := range []int{50, 95, 99} {
		index := (p*len(times)+99)/100 - 1
		b.ReportMetric(float64(times[index].Microseconds())/1000, fmt.Sprintf("p%d-ms", p))
	}
}
