package main

import (
	"encoding/json"
	"overhead/internal/core"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestFlightMessageUTF8AndIdentity(t *testing.T) {
	e := core.Event{Time: time.Date(2026, 11, 29, 7, 52, 0, 0, time.UTC), Sample: core.Sample{Aircraft: core.Aircraft{Hex: "ABC123", Flight: "DAL881", Desc: "Boeing 737-900", Reg: "N123XX"}}, Detail: core.Detail{Route: &core.Route{IATA: "DL881", Origin: core.Airport{IATA: "LAX"}, Destination: core.Airport{IATA: "CVG"}}}}
	f := format(e)
	payload, err := json.Marshal(message{Kind: "event", Event: f})
	if err != nil || !utf8.Valid(payload) || !strings.Contains(string(payload), "LAX → CVG") || !strings.Contains(string(payload), " · ") {
		t.Fatalf("invalid payload: %s %v", payload, err)
	}
	if f.AircraftId != "abc123" || f.EncounterId != format(e).EncounterId {
		t.Fatal("unstable identity")
	}
	e.Time = e.Time.Add(time.Minute)
	if f.EncounterId == format(e).EncounterId {
		t.Fatal("distinct encounters share identity")
	}
}
