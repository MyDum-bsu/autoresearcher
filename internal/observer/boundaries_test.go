package observer

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"autoresearcher/internal/observer/testdata/testdb"
)

func TestBoundedHCStdoutAndControls(t *testing.T) {
	var output boundedOutput
	// os/exec's pipe may use io.ReaderFrom instead of calling Write.
	input := struct{ io.Reader }{bytes.NewReader(make([]byte, maxHC+1))}
	if n, err := io.Copy(&output, input); !errors.Is(err, io.ErrShortWrite) || n > maxHC {
		t.Fatalf("hc output bypassed limit: %d, %v", n, err)
	}
	log := tailText("task-42\tvisible\nBearer \"quoted_token\"\nAuthorization: Bearer separated\n" +
		"Bearer abc\x1b[36mdef\x1b[0m\nfragment\n-----END PRIVATE KEY-----\n" +
		"task-43\tvisible\nBearer 'second_token'\nAuthorization: Bearer separated\nBearer xyz\x1b[36m123")
	for _, value := range []string{"quoted_token", "second_token", "separated", "abcdef", "xyz", "123", "fragment"} {
		if strings.Contains(log, value) {
			t.Fatalf("failed to redact %q", value)
		}
	}
	if !strings.Contains(log, "task-43 visible") {
		t.Fatal("ordinary output lost")
	}
	home := privateDir(t)
	notDir := save(t, home, "projects/autoresearcher/file", "not a directory")
	if NewHerdr(home).trusted(notDir) != "" {
		t.Fatal("regular file accepted as cwd")
	}
}

func TestChangedTrustRevokesCachedRows(t *testing.T) {
	dir := privateDir(t)
	name := filepath.Join(dir, "source.db")
	w := testdb.Open(t, name)
	w.Exec(t, legacySchema+legacyTwo)
	w.Close()
	must(t, os.Link(name, name+"-alias"))
	r := reader(t, dir, "source.db", "source.db-alias")
	if dbs := r.Tick(); len(dbs) != 1 || len(r.open) != 1 || dbs[0].Stale || len(dbs[0].Rows) != 2 {
		t.Fatal("a hardlink alias was opened or counted twice")
	}
	must(t, os.Chmod(dir, 0775))
	defer os.Chmod(dir, 0700)
	for _, d := range r.Tick() {
		if !d.Stale || len(d.Rows) != 0 || len(r.open) != 0 {
			t.Fatal("owner-only invariant lost after startup")
		}
	}
	must(t, os.Chmod(dir, 0700))
	if d := r.Tick()[0]; d.Stale || len(d.Rows) != 2 {
		t.Fatal("failed to recover after restoring directory permissions")
	}
}

func TestCheckpointedWALTransition(t *testing.T) {
	dir := privateDir(t)
	name := filepath.Join(dir, "test.db")
	w := testdb.Open(t, name)
	w.Exec(t, "PRAGMA journal_mode=DELETE;"+legacySchema+legacyTwo)
	r := reader(t, dir, "test.db")
	if r.Tick()[0].Stale {
		t.Fatal("initial rollback mode stale")
	}
	w.Exec(t, "PRAGMA journal_mode=WAL;INSERT INTO lemma_events DEFAULT VALUES;")
	w.Close()
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(name + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("writer did not checkpoint %s", suffix)
		}
	}
	if d := r.Tick()[0]; d.Stale || len(d.Rows) != 3 {
		t.Fatal("missed checkpointed WAL transition")
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(name + suffix); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("reader created %s after checkpointed WAL transition", suffix)
		}
	}
}

func TestIncompleteSidecarPair(t *testing.T) {
	dir := privateDir(t)
	w := testdb.Open(t, filepath.Join(dir, "test.db"))
	w.Exec(t, "PRAGMA journal_mode=WAL;"+legacySchema)
	w.Close()
	save(t, dir, "test.db-wal", "")
	if d := reader(t, dir, "test.db").Tick()[0]; !d.Stale {
		t.Fatal("missing shm accepted")
	}
}

