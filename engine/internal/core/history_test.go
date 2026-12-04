package core

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestTrackOrigin(t *testing.T) {
	day := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	a := plane()
	a.Reg = "NTEST"
	a.Lat, a.Lon, a.SeenPos = ptr(47.34), ptr(-122.2267), ptr(0)
	event := Event{Time: day.Add(130 * time.Second), Sample: Sample{Aircraft: a}}
	const rows = `[100,47.328077,-122.226703,50,75,0,1,576,{"flight":"ASA123"},null,75],
	[115,47.333,-122.2267,300,80,4,0,960],
	[130,47.34,-122.2267,550,82,12,0,960]`
	for _, tt := range []struct {
		name, trace, want string
		malformed         bool
	}{
		{"climb", rows, "KS50", false},
		{"repeated fix", strings.Replace(rows, "[115,", "[100,47.32808,-122.22670,50,75,0,1,576],[115,", 1), "KS50", false},
		{"simultaneous jump", strings.Replace(rows, "[115,", "[100,47.339,-122.22670,350,75,0,1,576],[115,", 1), "", false},
		{"receiver jitter after climb", rows + `,[130,47.3417,-122.2267,550,82,12,0,960]`, "KS50", false},
		{"sub-second jitter", strings.Replace(rows, "[130,", "[129.5,47.3365,-122.2267,550,82,12,0,960],[130,", 1), "KS50", false},
		{"excessive jitter", rows + `,[130,47.344,-122.2267,550,82,12,0,960]`, "", false},
		{"contradictory height", rows + `,[130,47.3417,-122.2267,1550,82,12,0,960]`, "", false},
		{"inconsistent altitude", strings.Replace(rows, ",50,75,", ",7500,75,", 1), "", false},
		{"ignore later landing", rows + `,[131,47.34,-122.2267,"ground",0,0,0,0]`, "KS50", false},
		{"landing", strings.Replace(rows, "550", `"ground"`, 1), "", false},
		{"reused callsign", strings.Replace(rows, "ASA123", "OTHER", 1), "", false},
		{"leg break", strings.Replace(rows, "12,0,960", "12,2,960", 1), "", false},
		{"wrong position", strings.Replace(rows, "47.34,", "47.35,", 1), "", false},
		{"missing takeoff", strings.Replace(rows, "47.328077", "47.30", 1), "", false},
		{"out of order", strings.Replace(rows, "115,", "135,", 1) + `,[108,47.34,-122.2267,550,82,12,0,960]`, "", true},
		{"malformed", `[100,47]`, "", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/history/abc123/2025-06-01" || r.Header.Get("X-Api-Key") != "history-only" {
					t.Error("wrong request")
				}
				fmt.Fprintf(w, `{"icao":"abc123","r":"NTEST","timestamp":%d,"trace":[%s]}`, day.Unix(), tt.trace)
			}))
			defer srv.Close()
			cl := NewClient()
			cl.HistoryBase = srv.URL
			reservations := 0
			got, err := cl.TrackOrigin(context.Background(), "history-only", event, func() error { reservations++; return nil })
			if got != tt.want || (err != nil) != tt.malformed || reservations != 1 {
				t.Fatalf("got %q, %v, %d reservations", got, err, reservations)
			}
		})
	}
}

func TestMidnightTrackAndReservation(t *testing.T) {
	day := time.Date(2025, 6, 1, 0, 0, 0, 0, time.UTC)
	a := plane()
	a.Lat, a.Lon, a.SeenPos, a.Reg = ptr(47.34), ptr(-122.2267), ptr(0), "NTEST"
	event := Event{Time: day.Add(15 * time.Second), Sample: Sample{Aircraft: a}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/history/abc123/2025-06-01":
			fmt.Fprintf(w, `{"icao":"abc123","r":"NTEST","timestamp":%d,"trace":[[15,47.34,-122.2267,550,82,12,0,960]]}`, day.Unix())
		case "/history/abc123/2025-05-31":
			fmt.Fprintf(w, `{"icao":"abc123","r":"NTEST","timestamp":%d,"trace":[[86385,47.328077,-122.226703,50,75,0,1,576]]}`, day.Unix()-86400)
		default:
			t.Error("unexpected aircraft or day")
		}
	}))
	defer srv.Close()
	cl := NewClient()
	cl.HistoryBase = srv.URL
	n := 0
	got, err := cl.TrackOrigin(context.Background(), "key", event, func() error { n++; return nil })
	if err != nil || got != "KS50" || n != 2 {
		t.Fatalf("got %q err %v calls %d", got, err, n)
	}
	blocked := errors.New("no quota")
	if _, err := cl.TrackOrigin(context.Background(), "key", event, func() error { return blocked }); !errors.Is(err, blocked) {
		t.Fatal(err)
	}
	event.Sample.Estimated = true
	if got, err := cl.TrackOrigin(context.Background(), "key", event, func() error { return blocked }); err != nil || got != "" {
		t.Fatal("requested estimated crossing")
	}
	event.Sample.Estimated = false
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := cl.TrackOrigin(ctx, "key", event, func() error { return blocked }); !errors.Is(err, context.Canceled) {
		t.Fatal("reserved after cancellation", err)
	}
	event.Sample.Flight, event.Sample.Reg = "", ""
	if _, err := cl.TrackOrigin(context.Background(), "key", event, func() error { return blocked }); err != nil {
		t.Fatal("requested unmatchable aircraft")
	}
}

func TestPastDeparture(t *testing.T) {
	at := time.Date(2025, 6, 1, 1, 0, 0, 0, time.UTC)
	leg := fmt.Sprintf(`{"icao":"abc123","r":"NTEST","callsign":"ASA123","first_seen":%d,"last_seen":%d,"from":{"airport":"KHHR","seen":"low","time":%d}}`, at.Unix()-600, at.Unix()+600, at.Unix()-600)
	for _, tt := range []struct {
		name, record string
		ok           bool
	}{
		{"single", leg, true},
		{"overlap", leg + "," + leg, false},
		{"other aircraft", strings.Replace(leg, "abc123", "abcdef", 1), false},
		{"other registration", strings.Replace(leg, "NTEST", "OTHER", 1), false},
		{"other callsign", strings.Replace(leg, "ASA123", "OTHER", 1), false},
		{"approach only", strings.Replace(leg, "low", "approach", 1), false},
		{"unknown", strings.Replace(leg, "KHHR", "", 1), false},
		{"placeholder", strings.Replace(leg, "KHHR", "ZZZZ", 1), false},
		{"near airport", strings.Replace(leg, `"seen"`, `"near":true,"seen"`, 1), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.RequestURI() != "/flights/icao/abc123?from=2025-05-31&to=2025-06-01" {
					t.Error("wrong flight log query")
				}
				fmt.Fprintf(w, `{"count":%d,"flights":[%s]}`, strings.Count(tt.record, `"icao"`), tt.record)
			}))
			defer srv.Close()
			cl := NewClient()
			cl.HistoryBase = srv.URL
			origin, err := cl.PastDeparture(context.Background(), "key", "abc123", "ASA123", "NTEST", at, at.Add(24*time.Hour), func() error { return nil })
			if err != nil || (origin != nil) != tt.ok || (tt.ok && origin.Airport != "KHHR") {
				t.Fatalf("got %+v err %v", origin, err)
			}
		})
	}
}
