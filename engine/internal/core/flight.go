package core

import (
	"strings"
	"time"
)

type Flight struct {
	Title, Route, Aircraft, Position, Full, Time string
	AircraftId, EncounterId, InferredOrigin      string
	Callsign, Registration                       string
	FromTrack                                    bool               `json:",omitempty"`
	ReportedOrigin                               *ReportedDeparture `json:",omitempty"`
}

func FormatFlight(e Event) *Flight {
	l := strings.Split(e.Lines(), "\n")
	id := Identity(e.Sample.Hex)
	return &Flight{Title: e.Title(), Route: l[0], Aircraft: l[1], Position: l[2], Full: e.Full(),
		Time: e.Time.UTC().Format(time.RFC3339), AircraftId: id, EncounterId: id + ":" + e.Time.UTC().Format(time.RFC3339Nano),
		InferredOrigin: e.Sample.InferredOrigin, Callsign: Clean(e.Sample.Flight), Registration: Clean(e.Sample.Reg), FromTrack: e.FromTrack}
}
