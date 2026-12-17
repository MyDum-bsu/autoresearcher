package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func goalRecord(wave int, status string) string {
	return fmt.Sprintf(`{"type":"custom","customType":"pi-persistent","data":{"version":1,"goal":{"id":"proof","currentWave":%d,"status":%q}}}`, wave, status) + "\n"
}

func appendJournal(t *testing.T, file, record string) {
	t.Helper()
	f, err := os.OpenFile(file, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	must(t, err)
	_, err = f.WriteString(record)
	must(t, err)
	must(t, f.Close())
}

func TestPiRotationsAndTerminalGoal(t *testing.T) {
	base := t.TempDir()
	cwd := `/run/abc:proof\space`
	dir := filepath.Join(base, "--run-abc-proof-space--")
	must(t, os.Mkdir(dir, 0700))
	appendJournal(t, filepath.Join(dir, "old.jsonl"), goalRecord(8, "complete"))
	s, err := snapshotSessions(base, cwd)
	must(t, err)
	must(t, s.poll())
	if s.name != "" || s.waves != 0 {
		t.Fatal("pre-launch sessions must not be consumed")
	}
	journal := filepath.Join(dir, "new.jsonl")
	appendJournal(t, journal, `{"type":"session","cwd":"/run/abc:proof\\space"}
{"type":"message","message":{"content":"pi-persistent-wave","currentWave":7}}
{"type":"custom","customType":"pi-persistent","data":{"goal":null}}
{"type":"compaction","details":{"source":"other"}}
`+goalRecord(1, "active"))
	must(t, s.poll())
	if s.waves != 0 || s.terminal || s.name != "new.jsonl" {
		t.Fatal(s)
	}
	checkRotation(t, s, journal)
	appendJournal(t, filepath.Join(dir, "later.jsonl"), goalRecord(8, "blocked"))
	appendJournal(t, journal, goalRecord(2, "active")+goalRecord(2, "active"))
	must(t, s.poll())
	if s.waves != 1 || s.terminal {
		t.Fatal("double counted rotation or followed another session")
	}
}

func checkRotation(t *testing.T, s *piSession, journal string) {
	t.Helper()
	rotation := `{"type":"compaction","details":{"source":"pi-persistent-wave","version":1,"snapshot":{"goal":{"id":"proof","currentWave":2,"status":"active"}}}}`
	appendJournal(t, journal, rotation[:24])
	must(t, s.poll())
	if s.waves != 0 {
		t.Fatal("charged partial record")
	}
	appendJournal(t, journal, rotation[24:]+"\n")
	must(t, s.poll())
	if s.waves != 1 {
		t.Fatal("unobserved compaction", s)
	}
}

func TestPiActiveAndFinalSnapshots(t *testing.T) {
	s, err := snapshotSessions(t.TempDir(), "/task")
	must(t, err)
	must(t, os.Mkdir(s.dir, 0700))
	journal := filepath.Join(s.dir, "proof.jsonl")
	appendJournal(t, journal, goalRecord(3, "active"))
	must(t, s.poll())
	if s.waves != 2 {
		t.Fatal(s)
	}
	appendJournal(t, journal, goalRecord(3, "budget_limited"))
	must(t, s.poll())
	must(t, s.poll())
	if s.waves != 3 || !s.terminal {
		t.Fatal("did not charge terminal wave once", s)
	}
}

func TestPiSessionBindingFailsClosed(t *testing.T) {
	for _, scenario := range []string{"ambiguous", "link", "replaced", "truncated"} {
		t.Run(scenario, func(t *testing.T) {
			s, err := snapshotSessions(t.TempDir(), "/new")
			must(t, err)
			must(t, s.poll())
			must(t, os.Mkdir(s.dir, 0700))
			name := filepath.Join(s.dir, "a.jsonl")
			appendJournal(t, name, goalRecord(1, "active"))
			switch scenario {
			case "ambiguous":
				appendJournal(t, filepath.Join(s.dir, "b.jsonl"), goalRecord(1, "active"))
			case "link":
				must(t, os.Rename(name, name+".orig"))
				must(t, os.Symlink(name+".orig", name))
			case "replaced":
				must(t, s.poll())
				must(t, os.Rename(name, name+".orig"))
				appendJournal(t, name, goalRecord(9, "active"))
			case "truncated":
				must(t, s.poll())
				must(t, os.Truncate(name, 0))
			}
			if err := s.poll(); err == nil {
				t.Fatal("trusted unsafe session", s)
			}
		})
	}
}

func TestPiGoalStatusAndSchema(t *testing.T) {
	for _, status := range []string{"complete", "budget_limited", "blocked", "paused"} {
		s := &piSession{}
		must(t, s.record([]byte(goalRecord(3, status))))
		if s.waves != 3 || !s.terminal {
			t.Fatal(status, s)
		}
	}
	s := &piSession{cwd: "/proof"}
	must(t, s.record([]byte(goalRecord(1, "active"))))
	for _, invalid := range []string{
		`{"type":"session","cwd":"/another"}`, `{"type":"custom","type":"message"}`,
		`{"type":"custom","customType":"pi-persistent","data":1}`,
		`{"type":"compaction","details":{"source":"pi-persistent-wave","version":2}}`,
		goalRecord(0, "complete"), goalRecord(1, "unknown"), strings.Replace(goalRecord(2, "active"), "proof", "new", 1),
	} {
		if err := s.record([]byte(invalid)); err == nil {
			t.Fatal("accepted", invalid)
		}
	}
}
