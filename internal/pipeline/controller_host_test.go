//go:build host_lean

package pipeline

import (
	"context"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/v6/verifier"
)

func TestHostKernelProof(t *testing.T) {
	t.Parallel()
	r := sample(t)
	// Also cover verifier.applyAuditOK's implicit Challenge namespace.
	src := []byte("namespace Challenge\n" + challenge + "end Challenge\n")
	r.Put(t, r.P.ChallengeFile, src)
	r.P.ChallengeSHA256 = digest(src)
	r.P.BudgetCap.MaxWaves = 1
	r.Rebind(t)
	admit(t, r)
	o := proofOptions(r, runaway+"printf %s "+shellArg(solution)+" > "+mainPath+"\nwave 1\nwait")
	o.PollInterval = 200 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	m, err := ProofRun(ctx, o)
	must(t, err)
	if m.Status != proved || m.WavesUsed != 1 {
		t.Fatal(m)
	}
	dead(t, r)
	runCheck(t, r, 5, 0, "")
	v := artifact[verifier.Receipt](t, r, auditPath)
	if !v.LeancheckerPass || !v.ComparatorPass || v.SandboxBackend != "bwrap-unshare-net" {
		t.Fatal(v)
	}
}

func TestHostKernelRejection(t *testing.T) {
	t.Parallel()
	f := proofFixture(t)
	admit(t, f)
	r := checkedProof(t, f)
	// Statically clean and well typed, but proves a different proposition.
	f.Put(t, mainPath, []byte(strings.Replace(solution, "∀ n : Nat, n = n := by intro n; rfl", "True := by trivial", 1)))
	o := r.verifierOptions("")
	o.ReceiptPath = f.Path(auditPath)
	v, err := verifier.Verify(t.Context(), o)
	if err == nil || v.FailureCode != "STATEMENT_DRIFT" || !v.SandboxEnforced || v.SandboxBackend != "bwrap-unshare-net" {
		t.Fatalf("expected real statement drift, got %+v: %v", v, err)
	}
	if err := r.audit(); err == nil {
		t.Fatal("accepted rejected kernel receipt")
	}
}

// The offline suite scales one minute down to milliseconds. Exercise the
// production minute and a poll interval longer than the budget on the host.
func TestHostRealWallDeadline(t *testing.T) {
	t.Parallel()
	r := sample(t)
	moonshot(t, r)
	o := proofOptions(r, "echo $$ > leader; sleep 120 & echo $! > child; wait")
	o.PollInterval = 90 * time.Second
	ctx, cancel := context.WithTimeout(t.Context(), 80*time.Second)
	defer cancel()
	start := time.Now()
	meta, err := ProofRun(ctx, o)
	duration := time.Since(start)
	expectStop(t, r, meta, err)
	if duration < time.Minute || duration > 75*time.Second || meta.WavesUsed != 0 || meta.WallMinutes != 1 {
		t.Fatal(duration, meta)
	}
}
