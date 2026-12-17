package observer

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func publish(t *testing.T, s *stream, gen string, n int) {
	t.Helper()
	must(t, s.publish(Snapshot{DBs: []Reading{{Gen: gen}}, Metrics: Metrics{Events: n}}))
}

func TestSSEReplayEpochRotationAndBounds(t *testing.T) {
	s := newStream()
	publish(t, s, "1:1", 0)
	id := s.current.id
	if s.epoch == newStream().epoch {
		t.Fatal("epoch reused")
	}
	expect := func(last string, kinds ...string) {
		t.Helper()
		frames, ch := s.subscribe(last)
		defer s.unsubscribe(ch)
		if cap(ch) != 64 || len(frames) != len(kinds) {
			t.Fatalf("last=%q frames=%d want=%v", last, len(frames), kinds)
		}
		for i, f := range frames {
			if f.kind != kinds[i] || !strings.HasPrefix(f.id, s.epoch+":") || !json.Valid(f.data) {
				t.Fatalf("invalid frame %+v", f)
			}
			if f.kind == "resnapshot" && !bytes.Equal(f.data, s.snapshot()) {
				t.Fatal("partial resnapshot")
			}
		}
	}
	expect("", "resnapshot")
	expect("old:1", "resnapshot")
	expect("wrong", "resnapshot")
	expect(id)
	publish(t, s, "1:1", 1)
	publish(t, s, "1:1", 2)
	expect(id, "update", "update")
	previous := s.current.id
	publish(t, s, "2:2", 2)
	expect(previous, "resnapshot")
	expect(s.epoch+":999", "resnapshot")
	rotated := s.current.id
	_, ch := s.subscribe(rotated)
	for n := 3; n < 503; n++ {
		publish(t, s, "2:2", n)
	}
	expect(rotated, "resnapshot")
	if len(s.clients) != 0 {
		t.Fatal("slow subscriber not dropped")
	}
	count := 0
	for range ch {
		count++
	}
	if count != 64 {
		t.Fatalf("buffer size %d", count)
	}
}

func TestSSELastEventIDOverHTTP(t *testing.T) {
	s := fixtureServer(t, nil)
	publish(t, s.stream, "3:101", 7)
	before := s.stream.current.id
	publish(t, s.stream, "3:102", 8)
	web := httptest.NewServer(s)
	defer web.Close()
	replay := func(last string) string {
		t.Helper()
		req, err := http.NewRequest("GET", web.URL+"/api/events", nil)
		must(t, err)
		req.Header.Set("Last-Event-ID", last)
		req.Header.Set("Authorization", "Bearer test-token")
		client := http.Client{Timeout: 2 * time.Second}
		resp, err := client.Do(req)
		must(t, err)
		if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
			t.Fatal(resp.Status)
		}
		r := bufio.NewReader(resp.Body)
		var data string
		for i := 0; i < 5; i++ {
			line, err := r.ReadString('\n')
			must(t, err)
			data += line
		}
		resp.Body.Close()
		return data
	}
	for _, last := range []string{before, "not-this-process:3", s.stream.epoch + ":0"} {
		data := replay(last)
		for _, want := range []string{"retry: 1500", "event: resnapshot", fmt.Sprintf("id: %s:3", s.stream.epoch), `"db_gen":"3:102"`, `"events":8`} {
			if !strings.Contains(data, want) {
				t.Fatalf("missing %q in %s", want, data)
			}
		}
	}
	cursor := s.stream.current.id
	publish(t, s.stream, "3:102", 9)
	if data := replay(cursor); data != "retry: 1500\n\nid: "+s.stream.current.id+"\nevent: update\ndata: {}\n" {
		t.Fatalf("incremental replay: %q", data)
	}
}
