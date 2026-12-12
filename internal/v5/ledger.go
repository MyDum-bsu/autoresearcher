package v5

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"autoresearcher/internal/v5/oracle"
)

var hashRE = regexp.MustCompile(`^[0-9a-f]{64}$`)
var emptyHead = strings.Repeat("0", 64)

const initializing = ".initializing"

// A journal event names its immutable payload and the previous event by
// SHA-256. HEAD is the sole mutable commitment in the private controller store.
// A caller can additionally require its own independently retained checkpoint.
type Event struct {
	Sequence int    `json:"sequence"`
	Previous string `json:"previous_sha256,omitempty"`
	UTC      string `json:"utc"`
	Kind     string `json:"kind"`
	Pin      string `json:"pin_sha256"`
	RunID    string `json:"run_id,omitempty"`
	Object   string `json:"object_sha256"`
}

type ledger struct {
	root     *os.Root
	lock     *os.File
	head     string
	events   []Event
	current  string
	now      func() time.Time
	writeErr error
}

// Keep the object namespace flat. Every pathname inside the store is either
// constant, an internally generated temporary name or a checked content digest.
func openLedger(path, expected string, create bool) (*ledger, error) {
	abs, err := filepath.Abs(path)
	if err != nil || path == "" {
		return nil, errors.New("missing state directory")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(cwd, abs)
	if err != nil || !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, errors.New("private state must be outside the checkout")
	}
	parent := filepath.Dir(abs)
	if real, err := filepath.EvalSymlinks(parent); err != nil || real != parent {
		return nil, errors.New("state parent directory must exist without symbolic links")
	}
	if create {
		if err := os.Mkdir(abs, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, fmt.Errorf("create private state: %w", err)
		}
	}
	if real, err := filepath.EvalSymlinks(abs); err != nil || real != abs {
		return nil, errors.New("state directory must exist without symbolic links")
	}
	dir, err := os.OpenRoot(abs)
	if err != nil {
		return nil, err
	}
	s := &ledger{root: dir, now: time.Now}
	if err = s.load(expected, create); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *ledger) close() {
	if s.lock != nil {
		s.lock.Close()
	}
	s.root.Close()
}

func (s *ledger) load(expected string, create bool) error {
	dir, err := s.root.Open(".")
	if err != nil {
		return err
	}
	s.lock = dir
	fi, err := dir.Stat()
	if err != nil || fi.Mode().Perm()&0077 != 0 || fi.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		return errors.New("state must be private to the controller (mode 0700)")
	}
	if err := syscall.Flock(int(dir.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.New("state is locked by another controller")
	}
	raw, err := s.read("HEAD", 64)
	if errors.Is(err, os.ErrNotExist) && create && expected == "" {
		// Never reinterpret an existing ledger with a deleted HEAD as empty.
		if _, err := dir.Readdirnames(1); err == io.EOF {
			if err := s.install("HEAD", []byte(emptyHead)); err != nil {
				return err
			}
			// Only this original inode may authorize recovery of a first
			// freeze interrupted after staging unreferenced objects.
			if err := s.root.Link("HEAD", initializing); err != nil {
				return err
			}
			return dir.Sync()
		}
	}
	if err != nil {
		return fmt.Errorf("read ledger checkpoint: %w", err)
	}
	s.head = string(raw)
	if expected != "" && s.head != expected {
		return errors.New("ledger checkpoint mismatch")
	}
	if s.head == emptyHead && create && expected == "" {
		head, err := s.root.Lstat("HEAD")
		if err != nil {
			return err
		}
		marker, err := s.root.Lstat(initializing)
		if err != nil || !os.SameFile(head, marker) {
			return errors.New("ambiguous empty ledger checkpoint")
		}
		s.head = ""
		return nil
	}
	// Verify all links and all referenced objects, even on an offline hold.
	for hash := s.head; ; {
		var event Event
		if err := s.get(hash, &event); err != nil {
			return fmt.Errorf("read event: %w", err)
		}
		if event.Sequence < 1 || !hashRE.MatchString(event.Pin) ||
			(len(s.events) > 0 && event.Sequence != s.events[len(s.events)-1].Sequence-1) {
			return errors.New("invalid event chain")
		}
		if _, err := s.bytes(event.Object); err != nil {
			return fmt.Errorf("event %d: %w", event.Sequence, err)
		}
		s.events = append(s.events, event)
		if event.Sequence == 1 {
			if event.Previous != "" {
				return errors.New("genesis has a predecessor")
			}
			break
		}
		hash = event.Previous
	}
	slices.Reverse(s.events)
	for _, event := range s.events {
		if event.Kind == "FROZEN" {
			if event.Pin != event.Object {
				return errors.New("inconsistent freeze event")
			}
			var f frozen
			if err := s.get(event.Pin, &f); err != nil || f.Parent != s.current {
				return errors.New("invalid problem lineage")
			}
			s.current = event.Pin
		}
		if event.Pin != s.current {
			return errors.New("event on superseded problem")
		}
	}
	return nil
}

