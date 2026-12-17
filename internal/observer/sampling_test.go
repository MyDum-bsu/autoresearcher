package observer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"autoresearcher/internal/observer/testdata/testdb"
)

// Stall the very first flush so the sampler can fill the bounded queue. A
// broken network socket may not receive the final record, hence retry first.
type blockedStream struct {
	*httptest.ResponseRecorder
	once    sync.Once
	ready   chan struct{}
	release chan struct{}
}

func (w *blockedStream) Flush() {
	w.once.Do(func() { close(w.ready); <-w.release })
	w.ResponseRecorder.Flush()
}

func TestSlowReaderReconnectDirective(t *testing.T) {
	s := newStream()
	publish(t, s, "1:1", 0)
	w := &blockedStream{ResponseRecorder: httptest.NewRecorder(), ready: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.serve(w, httptest.NewRequestWithContext(ctx, "GET", "/api/events", nil))
	}()
	select {
	case <-w.ready:
	case <-ctx.Done():
		close(w.release)
		t.Fatal("stream did not flush")
	}
	for i := 1; i <= clientBuffer+1; i++ {
		publish(t, s, "1:1", i)
	}
	close(w.release)
	select {
	case <-done:
	case <-ctx.Done():
		t.Fatal("subscriber was not dropped")
	}
	body := w.Body.String()
	if !strings.HasPrefix(body, "retry: 1500\n\n") || !strings.HasSuffix(body, "event: reconnect\ndata: {}\n\n") {
		t.Fatal("missing retry or reconnect directive")
	}
}

func TestSampleExpiresStalledHerdrAndJoinsPoller(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c, err := OpenCatalog("", "", "")
		must(t, err)
		defer c.Close()
		s := fixtureServer(t, c)
		cwd := filepath.Join(s.herdr.home, "projects/autoresearcher")
		must(t, os.MkdirAll(cwd, 0700))
		// Double the listing clock so both timestamps must use the injected clock.
		start := time.Now()
		s.herdr.now = func() time.Time { return start.Add(2 * time.Since(start)) }
		first := true
		stopped := make(chan struct{})
		s.herdr.run = func(ctx context.Context, _ ...string) ([]byte, error) {
			if first {
				first = false
				return []byte(fmt.Sprintf(`{"terminals":[{"address":"t1","cwd":%q,"state":"live"}]}`, cwd)), nil
			}
			<-ctx.Done()
			time.Sleep(time.Millisecond)
			close(stopped)
			return nil, ctx.Err()
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan struct{})
		go func() { defer close(done); s.Sample(ctx, &Readers{}) }()
		check := func(ok bool, n int) {
			t.Helper()
			synctest.Wait()
			var snap Snapshot
			must(t, json.Unmarshal(s.stream.snapshot(), &snap))
			if snap.HerdrOK != ok || len(snap.Terminals) != n {
				t.Fatalf("age %s: herdr_ok=%t terminals=%d", s.herdr.now().Sub(start), snap.HerdrOK, len(snap.Terminals))
			}
		}
		check(true, 1)
		time.Sleep(4 * time.Second)
		check(true, 1)
		time.Sleep(time.Second)
		check(false, 0)
		cancel()
		<-done
		select {
		case <-stopped:
		default:
			t.Fatal("sampler returned before Herdr stopped")
		}
	})
}

func TestSamplePublishesCommittedChangesAndBrokerFailure(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "one.db"))
	w.Exec(t, "PRAGMA journal_mode=WAL;"+legacySchema+legacyTwo)
	readers := reader(t, dir, "one.db")
	c, err := OpenCatalog("", "", "")
	must(t, err)
	defer c.Close()
	s := fixtureServer(t, c)
	cwd := filepath.Join(s.herdr.home, "projects/autoresearcher")
	must(t, os.MkdirAll(cwd, 0700))
	s.herdr.run = func(_ context.Context, args ...string) ([]byte, error) {
		if args[0] == "read" {
			return nil, errUnavailable
		}
		return []byte(fmt.Sprintf(`{"terminals":[{"address":"t99","cwd":%q,"state":"live"}]}`, cwd)), nil
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.Sample(ctx, readers) }()
	defer func() { cancel(); <-done }()
	await := func(ready func(Snapshot) bool) {
		t.Helper()
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			raw := s.stream.snapshot()
			var snap Snapshot
			must(t, json.Unmarshal(raw, &snap))
			if strings.Contains(string(raw), "uncommitted") {
				t.Fatal("dirty data in SSE")
			}
			if ready(snap) {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("sampler did not publish expected state")
	}
	await(func(s Snapshot) bool { return s.HerdrOK && len(s.Terminals) == 1 && s.Metrics.Legacy == 2 })
	w.Exec(t, "BEGIN IMMEDIATE; INSERT INTO lemma_events(notes) VALUES('uncommitted');")
	if res := request(t, s, "/api/herdr/t99/tail"); res.Code != 503 {
		t.Fatal("read error not closed")
	}
	await(func(s Snapshot) bool { return !s.HerdrOK && len(s.Terminals) == 0 && s.Metrics.Events == 2 && !s.Stale })
	w.Exec(t, "UPDATE lemma_events SET notes='COMPILE_ERROR' WHERE notes='uncommitted';COMMIT;")
	await(func(s Snapshot) bool {
		return !s.Stale && s.Metrics.Events == 3 && s.Metrics.Errors == 1 && s.Metrics.Verified == 0
	})
}
