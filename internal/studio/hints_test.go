package studio

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"syscall"
	"testing"

	"autoresearcher/internal/pipeline"
)

func writableServer(t *testing.T, x exampleRun, db *DB) *Server {
	t.Helper()
	s, err := NewServer(ServerConfig{DB: db, RunsDir: x.dir, AllowHintWrites: true})
	mustOK(t, err)
	t.Cleanup(s.Close)
	return s
}

func TestHintAuditRecoveryAcrossRestart(t *testing.T) {
	x := newExample(t)
	path := studioDBPath(t)
	db, err := OpenDB(path)
	mustOK(t, err)
	first := writableServer(t, x, db)
	user := createTestUser(t, first.auth, "advisor", RoleAdvisor)
	_, err = db.sql.Exec(`CREATE TRIGGER inject_hint_failure BEFORE INSERT ON audit_log WHEN NEW.event='hint_queued'
	 BEGIN SELECT RAISE(ABORT,'injected failure'); END;`)
	mustOK(t, err)
	input := HintInput{Key: "unique-math-key", Body: "∑ f(x)\nsecond line"}
	_, err = first.hints.queue(t.Context(), x.id, user, input)
	if err == nil {
		t.Fatal("audit failure not propagated")
	}
	wantEvents(t, db, AuditUserCreated)
	events, err := first.hints.list(x.id)
	mustOK(t, err)
	equal(t, len(events), 1)
	_, err = db.sql.Exec(`DROP TRIGGER inject_hint_failure`)
	mustOK(t, err)
	first.Close()
	mustOK(t, db.Close())
	reopened := openTestDB(t, path)
	second := writableServer(t, x, reopened)
	wantEvents(t, reopened, AuditUserCreated, AuditHintReconciled)
	got, err := second.hints.queue(t.Context(), x.id, user, input)
	mustOK(t, err)
	equal(t, got, events[0])
	equal(t, got.HintID, "h_"+sha([]byte(x.id + ":advisor:unique-math-key"))[:24])
	events, err = second.hints.list(x.id)
	mustOK(t, err)
	equal(t, len(events), 1)
	equal(t, events[0].Body, input.Body)
	wantEvents(t, reopened, AuditUserCreated, AuditHintReconciled)
	st, err := os.Stat(x.path("hints.jsonl"))
	mustOK(t, err)
	equal(t, st.Mode(), os.FileMode(0600))
}

func TestConcurrentHintRetries(t *testing.T) {
	x := newExample(t)
	s := writableServer(t, x, openTestDB(t, studioDBPath(t)))
	user := createTestUser(t, s.auth, "math", RoleOwner)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			key := fmt.Sprintf("key-%d", i%5)
			_, err := s.hints.queue(t.Context(), x.id, user, HintInput{key, "A\nB"})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	items, err := s.hints.list(x.id)
	mustOK(t, err)
	equal(t, len(items), 5)
	equal(t, len(auditItems(t, s.db)), 6)
	root, err := s.scanner.open(x.id)
	mustOK(t, err)
	defer root.Close()
	mustOK(t, pipeline.AppendHint(root, pipeline.HintEvent{HintID: items[0].HintID, Status: "delivered"}))
	mustOK(t, s.hints.reconcile(t.Context()))
	equal(t, len(auditItems(t, s.db)), 6)
}

func TestHintKeyRequiredAndRunReadOnly(t *testing.T) {
	x := newExample(t)
	a := testAuth(t)
	for _, key := range []string{"", " ", "ключ", strings.Repeat("x", 129), "x\ny"} {
		_, err := hintFor(x.id, "u", HintInput{key, "proof"})
		wantErr(t, err, ErrInvalidRecord)
	}
	_, err := hintFor(x.id, "u", HintInput{strings.Repeat("x", 128), "proof"})
	mustOK(t, err)
	s, err := NewServer(ServerConfig{DB: a.db, RunsDir: x.dir, ReadOnlyRuns: true, AllowHintWrites: true})
	mustOK(t, err)
	defer s.Close()
	_, err = s.hints.queue(t.Context(), x.id, User{}, HintInput{"K", "B"})
	wantErr(t, err, errReadOnly)
	if _, err := os.Stat(x.path("hints.jsonl")); !os.IsNotExist(err) {
		t.Fatal("readonly modified run")
	}
}

func TestHintLogRejectsAliases(t *testing.T) {
	x := newExample(t)
	s := writableServer(t, x, openTestDB(t, studioDBPath(t)))
	user := createTestUser(t, s.auth, "math", RoleOwner)
	file := x.path("hints.jsonl")
	target := x.path("other")
	x.write(t, "other", "")
	for _, makeBad := range []func() error{
		func() error { return os.Link(target, file) }, func() error { return os.Symlink(target, file) }, func() error { return syscall.Mkfifo(file, 0600) },
	} {
		mustOK(t, makeBad())
		_, err := s.hints.queue(t.Context(), x.id, user, HintInput{"K", "B"})
		if err == nil {
			t.Fatal("accepted alias or FIFO")
		}
		mustOK(t, os.Remove(file))
	}
	equal(t, x.digest(t, "other"), sha(nil))
}