func (s *ledger) read(name string, limit int64) ([]byte, error) {
	f, err := s.root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readBounded(f, limit)
}

func readBounded(f *os.File, limit int64) ([]byte, error) {
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("expected bounded regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || int64(len(data)) > limit {
		return nil, errors.New("read failed or input limit exceeded")
	}
	return data, nil
}

func readInput(path string) ([]byte, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if real, err := filepath.EvalSymlinks(abs); err != nil || real != abs {
		return nil, errors.New("input must exist without symbolic links")
	}
	file, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	return readBounded(file, 1<<20)
}

func (s *ledger) bytes(hash string) ([]byte, error) {
	if !hashRE.MatchString(hash) {
		return nil, errors.New("invalid SHA-256")
	}
	raw, err := s.read(hash+".json", 8<<20)
	if err != nil || oracle.SHA(raw) != hash {
		return nil, fmt.Errorf("missing or corrupt object %s", hash)
	}
	return raw, nil
}

func (s *ledger) get(hash string, out any) error {
	raw, err := s.bytes(hash)
	if err != nil {
		return err
	}
	return oracle.Decode(raw, out)
}

// A rename can succeed even when the subsequent directory sync fails. No
// fallback event may extend the previous in-memory head after such a failure.
func (s *ledger) stopWrites(err error) error {
	s.writeErr = fmt.Errorf("uncertain ledger update, reopen before writing: %w", err)
	s.head, s.current = "", ""
	return s.writeErr
}

// Durable before reachability. A crash before the atomic HEAD rename may
// strand an unreferenced object but cannot replace a published observation.
func (s *ledger) install(name string, data []byte) error {
	if s.writeErr != nil {
		return s.writeErr
	}
	const tmp = ".pending"
	if err := s.root.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0400)
	if err != nil {
		return err
	}
	defer func() {
		if s.writeErr == nil {
			s.root.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return s.stopWrites(err)
	}
	if name == "HEAD" {
		// Retire the bootstrap authority durably before publishing genesis.
		// An interruption in between requires manual inspection.
		if s.head == "" && string(data) != emptyHead {
			if err := s.root.Remove(initializing); err != nil {
				return s.stopWrites(err)
			}
			if err := s.lock.Sync(); err != nil {
				return s.stopWrites(err)
			}
		}
		err = s.root.Rename(tmp, name)
	} else {
		err = s.root.Link(tmp, name)
	}
	if err != nil {
		return s.stopWrites(err)
	}
	if err := s.lock.Sync(); err != nil {
		return s.stopWrites(err)
	}
	return nil
}

func (s *ledger) put(value any) (string, error) {
	if s.writeErr != nil {
		return "", s.writeErr
	}
	raw, err := json.Marshal(value)
	var validated json.RawMessage
	if err != nil || oracle.Decode(raw, &validated) != nil {
		return "", errors.New("invalid or too large artifact")
	}
	hash := oracle.SHA(raw)
	if existing, err := s.read(hash+".json", 8<<20); err == nil {
		if !bytes.Equal(raw, existing) {
			return "", errors.New("refusing to overwrite corrupt artifact")
		}
		return hash, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return hash, s.install(hash+".json", raw)
}

func (s *ledger) record(kind, id string, value any) (string, error) {
	object, err := s.put(value)
	if err != nil {
		return "", err
	}
	event := Event{
		Sequence: len(s.events) + 1, Previous: s.head, UTC: s.now().UTC().Format(time.RFC3339Nano),
		Kind: kind, Pin: s.current, RunID: id, Object: object,
	}
	if kind == "FROZEN" {
		event.Pin = object
	}
	hash, err := s.put(event)
	if err != nil {
		return "", err
	}
	if err := s.install("HEAD", []byte(hash)); err != nil {
		return "", err
	}
	s.events = append(s.events, event)
	s.head, s.current = hash, event.Pin
	return object, nil
}
