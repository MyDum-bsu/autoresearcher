package admission_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	a "autoresearcher/internal/admission"
	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
)

func offlineOptions(t *testing.T, r *runfixture.Run) a.FalsifyOptions {
	t.Helper()
	// The fixture has a correctly signed test receipt for scoring tests. None
	// of the runner tests may start with it or mistake it for new evidence.
	if err := os.Remove(r.Path(a.ReceiptPath)); err != nil {
		t.Fatal(err)
	}
	return a.FalsifyOptions{RunDir: r.Dir, PolicyPath: r.K.Config.PolicyPath, SweepKey: r.SweepKey, Timeout: time.Minute}
}

func expireClearance(t *testing.T, r *runfixture.Run) {
	t.Helper()
	past := time.Now().Add(-3 * time.Hour).UTC().Format(time.RFC3339)
	r.B.Sweep.CheckedAt, r.B.Vote.CheckedAt = past, past
	r.K.Sign(&r.B)
	testkeys.Write(t, r.K.Config.ClearancePath, r.B)
	if err := novelty.VerifyClearance(r.B, r.K.P, r.P.ProverFamily, time.Now().Add(-150*time.Minute)); err != nil {
		t.Fatal("expected authentic historical clearance", err)
	}
}

func TestFalsifyRunOffline(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		mutate  func(*testing.T, *runfixture.Run)
		failure string
	}{
		{"clean", nil, ""},
		{"problem", func(t *testing.T, r *runfixture.Run) {
			r.P.RunID += "-changed"
			r.WriteProblem(t)
		}, "inputs changed"},
		{"challenge", func(t *testing.T, r *runfixture.Run) {
			r.Put(t, a.ChallengePath, []byte(runfixture.Challenge+"-- changed\n"))
		}, "inputs changed"},
		{"script", func(t *testing.T, r *runfixture.Run) {
			r.Put(t, a.ScriptPath, []byte("raise SystemExit(1)"))
		}, "script changed"},
		{"expired", expireClearance, "expired"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r := runfixture.New(t)
			calls := 0
			opts := offlineOptions(t, r).WithTestControls(func(ctx context.Context, domain string) error {
				calls++
				if domain != r.P.DomainProfile || ctx.Err() != nil {
					t.Fatal("wrong controls invocation")
				}
				if tc.mutate != nil {
					tc.mutate(t, r)
				}
				return nil
			})
			receipt, err := a.FalsifyRun(t.Context(), opts)
			if calls != 1 {
				t.Fatalf("controls ran %d times: %v", calls, err)
			}
			if tc.failure != "" {
				if err == nil || !strings.Contains(err.Error(), tc.failure) || len(receipt.Signature) != 0 {
					t.Fatalf("wanted unsigned rejection %q, got %v", tc.failure, err)
				}
				if _, err := os.Lstat(r.Path(a.ReceiptPath)); !os.IsNotExist(err) {
					t.Fatal("receipt published despite mutation")
				}
				return
			}
			if err != nil || !receipt.SelfTestRefuted || receipt.CheckedPoints != 10 || receipt.ScriptSHA256 != runfixture.Hash(runfixture.Script) {
				t.Fatal("invalid runner result", err)
			}
			evaluate(t, r, a.Admitted) // verifies the new signature and all bindings on disk
		})
	}
}

func TestFalsifyRunStopsBeforeSigning(t *testing.T) {
	t.Parallel()
	r := runfixture.New(t)
	calls := 0
	failed := errors.New("controls failed")
	base := offlineOptions(t, r).WithTestControls(func(context.Context, string) error {
		calls++
		return failed
	})
	for _, change := range []func(*a.FalsifyOptions){
		func(o *a.FalsifyOptions) { o.Timeout = 0 },
		func(o *a.FalsifyOptions) { o.RunDir = "" },
		func(o *a.FalsifyOptions) { o.PolicyPath = "" },
		func(o *a.FalsifyOptions) { o.RepoRoot = r.Dir },
		func(o *a.FalsifyOptions) { o.SweepKey = "" },
	} {
		opts := base
		change(&opts)
		if _, err := a.FalsifyRun(t.Context(), opts); err == nil || calls != 0 {
			t.Fatal("invalid options reached controls", err)
		}
	}
	if _, err := a.FalsifyRun(t.Context(), base); !errors.Is(err, failed) || calls != 1 {
		t.Fatal("ignored controls failure", err)
	}
	r.Put(t, a.ScriptPath, nil)
	if _, err := a.FalsifyRun(t.Context(), base); !errors.Is(err, a.ErrCanned) || calls != 1 {
		t.Fatal("empty script reached controls", err)
	}
	r.Put(t, a.ScriptPath, runfixture.Script)
	expireClearance(t, r)
	if _, err := a.FalsifyRun(t.Context(), base); err == nil || calls != 1 {
		t.Fatal("expired clearance reached controls", err)
	}
	if _, err := os.Lstat(r.Path(a.ReceiptPath)); !os.IsNotExist(err) {
		t.Fatal("negative runs created a receipt")
	}
}
