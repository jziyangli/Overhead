package core

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Optional offline replay. The encounter comes from the regional snapshot,
// independently of the daily track served by the local history fixture.
func TestArchivedDepartures(t *testing.T) {
	root := os.Getenv("OVERHEAD_REPLAY_DIR")
	if root == "" {
		t.Skip("set OVERHEAD_REPLAY_DIR to the prepared public sample directory")
	}
	var cases []struct {
		Date, Equipment string
		Aircraft        struct {
			Aircraft
			MS int64
		}
	}
	raw, err := os.ReadFile(filepath.Join(root, "departure-cases.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) != 6 {
		t.Fatalf("expected six sample sightings, got %d (%v)", len(cases), err)
	}
	// Expected inferences for this specific audited cohort only.
	expected := map[string]string{"RV12": "KS50", "C182": "KBVS", "P28A": "KPAE", "B739": "KIAH", "C172": ""}
	for _, sample := range cases {
		want, ok := expected[sample.Equipment]
		if !ok {
			t.Fatal("unexpected aircraft type")
		}
		a := sample.Aircraft.Aircraft
		age := 0.0
		a.SeenPos = &age
		event := Event{Time: time.UnixMilli(sample.Aircraft.MS), Sample: Sample{Aircraft: a}}
		name := sample.Date + "-" + Identity(a.Hex) + ".json"
		for _, prefix := range []string{"lookback-traces/", "ground-hires-"} {
			t.Run(sample.Equipment+"/"+prefix, func(t *testing.T) {
				data, err := os.ReadFile(filepath.Join(root, prefix+name))
				if err != nil {
					t.Fatal(err)
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Write(data)
				}))
				defer server.Close()
				client := NewClient()
				client.HistoryBase = server.URL
				got, err := client.TrackOrigin(context.Background(), "fixture", event, func() error { return nil })
				if err != nil || got != want {
					t.Fatalf("got %q (%v), expected %q", got, err, want)
				}
			})
		}
	}
}
