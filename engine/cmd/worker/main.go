package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"overhead/internal/core"
	"strings"
	"time"
)

type flight = core.Flight

type message struct {
	Kind   string
	Status string
	Event  *flight
}
type command struct {
	Ack    string
	Lookup *departureRequest
}

func format(e core.Event) *flight { return core.FormatFlight(e) }

// Presence and unsent/unacknowledged events are committed together, before delivery.
// The UI acknowledges only after saving history. Replays use the same ID.
type journal struct {
	core.TrackerState
	Pending         []core.Event
	RetryUntil      time.Time
	RetryProvider   string
	Budgets         map[string]core.Budget
	Cooldowns       map[string]time.Time
	HistoryRequests []time.Time `json:",omitempty"`
}

const journalFile = "presence-v1.json"
const maxPending = 2000

func (j *journal) ack(id string) bool {
	for i, e := range j.Pending {
		if format(e).EncounterId == id {
			j.Pending = append(j.Pending[:i], j.Pending[i+1:]...)
			return true
		}
	}
	return false
}
func (j *journal) configure(c core.Config) {
	j.Tracker = j.TrackerState.For(c)
	j.Version = 2
	j.Lat = c.Lat
	j.Lon = c.Lon
}
func (j *journal) capture(c core.Config, s core.Snapshot) int {
	found := j.Tracker.Detect(c, s.Aircraft, s.At)
	for _, a := range found {
		j.Pending = append(j.Pending, core.Event{Time: s.At, Sample: a})
	}
	return len(found)
}
func main() {
	enc := json.NewEncoder(os.Stdout)
	if len(os.Args) == 2 {
		switch os.Args[1] {
		case "--defaults":
			if err := enc.Encode(core.Defaults()); err != nil {
				os.Exit(1)
			}
			return
		case "--check-settings":
			if err := checkSettings(os.Stdin); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		}
	}
	emit := func(m message) error { return enc.Encode(m) }
	fatal := func(s string) { _ = emit(message{Kind: "fatal", Status: s}) }
	if len(os.Args) > 1 && os.Args[1] == "--history" {
		var h []core.Event
		if err := core.Load("history.json", &h); err != nil {
			fmt.Fprintln(os.Stderr, "History import failed:", err)
			os.Exit(1)
		}
		for _, e := range h {
			if emit(message{Kind: "event", Event: format(e)}) != nil {
				return
			}
		}
		return
	}
	c := core.Defaults()
	if err := core.Load("settings.json", &c); err != nil {
		fatal(err.Error())
		return
	}
	if c.EncryptedAPIKey != "" {
		if c.APIKey != "" {
			fatal("Conflicting stored credentials; review settings.")
			return
		}
		key, err := unprotectKey(c.EncryptedAPIKey, c.Provider)
		if err != nil {
			fatal("Could not unlock the saved API key for this user.")
			return
		}
		c.APIKey = key
	}
	if c.LookupDepartures && c.Provider != core.HistoryProvider && c.EncryptedHistoryKey != "" {
		key, err := unprotectKey(c.EncryptedHistoryKey, core.HistoryProvider)
		if err != nil {
			fatal("Could not unlock the saved flight history key for this user.")
			return
		}

		c.HistoryKey = key
	}
	if err := c.Validate(); err != nil {
		fatal(err.Error())
		return
	}
	if !c.Configured || !c.Enabled {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	commands := make(chan command, 256)
	go readCommands(ctx, os.Stdin, commands, cancel)
	var j journal
	if err := core.Load(journalFile, &j); err != nil && !errors.Is(err, os.ErrNotExist) {
		fatal("Encounter state could not be read; monitoring stopped to avoid losing pending alerts. Check saved data: " + err.Error())
		return
	}
	if j.Version != 0 && j.Version != 1 && j.Version != 2 {
		fatal("Unsupported encounter state version; restore a compatible backup.")
		return
	}
	for _, e := range j.Pending {
		if core.Identity(e.Sample.Hex) == "" || e.Time.IsZero() {
			fatal("Invalid pending encounter; restore a compatible backup.")
			return
		}
	}
	j.configure(c)
	monitor(ctx, c, core.NewClient(), &j, commands, emit, func(j *journal) error { return core.Save(journalFile, j) })
}

// Validate an editor draft without opening a keyring, polling or touching the journal.
// The runtime independently unlocks and validates the real credentials before use.
func checkSettings(r io.Reader) error {
	const limit = 1 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	defaults := core.Defaults()
	c := &defaults
	if err != nil || len(data) > limit || json.Unmarshal(data, &c) != nil || c == nil {
		return errors.New("invalid settings JSON")
	}
	if c.EncryptedAPIKey != "" {
		c.APIKey = "present"
	}
	if c.EncryptedHistoryKey != "" {
		c.HistoryKey = "present"
	}
	return c.Validate()
}

func readCommands(ctx context.Context, r io.Reader, commands chan<- command, cancel context.CancelFunc) {
	defer cancel()
	s := bufio.NewScanner(r)
	for s.Scan() {
		var c command
		if json.Unmarshal(s.Bytes(), &c) == nil && (c.Ack != "" || c.Lookup != nil) {
			select {
			case commands <- c:
			case <-ctx.Done():
				return
			}
		}
	}
}
func maxTime(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}
func monitor(ctx context.Context, c core.Config, client *core.Client, j *journal, commands <-chan command, emit func(message) error, save func(*journal) error) {
	delay := core.BaseInterval(c)
	if j.Budgets == nil {
		j.Budgets = map[string]core.Budget{}
	}
	if j.Cooldowns == nil {
		j.Cooldowns = map[string]time.Time{}
	}
	budget := j.Budgets[c.Provider]
	next := time.Now()
	if j.Cooldowns[c.Provider].After(next) {
		next = j.Cooldowns[c.Provider]
	}
	if j.RetryProvider == c.Provider && j.RetryUntil.After(next) {
		next = j.RetryUntil
	}
	lastSent := map[string]time.Time{}
	type cached struct {
		D  core.Detail
		At time.Time
	}
	cache := map[string]cached{}
	fail := 0
	dirty := true
	status := func(s string) bool { return emit(message{Kind: "status", Status: s}) == nil }
	var lookup *departureRequest
	accept := func(cmd command) {
		if cmd.Ack != "" {
			if j.ack(cmd.Ack) {
				dirty = true
			}
			delete(lastSent, cmd.Ack)
		} else if c.LookupDepartures && cmd.Lookup != nil {
			lookup = cmd.Lookup
		}
	}
	reserveHistory := func() error {
		err := j.reserveHistory(c, time.Now(), save)
		if c.Provider == core.HistoryProvider {
			budget = j.Budgets[c.Provider]
		}
		return err
	}
	historyFailure := func(err error) string {
		description := j.historyFailure(err, time.Now())
		next = maxTime(next, j.Cooldowns[c.Provider])
		dirty = save(j) != nil
		return description
	}
	if next.After(time.Now()) {
		if !status("Provider cooldown until " + next.Local().Format(time.RFC3339)) {
			return
		}
	}
	for ctx.Err() == nil {
		now := time.Now()
		// Acknowledge queued messages before polling/dispatch; do not mutate disk from another goroutine.
		drain := true
		for drain {
			select {
			case cmd := <-commands:
				accept(cmd)
			default:
				drain = false
			}
		}
		if !now.Before(next) && len(j.Pending) < maxPending {
			if ready := budget.Ready(c, now); ready.After(now) {
				next = ready
				if !status("Request budget: next check at " + next.Local().Format("15:04:05")) {
					return
				}
			}
		}
		if !now.Before(next) && len(j.Pending) < maxPending {
			// Reserve and persist before issuing the request, including failed attempts.
			if !budget.Reserve(c, now) {
				continue
			}
			j.Budgets[c.Provider] = budget
			if err := save(j); err != nil {
				if !status("Cannot save request budget; polling paused: " + err.Error()) {
					return
				}
				next = now.Add(5 * time.Second)
				continue
			}
			if ctx.Err() != nil {
				return
			}
			started := now
			var pollStatus string
			snap, err := client.Snapshot(ctx, c)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				j.Tracker.ClearObservations()
				fail++
				wait := core.RetryDelay(delay, fail, err)
				next = time.Now().Add(wait)
				j.RetryUntil = next
				j.RetryProvider = c.Provider
				j.Cooldowns[c.Provider] = next
				dirty = true
				pollStatus = fmt.Sprintf("Data unavailable: %v. Retrying in %s.", err, wait.Round(time.Second))
			}
			if err == nil {
				fail = 0
				j.RetryUntil = time.Time{}
				j.RetryProvider = ""
				delete(j.Cooldowns, c.Provider)
				next = started.Add(core.DesiredInterval(c, snap))
				next = maxTime(next, budget.Ready(c, time.Now()))
				dirty = true
				if !j.Tracker.LastSnapshot.IsZero() && !snap.At.After(j.Tracker.LastSnapshot) {
					pollStatus = "Waiting for a newer provider snapshot."
				} else {
					j.capture(c, snap)
					dirty = true
					n := 0
					ids := map[string]bool{}
					for _, a := range snap.Aircraft {
						if _, ok := core.Qualify(c, a); ok && !ids[core.Identity(a.Hex)] {
							ids[core.Identity(a.Hex)] = true
							n++
						}
					}
					pollStatus = fmt.Sprintf("%s | %d qualifying aircraft | %d returned | %s | next check ~%ds", c.Provider, n, len(snap.Aircraft), snap.At.Local().Format("15:04:05"), int(max(0, time.Until(next).Seconds())))
				}
			}
			// A broken stdout must not lose a captured encounter or Retry-After.
			if dirty {
				if err := save(j); err == nil {
					dirty = false
				}
			}
			if !dirty && pollStatus != "" && !status(pollStatus) {
				return
			}
		}
		if dirty {
			if err := save(j); err != nil {
				if !status("Cannot save encounter state; alerts queued until storage recovers: " + err.Error()) {
					return
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(5 * time.Second):
					continue
				}
			}
			dirty = false
		}
		// Enrichment is best effort: shared deadline for the entire batch, not per aircraft.
		// Persisted raw encounters survive an interrupted lookup. Older replays do not need network work.
		batchCtx, stop := context.WithTimeout(ctx, 4*time.Second)
		for i := range j.Pending {
			e := &j.Pending[i]
			id := format(*e).EncounterId
			if t, ok := lastSent[id]; ok && time.Since(t) < 30*time.Second {
				continue
			}
			if ctx.Err() != nil {
				stop()
				return
			}
			if c.LookupDepartures && !e.TrackRequested && !e.Sample.Estimated && e.Sample.InferredOrigin == "" &&
				time.Since(e.Time) < 2*time.Minute && time.Since(e.Time) >= -30*time.Second && batchCtx.Err() == nil {
				e.TrackRequested = true
				trackCtx, cancel := context.WithTimeout(batchCtx, 1500*time.Millisecond)
				origin, err := client.TrackOrigin(trackCtx, c.DepartureKey(), *e, reserveHistory)
				cancel()
				if err != nil {
					if !status(historyFailure(err)) {
						stop()
						return
					}
				} else if origin != "" {
					e.Sample.InferredOrigin = origin
					e.FromTrack = true
					dirty = true
				}
				if dirty {
					if err := save(j); err != nil {
						if !status("Could not save departure evidence. The encounter remains queued.") {
							stop()
							return
						}
						break
					}
					dirty = false
				}
			}
			if e.Detail.Route == nil && e.Detail.Model == nil && time.Since(e.Time) < 2*time.Minute && batchCtx.Err() == nil {
				key := core.Identity(e.Sample.Hex) + "/" + strings.ToUpper(strings.TrimSpace(e.Sample.Flight))
				v, ok := cache[key]
				if !ok || time.Since(v.At) > 30*time.Minute {
					d := client.Lookup(batchCtx, e.Sample.Aircraft)
					v = cached{d, time.Now()}
					if d.Route != nil || d.Model != nil {
						if len(cache) >= 2048 {
							clear(cache)
						}
						cache[key] = v
					}
				}
				e.Detail = v.D
			}
			if emit(message{Kind: "event", Event: format(*e)}) != nil {
				stop()
				return
			}
			lastSent[id] = time.Now()
		}
		stop()
		if lookup != nil && ctx.Err() == nil {
			reply, err := lookup.check(ctx, client, c.DepartureKey(), reserveHistory)
			lookup = nil
			if err != nil {
				reply.Status = historyFailure(err)
			}
			if emit(reply) != nil {
				return
			}
		}
		if len(j.Pending) >= maxPending {
			if !status("Monitoring paused: unacknowledged alert backlog; check history storage.") {
				return
			}
		}
		wait := min(5*time.Second, max(100*time.Millisecond, time.Until(next)))
		if len(j.Pending) >= maxPending {
			wait = 5 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case cmd := <-commands:
			accept(cmd)
		case <-time.After(wait):
		}
	}
}