func TestCompileErrorBeyondExcerptAndEvidence(t *testing.T) {
	record := Event{Table: "lemma_events", Track: "track1", Stage: new("verify"), Comparator: new(true), SorryAfter: new(int64(0)), Notes: new(strings.Repeat("line", 700) + " COMPILE_ERROR")}
	record.prepare()
	if record.Status != "compile_error" || len(*record.Notes) > 2048 {
		t.Fatal("clipping concealed a compile failure")
	}
	rows := []Event{
		{Table: "candidate_events", Track: "track1", Outcome: new("verified"), Target: new("missing_sha")},
		{Table: "candidate_events", Track: "track1", Verdict: new("verified")},
		{Table: "candidate_events", Track: "track1", Outcome: new("verified"), Target: new("bad"), ChallengeSHA: new(strings.Repeat("a", 64)), SorryAfter: new(int64(1))},
		{Table: "candidate_events", Track: "track1", Outcome: new("loop_dry_run")},
		{Table: "candidate_events", Track: "track1", Outcome: new("verified"), Target: new("failed"), ChallengeSHA: new(strings.Repeat("a", 64)), SorryAfter: new(int64(0)), Evidence: []string{"COMPILE_ERROR"}},
	}
	for i := range rows {
		rows[i].prepare()
	}
	m, _ := summarize([]Reading{{Rows: rows}}, nil, time.Now())
	if m.Verified != 0 || m.Events != 4 || m.Novel != 0 || m.Errors != 1 {
		t.Fatal("incomplete or dry-run evidence counted", m)
	}
}

func TestPaper04ProjectPins(t *testing.T) {
	const base = "2026-two-stage-robust-selection/lean/"
	dir := privateDir(t)
	var specs strings.Builder
	pin := func(rel, data string) {
		save(t, dir, base+rel, data)
		specs.WriteString(digest([]byte(data)) + "  " + rel + "\n")
	}
	pin("OPR14/Challenge.lean", "def target : Prop := True\n")
	pin("OPR14/Model.lean", "def model : Nat := 1\n")
	pin("lakefile.toml", "name = 'OPR14'\n")
	pin("lakefile.lean", "import Lake\n")
	pin("lake-manifest.json", `{"packages":[]}`)
	pin("lean-toolchain", "leanprover/lean4:stable\n")
	save(t, dir, base+"specs.sha256", specs.String())
	c, err := OpenCatalog("", dir, "")
	must(t, err)
	defer c.Close()
	if len(c.List()) != 1 {
		t.Fatal("Paper-04 not discovered")
	}
	a := c.List()[0]
	if a.Status != "hash_checked" || a.Challenges != 1 || len(a.files) != 2 ||
		a.files[0] != base+"OPR14/Challenge.lean" || a.files[1] != base+"OPR14/Model.lean" {
		t.Fatalf("unexpected Paper-04 graph: %+v", a)
	}
	nodes, err := c.Graph(a.ID)
	must(t, err)
	if len(nodes) != 2 || nodes[0].Name != "target" || nodes[1].Name != "model" ||
		nodes[0].File != a.files[0] || nodes[1].File != a.files[1] {
		t.Fatalf("unexpected Paper-04 declarations: %+v", nodes)
	}
	checkMismatch := func() {
		t.Helper()
		must(t, c.Refresh())
		if a := c.List()[0]; a.Status != "hash_mismatch" || len(a.files) != 0 || a.HasExplorer {
			t.Fatal("untrusted paper accepted")
		}
		if _, err := c.Graph(a.ID); err == nil {
			t.Fatal("untrusted paper graph available")
		}
	}
	save(t, dir, base+"lakefile.lean", "changed\n")
	checkMismatch()
	save(t, dir, base+"lakefile.lean", "import Lake\n")
	toml := save(t, dir, base+"lakefile.toml", "changed\n")
	checkMismatch()
	save(t, dir, base+"lakefile.toml", "name = 'OPR14'\n")
	must(t, os.Rename(toml, toml+".real"))
	must(t, os.Symlink("lakefile.toml.real", toml)) // even identical bytes are not a pinned regular file
	checkMismatch()
	must(t, os.Rename(toml+".real", toml))
	must(t, c.Refresh())
	if c.List()[0].Status != "hash_checked" {
		t.Fatal("restored project pins invalid")
	}
	valid := specs.String()
	for _, rel := range []string{"other.json", "OPR14/lakefile.toml", "lakefile.toml.bak", "../lakefile.toml"} {
		save(t, dir, base+rel, "extra")
		save(t, dir, base+"specs.sha256", valid+digest([]byte("extra"))+"  "+rel+"\n")
		checkMismatch()
	}
}

func TestRootedNonregularSourcesAndChangedSolution(t *testing.T) {
	c, ar, papers := fixtureCatalog(t)
	before := c.List()[1]
	save(t, papers, "2026-demo/lean/Bundle/Solution/Main.lean", "theorem result : True := by trivial")
	must(t, c.Refresh())
	after := c.List()[1]
	if before.SHA != after.SHA || before.SourceSHA == after.SourceSHA {
		t.Fatal("solution drift did not invalidate graph or altered the specs digest")
	}
	challenge := filepath.Join(ar, "controls/demo/Challenge.lean")
	must(t, os.Rename(challenge, challenge+".bak"))
	must(t, syscall.Mkfifo(challenge, 0600))
	must(t, c.Refresh())
	if len(c.List()) != 1 || c.List()[0].Source != "papers" {
		t.Fatal("nonregular challenge discovered")
	}
}
