package observer

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Snapshot struct {
	ServerEpoch  string     `json:"server_epoch"`
	DBs          []Reading  `json:"databases"`
	Stale        bool       `json:"stale"`
	Metrics      Metrics    `json:"metrics"`
	Events       []Event    `json:"events"`
	Archives     []Archive  `json:"archives"`
	ArchiveStale bool       `json:"archive_stale"`
	HerdrOK      bool       `json:"herdr_ok"`
	Terminals    []Terminal `json:"terminals"`
}

const (
	ringSize     = 500
	clientBuffer = 64
)

type frame struct {
	id, kind string
	data     []byte
}

type stream struct {
	mu         sync.Mutex
	epoch      string
	seq        uint64
	first      uint64
	generation string
	ring       [ringSize]frame
	current    frame
	clients    map[chan frame]bool
}

func newStream() *stream {
	return &stream{epoch: rand.Text(), clients: make(map[chan frame]bool)}
}

func (s *stream) publish(snapshot Snapshot) error {
	snapshot.ServerEpoch = s.epoch
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	gens := make([]string, len(snapshot.DBs))
	for i, db := range snapshot.DBs {
		gens[i] = db.Gen
	}
	gen := strings.Join(gens, ",")
	s.mu.Lock()
	defer s.mu.Unlock()
	if bytes.Equal(s.current.data, data) {
		return nil
	}
	s.seq++
	id := s.epoch + ":" + strconv.FormatUint(s.seq, 10)
	s.current = frame{id, "resnapshot", data}
	// Store lightweight invalidations, not 500 copies of large telemetry
	// payloads. Replaying one or more invalidations refetches /api/snapshot.
	event := frame{id, "update", []byte(`{}`)}
	// No valid replay crosses a generation boundary. The full snapshot
	// is needed only by current clients and those resetting their cursor.
	s.ring[s.seq%ringSize] = event
	if s.seq == 1 || s.generation != gen {
		s.generation = gen
		s.first = s.seq
		event = s.current
	}
	for ch := range s.clients {
		select {
		case ch <- event:
		default:
			delete(s.clients, ch)
			close(ch)
		}
	}
	return nil
}

func (s *stream) snapshot() []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current.data
}

func (s *stream) subscribe(last string) ([]frame, chan frame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ch := make(chan frame, clientBuffer)
	s.clients[ch] = true
	epoch, number, ok := strings.Cut(last, ":")
	seq, err := strconv.ParseUint(number, 10, 64)
	if !ok || epoch != s.epoch || err != nil || seq < s.first || seq > s.seq || s.seq-seq >= ringSize {
		return []frame{s.current}, ch
	}
	replay := make([]frame, 0, s.seq-seq)
	for i := seq + 1; i <= s.seq; i++ {
		replay = append(replay, s.ring[i%ringSize])
	}
	return replay, ch
}

func (s *stream) unsubscribe(ch chan frame) {
	s.mu.Lock()
	delete(s.clients, ch)
	s.mu.Unlock()
}

func (s *stream) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	control := http.NewResponseController(w)
	write := func(data string) bool {
		_ = control.SetWriteDeadline(time.Now().Add(5 * time.Second))
		_, err := fmt.Fprint(w, data)
		if err == nil {
			err = control.Flush()
		}
		_ = control.SetWriteDeadline(time.Time{})
		return err == nil
	}
	send := func(f frame) bool {
		return write(fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", f.id, f.kind, f.data))
	}
	replay, ch := s.subscribe(r.Header.Get("Last-Event-ID"))
	defer s.unsubscribe(ch)
	// Include retry up front so a client that stalls in Write also reconnects.
	if !write("retry: 1500\n\n") {
		return
	}
	for _, f := range replay {
		if !send(f) {
			return
		}
	}
	heart := time.NewTicker(12 * time.Second)
	defer heart.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heart.C:
			if !write(": keepalive\n\n") {
				return
			}
		case f, ok := <-ch:
			if !ok {
				write("retry: 1500\nevent: reconnect\ndata: {}\n\n")
				return
			}
			if !send(f) {
				return
			}
		}
	}
}

// Sample owns all database connections. Herdr refreshes independently so a
// slow/missing terminal broker cannot delay a database poll or SSE reconnect.
func (s *Server) Sample(ctx context.Context, readers *Readers) {
	type listing struct {
		list []Terminal
		ok   bool
		at   time.Time
	}
	var workers sync.WaitGroup
	defer workers.Wait()
	listings := make(chan listing)
	workers.Go(func() {
		ticker := time.NewTicker(4 * time.Second)
		defer ticker.Stop()
		for {
			start := s.herdr.now()
			list, ok := s.herdr.List(ctx)
			select {
			case <-ctx.Done():
				return
			case listings <- listing{list, ok, start}:
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	// Large archive walks should not block a database tick or extend the
	// lifetime of a cached terminal listing. Run only one walk at a time.
	refreshed := make(chan error)
	workers.Go(func() {
		refresh := time.NewTicker(30 * time.Second)
		defer refresh.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-refresh.C:
				err := s.catalog.Refresh()
				select {
				case <-ctx.Done():
					return
				case refreshed <- err:
				}
			}
		}
	})
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	var archiveStale bool
	var state listing
	for {
		dbs := readers.Tick()
		a := s.catalog.List()
		metrics, events := summarize(dbs, a, time.Now())
		snap := Snapshot{DBs: dbs, Metrics: metrics, Events: events, Archives: a, ArchiveStale: archiveStale, Terminals: []Terminal{}}
		if age := s.herdr.now().Sub(state.at); state.ok && age >= 0 && age < 10*time.Second {
			snap.HerdrOK = true
			snap.Terminals = state.list
		}
		for _, d := range dbs {
			snap.Stale = snap.Stale || d.Stale
		}
		if err := s.stream.publish(snap); err != nil {
			snap.Stale = true
			snap.Events = []Event{}
			snap.Metrics = Metrics{Owner: "unknown / manual"}
			_ = s.stream.publish(snap)
		}
		select {
		case <-ctx.Done():
			return
		case state = <-listings:
		case <-s.herdrFailed:
			state.ok = false
		case err := <-refreshed:
			archiveStale = err != nil
		case <-tick.C:
		}
	}
}
