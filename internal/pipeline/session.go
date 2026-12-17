package pipeline

import (
	"bufio"
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Pi persists an append-only journal per session, not one file per goal or
// wave. Pin one new journal and consume only complete records up to each EOF.
type piSession struct {
	dir, cwd, name string
	prior          map[string]bool
	identity       os.FileInfo
	offset         int64
	goalID         string
	waves          int
	terminal       bool
}

func snapshotSessions(base, cwd string) (*piSession, error) {
	// Match session-manager.js getDefaultSessionDirPath on the resolved cwd.
	encoded := strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(strings.TrimPrefix(cwd, "/"))
	s := &piSession{dir: filepath.Join(base, "--"+encoded+"--"), cwd: cwd}
	var err error
	s.prior, err = s.journals()
	return s, err
}

func (s *piSession) journals() (map[string]bool, error) {
	if _, err := os.Lstat(s.dir); errors.Is(err, fs.ErrNotExist) {
		return nil, nil // Pi creates the directory on first use of this cwd.
	}
	root, err := openDir(s.dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for _, entry := range entries {
		if strings.HasSuffix(entry.Name(), ".jsonl") {
			names[entry.Name()] = true
		}
	}
	return names, nil
}

func (s *piSession) bind() error {
	names, err := s.journals()
	if err != nil {
		return err
	}
	var fresh string
	for name := range names {
		if s.prior[name] {
			continue
		}
		if fresh != "" {
			return errors.New("ambiguous new Pi sessions in proof workspace")
		}
		fresh = name
	}
	s.name = fresh
	return nil
}

func (s *piSession) poll() error {
	if s.name == "" {
		if err := s.bind(); err != nil || s.name == "" {
			return err
		}
	}
	root, err := openDir(s.dir)
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := openRegular(root, s.name)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.Size() < s.offset || s.identity != nil && !os.SameFile(st, s.identity) {
		return errors.New("Pi journal replaced or truncated")
	}
	s.identity = st
	return s.tail(io.NewSectionReader(f, s.offset, st.Size()-s.offset))
}

func (s *piSession) tail(reader io.Reader) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(nil, maxSource)
	scanner.Split(func(data []byte, _ bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			return i + 1, data[:i], nil
		}
		return 0, nil, nil // a writer may still be appending this record
	})
	for scanner.Scan() {
		line := scanner.Bytes()
		if err := s.record(line); err != nil {
			return err
		}
		s.offset += int64(len(line) + 1)
	}
	return scanner.Err()
}

type piGoal struct {
	ID          string `json:"id"`
	CurrentWave int    `json:"currentWave"`
	Status      string `json:"status"`
}

type piSnapshot struct {
	Goal *piGoal `json:"goal"`
}

// Session records are an extensible upstream protocol. Never interpret text
// embedded in a message, tool result or unrelated compaction as a snapshot.
func (s *piSession) record(line []byte) error {
	var entry struct {
		Type       string         `json:"type"`
		CWD        string         `json:"cwd"`
		CustomType string         `json:"customType"`
		Data       jsontext.Value `json:"data"`
		Details    jsontext.Value `json:"details"`
	}
	if json.Unmarshal(line, &entry, jsontext.AllowDuplicateNames(false)) != nil {
		return errors.New("invalid Pi journal record")
	}
	switch {
	case entry.Type == "session" && entry.CWD != "" && entry.CWD != s.cwd:
		return errors.New("Pi journal workspace mismatch")
	case entry.Type == "custom" && entry.CustomType == "pi-persistent":
		var snapshot piSnapshot
		if json.Unmarshal(entry.Data, &snapshot) != nil {
			return errors.New("invalid Pi goal snapshot")
		}
		return s.progress(snapshot.Goal)
	case entry.Type == "compaction":
		return s.compaction(entry.Details)
	}
	return nil
}

func (s *piSession) compaction(raw jsontext.Value) error {
	var details struct {
		Source   string     `json:"source"`
		Version  int        `json:"version"`
		Snapshot piSnapshot `json:"snapshot"`
	}
	if len(raw) == 0 || !bytes.Contains(raw, []byte("pi-persistent-wave")) {
		return nil
	}
	if json.Unmarshal(raw, &details) != nil {
		return errors.New("invalid Pi wave rotation")
	}
	if details.Source != "pi-persistent-wave" {
		return nil
	}
	if details.Version != 1 || details.Snapshot.Goal == nil {
		return errors.New("unsupported Pi wave snapshot")
	}
	return s.progress(details.Snapshot.Goal)
}

func (s *piSession) progress(goal *piGoal) error {
	if goal == nil {
		return nil
	}
	if goal.CurrentWave < 1 || s.goalID != "" && s.goalID != goal.ID {
		return errors.New("invalid or replaced Pi proof goal")
	}
	s.goalID = goal.ID
	completed := goal.CurrentWave - 1
	switch goal.Status {
	case "blocked", "budget_limited", "paused", "complete":
		completed++
		s.terminal = true
	case "active", "usage_limited":
	default:
		return errors.New("unrecognized Pi goal status")
	}
	s.waves = max(s.waves, completed)
	return nil
}
