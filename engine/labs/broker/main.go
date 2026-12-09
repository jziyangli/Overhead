package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/golang/geo/s2"
	"overhead/internal/core"
)

var clientID = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,48}$`)

func send(w http.ResponseWriter, r reply) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if r.Retry > 0 {
		w.Header().Set("Retry-After", strconv.FormatInt((r.Retry+999)/1000, 10))
	}
	w.WriteHeader(r.Code)
	if err := json.NewEncoder(w).Encode(struct {
		Simulation bool `json:"simulation"`
		reply
	}{true, r}); err != nil {
		log.Print("lab response interrupted")
	}
}
func (b *broker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/v1/observations" && r.URL.Path != "/v1/wait" {
		send(w, state(404, "not_found", 0))
		return
	}
	id := r.Header.Get("X-Lab-Client")
	if !clientID.MatchString(id) {
		send(w, state(400, "invalid_lab_client", 0))
		return
	}
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	default:
		send(w, state(503, "replica_busy", 1000))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	out, err := b.ingress(ctx, id)
	if err == nil && out.Code == 0 {
		switch {
		case r.URL.Path == "/v1/observations" && r.Method == "POST":
			r.Body = http.MaxBytesReader(w, r.Body, 2048)
			d := json.NewDecoder(r.Body)
			d.DisallowUnknownFields()
			var q request
			if d.Decode(&q) != nil || d.Decode(&struct{}{}) != io.EOF {
				out = state(400, "invalid_json", 0)
			} else {
				out, err = b.observe(ctx, id, q)
			}
		case r.URL.Path == "/v1/wait" && r.Method == "DELETE":
			t, e := strconv.ParseInt(r.URL.Query().Get("ticket"), 10, 64)
			if e != nil || t < 1 {
				out = state(400, "invalid_ticket", 0)
			} else {
				out, err = b.cancel(ctx, id, t)
			}
		default:
			allow := "POST"
			if r.URL.Path == "/v1/wait" {
				allow = "DELETE"
			}
			w.Header().Set("Allow", allow)
			out = state(405, "method_not_allowed", 0)
		}
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			return
		}
		if errors.Is(err, context.DeadlineExceeded) {
			send(w, state(503, "request_timeout", 1000))
			return
		}
		log.Printf("offline broker storage/encoding failure: %v", err)
		out = state(503, "storage_unavailable", 1000)
	}
	send(w, out)
}

func demoCell() s2.CellID {
	return s2.CellIDFromLatLng(s2.LatLngFromDegrees(47.6062, -122.3321)).Parent(9)
}
func synthetic(_ context.Context, c circle) (core.Snapshot, error) {
	lat, lon, zero := 47.6062, -122.3321, 0.
	s := core.Snapshot{At: time.Now().UTC(), Aircraft: []core.Aircraft{}}
	if core.Distance(c.Lat, c.Lon, lat, lon) <= c.Miles {
		s.Aircraft = append(s.Aircraft, core.Aircraft{Hex: "abc001", Flight: "LAB001", Desc: "Simulated aircraft", Lat: &lat, Lon: &lon, Baro: json.RawMessage("8100"), SeenPos: &zero})
	}
	return s, nil
}
func run() error {
	l := limits{}
	port := flag.Int("port", 8185, "loopback HTTP port (0 selects an available port)")
	db := flag.String("db", "", "required path to a disposable SQLite lab database")
	flag.IntVar(&l.API, "api-per-minute", 120, "accepted observation requests per rolling minute")
	flag.IntVar(&l.PerClient, "client-per-minute", 8, "accepted observations per client per rolling minute")
	flag.IntVar(&l.Provider, "provider-per-minute", 24, "synthetic upstream attempts per rolling minute")
	flag.IntVar(&l.Monthly, "provider-per-month", 240000, "synthetic live attempt ceiling per UTC month")
	flag.IntVar(&l.Queue, "queue-size", 128, "maximum waiting clients")
	flag.Parse()
	if *db == "" {
		return fmt.Errorf("specify -db with a disposable lab database path")
	}
	b, err := openBroker(*db, l, time.Now, synthetic)
	if err != nil {
		return err
	}
	defer b.db.Close()
	ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		return err
	}
	log.Printf("SIMULATION ONLY: http://%s/v1/observations; demo cellToken=%s", ln.Addr(), demoCell().ToToken())
	s := http.Server{Handler: b, ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second, WriteTimeout: 12 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	return s.Serve(ln)
}
func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
