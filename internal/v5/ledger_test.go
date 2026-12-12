package v5

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func frozenLedger(t *testing.T, state string) *ledger {
	t.Helper()
	f, _ := conformanceFixture(t, `{"kind":"discrete","half_size":4,"bound":2}`)
	s, err := openLedger(state, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.record("FROZEN", "", f); err != nil {
		s.close()
		t.Fatal(err)
	}
	return s
}

func TestLedgerRejectsGenesisReset(t *testing.T) {
	for _, damage := range []string{"missing", "zero", "copied marker"} {
		t.Run(damage, func(t *testing.T) {
			state := filepath.Join(t.TempDir(), "state")
			s := frozenLedger(t, state)
			trusted := s.head
			s.close()
			head := filepath.Join(state, "HEAD")
			if err := os.Remove(head); err != nil {
				t.Fatal(err)
			}
			if damage != "missing" {
				if err := os.WriteFile(head, []byte(emptyHead), 0400); err != nil {
					t.Fatal(err)
				}
			}
			if damage == "copied marker" {
				if err := os.WriteFile(filepath.Join(state, initializing), []byte(emptyHead), 0400); err != nil {
					t.Fatal(err)
				}
			}
			for _, expected := range []string{trusted, ""} {
				if reopened, err := openLedger(state, expected, true); err == nil {
					reopened.close()
					t.Fatal("populated journal reopened for a second genesis")
				}
			}
			raw, err := os.ReadFile(head)
			if damage == "missing" {
				if !errors.Is(err, os.ErrNotExist) {
					t.Fatal("recreated missing HEAD")
				}
			} else if err != nil || string(raw) != emptyHead {
				t.Fatal("overwrote ambiguous HEAD")
			}
		})
	}
}

func TestLedgerSyncFailureStopsWrites(t *testing.T) {
	state := filepath.Join(t.TempDir(), "state")
	s := frozenLedger(t, state)
	before := s.head
	after := func() string {
		defer s.close()
		// Prestage both immutable objects so the next directory sync is
		// precisely the one following a successful HEAD rename.
		now := time.Now().UTC()
		s.now = func() time.Time { return now }
		object, err := s.put("calibration")
		if err != nil {
			t.Fatal(err)
		}
		want, err := s.put(Event{
			Sequence: 2, Previous: before, UTC: now.Format(time.RFC3339Nano),
			Kind: "CALIBRATED", Pin: s.current, Object: object,
		})
		if err != nil {
			t.Fatal(err)
		}
		// Linux cannot fsync a pipe. Retain the actual locked descriptor
		// throughout and restore working I/O before the fallback attempt.
		reader, writer, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer reader.Close()
		defer writer.Close()
		dir := s.lock
		s.lock = reader
		_, failed := s.record("CALIBRATED", "", "calibration")
		s.lock = dir
		if failed == nil || s.head != "" || s.current != "" {
			t.Fatal("reported a trusted checkpoint after an uncertain sync")
		}
		checkHead := func() {
			t.Helper()
			if raw, err := s.read("HEAD", 64); err != nil || string(raw) != want {
				t.Fatalf("expected the renamed head %s, got %q: %v", want, raw, err)
			}
		}
		checkHead()
		if _, err := s.hold("attempt", Result{}, "HOLD_SCREEN"); !errors.Is(err, failed) {
			t.Fatalf("fallback did not preserve the original write failure: %v", err)
		}
		if err := s.install("HEAD", []byte(before)); !errors.Is(err, failed) {
			t.Fatalf("accepted a new checkpoint before reopening: %v", err)
		}
		checkHead()
		return want
	}()
	if stale, err := openLedger(state, before, false); err == nil {
		stale.close()
		t.Fatal("reopened on the stale checkpoint")
	}
	reopened, err := openLedger(state, after, false)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.close()
	if len(reopened.events) != 2 || reopened.events[1].Kind != "CALIBRATED" {
		t.Fatal("lost the renamed event")
	}
	if _, err := reopened.record("SEARCHING", "next", intent{Nonce: "recovered"}); err != nil {
		t.Fatal(err)
	}
}
