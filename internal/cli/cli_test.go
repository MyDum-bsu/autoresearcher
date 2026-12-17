package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/telemetry"
	"autoresearcher/internal/v6/tracks"
	"autoresearcher/internal/version"
)

type rtFunc func(*http.Request) (*http.Response, error)

func (f rtFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestVersionAndHelp(t *testing.T) {
	for _, args := range [][]string{{"version"}, {"--version"}} {
		var out, errBuf bytes.Buffer
		if code := Run(t.Context(), args, &out, &errBuf); code != 0 {
			t.Fatalf("%v exited %d: %s", args, code, errBuf.String())
		}
		wantPrefix := "autoresearcher " + version.BaseVersion()
		if !strings.HasPrefix(strings.TrimSpace(out.String()), wantPrefix) {
			t.Fatalf("%v output = %q, want prefix %q", args, out.String(), wantPrefix)
		}
	}
	var out, errBuf bytes.Buffer
	if code := Run(t.Context(), []string{"--help"}, &out, &errBuf); code != 0 {
		t.Fatalf("--help exited %d: %s", code, errBuf.String())
	}
	for _, sub := range []string{"version", "novelty-check", "verify", "repair", "compress", "track", "telemetry", "stats", "table-check", "explore", "publish", "loop"} {
		if !strings.Contains(out.String(), sub) {
			t.Fatalf("usage missing subcommand %q", sub)
		}
	}
}

func TestScrubEnvAllowlistRemovesARV6Python(t *testing.T) {
	origEnv := os.Environ()
	t.Cleanup(func() {
		os.Clearenv()
		for _, kv := range origEnv {
			k, v, ok := strings.Cut(kv, "=")
			if ok {
				_ = os.Setenv(k, v)
			}
		}
	})

	_ = os.Setenv("AR_V6_PYTHON", "/tmp/evil-python")
	_ = os.Setenv("OPENAI_API_KEY", "sk-secret")
	_ = os.Setenv("GITHUB_TOKEN", "ghp-secret")
	_ = os.Setenv("LEAN_NUM_THREADS", "2")
	_ = os.Setenv("LANG", "C.UTF-8")

	if err := ScrubEnv(); err != nil {
		t.Fatalf("ScrubEnv: %v", err)
	}
	for _, forbidden := range []string{"AR_V6_PYTHON", "OPENAI_API_KEY", "GITHUB_TOKEN"} {
		if v, ok := os.LookupEnv(forbidden); ok {
			t.Fatalf("ScrubEnv failed to remove %s=%q", forbidden, v)
		}
	}
	if got := os.Getenv("LEAN_NUM_THREADS"); got != "2" {
		t.Fatalf("ScrubEnv dropped allowed LEAN_NUM_THREADS: got %q", got)
	}
	if got := os.Getenv("LANG"); got != "C.UTF-8" {
		t.Fatalf("ScrubEnv dropped allowed LANG: got %q", got)
	}
	for _, k := range AllowedEnvKeys {
		if k == "AR_V6_PYTHON" {
			t.Fatal("AR_V6_PYTHON must not be in AllowedEnvKeys")
		}
	}
}

func TestOfflineBoolFlagParsingAcrossSubcommands(t *testing.T) {
	for _, offlineFlag := range []string{"--offline", "--offline=1", "--offline=TRUE", "--offline=true"} {
		for _, sub := range [][]string{
			{"loop", offlineFlag, "--track", "track1", "--dry-run"},
			{"repair", offlineFlag, "--file", "a.lean", "--out", "b.lean"},
			{"compress", offlineFlag, "--challenge", "c", "--solution", "s", "--target", "t", "--out", "o"},
			{"publish", offlineFlag, "--challenge", "c", "--solution", "s", "--target", "t", "--out", "o"},
		} {
			var out, errBuf bytes.Buffer
			code := Run(t.Context(), sub, &out, &errBuf)
			if code != 2 {
				t.Fatalf("%v exited %d, want 2 (stderr=%q)", sub, code, errBuf.String())
			}
		}
	}

	// --offline=false MUST parse cleanly and not trigger offline rejection on local dry-run.
	tmp := t.TempDir()
	dbPath := filepath.Join(tmp, "loop.db")
	var out, errBuf bytes.Buffer
	if code := Run(t.Context(), []string{"loop", "--offline=false", "--track", "track1", "--max-waves", "1", "--dry-run", "--telemetry-db", dbPath}, &out, &errBuf); code != 0 {
		t.Fatalf("loop --offline=false exited %d: %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run(t.Context(), []string{"track", "check-dup", "--offline=1", "Lonely Runner n=11"}, &out, &errBuf); code != 0 {
		t.Fatalf("track check-dup --offline=1 exited %d: %s", code, errBuf.String())
	}
	out.Reset()
	errBuf.Reset()
	if code := Run(t.Context(), []string{"track", "check-dup", "--offline=notabool", "Lonely Runner n=11"}, &out, &errBuf); code != 2 {
		t.Fatalf("track check-dup --offline=notabool exited %d, want 2", code)
	}
}

func TestSEC16NoveltyCheckExits2OnNeedsManualLitCheck(t *testing.T) {
	// Return clean empty 200 OK responses for all 5 required general-math sources so
	// Layer 2 completes with COMPLETE_NO_HITS, but without --clearance-policy / red-team vote
	// the verdict is NEEDS_MANUAL_LIT_CHECK and MUST exit 2 (fail-closed, NOT 0).
	transport := rtFunc(func(req *http.Request) (*http.Response, error) {
		u := req.URL.String()
		hdr := make(http.Header)
		status := http.StatusOK
		var body string
		switch {
		case strings.Contains(u, "api.openalex.org"):
			hdr.Set("Content-Type", "application/json")
			body = `{"meta":{"count":0,"page":1,"per_page":100,"next_cursor":null},"results":[]}`
		case strings.Contains(u, "rss.arxiv.org"):
			hdr.Set("Content-Type", "application/xml")
			body = `<rss version="2.0"><channel><item><title>Unrelated record</title><link>https://arxiv.org/abs/2601.00001</link><pubDate>` +
				time.Now().UTC().Format(time.RFC1123Z) + `</pubDate></item></channel></rss>`
		case strings.Contains(u, "export.arxiv.org"):
			hdr.Set("Content-Type", "application/xml")
			body = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:opensearch="http://a9.com/-/spec/opensearch/1.1/"><opensearch:totalResults>0</opensearch:totalResults><opensearch:itemsPerPage>20</opensearch:itemsPerPage></feed>`
		case strings.Contains(u, "api.zbmath.org"):
			hdr.Set("Content-Type", "application/json")
			status = http.StatusNotFound
			body = `{"result":null,"status":{"execution":"Entry not found!...","execution_bool":false,"internal_code":"successful access. No results found.","last_id":null,"nr_total_results":null,"nr_request_results":null,"status_code":404}}`
		default:
			return nil, fmt.Errorf("unexpected URL in mock sweep: %s", u)
		}
		return &http.Response{
			StatusCode: status,
			Header:     hdr,
			Body:       io.NopCloser(strings.NewReader(body)),
		}, nil
	})

	db := filepath.Join(t.TempDir(), "novelty.db")
	var out, errBuf bytes.Buffer
	code, err := RunResult(t.Context(), []string{
		"novelty-check",
		"--db", db,
		"--domain", "general-math",
		"--public-search-terms", "convex duality",
		"synthetic-unverified-claim",
	}, &out, &errBuf, transport)
	if err != nil {
		t.Fatalf("novelty-check unexpected err: %v", err)
	}
	if code != 2 {
		t.Fatalf("SEC-16 violation: novelty-check on NEEDS_MANUAL_LIT_CHECK exited %d, want 2 (out=%s)", code, out.String())
	}
	var rep novelty.Report
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("decode report: %v (raw=%s)", err, out.String())
	}
	if rep.State != novelty.NoHits {
		t.Fatalf("expected Layer2 state %q to exercise the NEEDS_MANUAL_LIT_CHECK branch, got %q (%s)", novelty.NoHits, rep.State, rep.Reason)
	}

	st, err := telemetry.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	stats, err := st.Stats()
	if err != nil {
		t.Fatal(err)
	}
	if stats.Total.Manual != 1 || stats.Total.Passed != 0 {
		t.Fatalf("expected 1 Manual / 0 Passed gate in ledger, got %+v", stats.Total)
	}
}

func TestTelemetryLogRejectsComparatorPassAndReservedStages(t *testing.T) {
	db := filepath.Join(t.TempDir(), "tel.db")

	for _, bad := range [][]string{
		{"telemetry", "log", "--db", db, "--comparator-pass"},
		{"telemetry", "log", "--db", db, "--comparator-pass=true"},
		{"telemetry", "log", "--db", db, "--stage", "verify"},
		{"telemetry", "log", "--db", db, "--stage", "VERIFY"},
		{"telemetry", "log", "--db", db, "--stage", "archive_replay"},
		{"telemetry", "log", "--db", db, "--stage", " archive_replay "},
	} {
		var out, errBuf bytes.Buffer
		if code := Run(t.Context(), bad, &out, &errBuf); code != 2 {
			t.Fatalf("%v exited %d, want 2 (stderr=%q)", bad, code, errBuf.String())
		}
	}

	var out, errBuf bytes.Buffer
	if code := Run(t.Context(), []string{
		"telemetry", "log", "--db", db,
		"--run-id", "man-1", "--track", "track1", "--problem-id", "p1", "--stage", "note",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("valid manual telemetry log failed (code=%d): %s", code, errBuf.String())
	}
	var saved telemetry.Event
	if err := json.Unmarshal(out.Bytes(), &saved); err != nil {
		t.Fatalf("unmarshal saved event: %v", err)
	}
	if saved.Source != "manual" || saved.ComparatorPass {
		t.Fatalf("expected source=manual comparator_pass=false, got %+v", saved)
	}

	st, err := telemetry.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rep, err := st.Report(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if rep.TotalEvents != 1 || rep.ProvedLemmas != 0 || rep.ProvedUnits != 0 || rep.ComparatorPassed != 0 || rep.PassRate != 0 {
		t.Fatalf("manual telemetry log must not count as proved: %+v", rep)
	}
}

func TestVerifyLogsExplicitVerifierAndArchiveReplaySources(t *testing.T) {
	tmp := t.TempDir()
	chal := filepath.Join(tmp, "Challenge.lean")
	solDir := filepath.Join(tmp, "Solution")
	if err := os.MkdirAll(solDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(solDir, "Main.lean"), []byte("import Challenge\ntheorem ok_t : 1 = 1 := rfl\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// 1. Fresh verified non-archive run -> source="verifier", proved_lemmas=1.
	verDB := filepath.Join(tmp, "verified.db")
	r := testkeys.Lean(t, chal, "ok_t", "src-ver")
	var out, errBuf bytes.Buffer
	args := append([]string{"verify"}, r.Config.VerifyArgs(r.Track, r.ProblemID)...)
	args = append(args, "--challenge", chal, "--solution", solDir, "--target", "ok_t", "--telemetry-db", verDB)
	if code := Run(t.Context(), args, &out, &errBuf); code != 0 {
		t.Fatalf("verify failed (code=%d): stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
	st, err := telemetry.Open(verDB)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rep, err := st.Report(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if rep.ProvedLemmas != 1 || rep.ProvedUnits != 1 || rep.ComparatorPassed != 1 || len(rep.Events) != 1 || rep.Events[0].Source != "verifier" {
		t.Fatalf("expected 1 proved event with source=verifier, got %+v", rep)
	}

	// 2. Archive replay run -> source="archive_replay", proved_lemmas=0.
	archDB := filepath.Join(tmp, "archive.db")
	k := testkeys.New(t)
	snap, err := novelty.ResolveTargetSnapshot(chal, novelty.Lean)
	if err != nil {
		t.Fatal(err)
	}
	archPath := filepath.Join(tmp, "archive.json")
	am := novelty.ArchiveManifest{
		SchemaVersion: 3,
		Entries:       []novelty.ArchiveEntry{{ChallengeSHA256: snap.Digest(), TargetDecl: "ok_t"}},
	}
	testkeys.Write(t, archPath, novelty.ArchiveEnvelope{
		Manifest:  am,
		Signature: testkeys.SignArchive(k.Priv["owner"], am),
	})
	archCfg := k.Config
	archCfg.ClearancePath = ""
	archCfg.ReplayArchive = true
	archCfg.ArchiveManifest = archPath
	out.Reset()
	errBuf.Reset()
	archArgs := append([]string{"verify"}, archCfg.VerifyArgs("track0", "src-arch")...)
	archArgs = append(archArgs, "--challenge", chal, "--solution", solDir, "--target", "ok_t", "--telemetry-db", archDB)
	if code := Run(t.Context(), archArgs, &out, &errBuf); code != 0 {
		t.Fatalf("archive verify failed (code=%d): stdout=%s stderr=%s", code, out.String(), errBuf.String())
	}
	ast, err := telemetry.Open(archDB)
	if err != nil {
		t.Fatal(err)
	}
	defer ast.Close()
	arep, err := ast.Report(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if arep.ProvedLemmas != 0 || arep.ProvedUnits != 0 || arep.ComparatorPassed != 0 || len(arep.Events) != 1 || arep.Events[0].Source != "archive_replay" {
		t.Fatalf("archive_replay must record source=archive_replay and 0 proved_lemmas, got %+v", arep)
	}
}

func TestUA01CompressAndPublishFirewallBothBinaries(t *testing.T) {
	repoRoot, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatalf("FindRepoRoot: %v", err)
	}
	binDir := t.TempDir()
	arBin := filepath.Join(binDir, "autoresearcher")
	v6Bin := filepath.Join(binDir, "ar-v6")
	for _, target := range []struct {
		out string
		pkg string
	}{
		{arBin, "./cmd/autoresearcher"},
		{v6Bin, "./cmd/ar-v6"},
	} {
		cmd := exec.Command("go", "build", "-o", target.out, target.pkg)
		cmd.Dir = repoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go build %s failed: %v\n%s", target.pkg, err, out)
		}
	}

	// Build a minimal isolated repo root with a canary .venv/bin/python that records every
	// invocation into markerFile and inspects passed --verifier-bin / AR_V6_PYTHON.
	fakeRepo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(fakeRepo, "engine", "v6"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeRepo, "engine", "v6", "apollo_cascade.py"), []byte("# stub\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeRepo, "research", "v6"), 0o755); err != nil {
		t.Fatal(err)
	}
	dndRaw, err := os.ReadFile(filepath.Join(repoRoot, "research", "v6", "do_not_duplicate_2026_12.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeRepo, "research", "v6", "do_not_duplicate_2026_12.json"), dndRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeRepo, "domains", "ogu_aro", "graveyard_witnesses"), 0o755); err != nil {
		t.Fatal(err)
	}
	graveRaw, err := os.ReadFile(filepath.Join(repoRoot, "domains", "ogu_aro", "graveyard_witnesses", "registry.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fakeRepo, "domains", "ogu_aro", "graveyard_witnesses", "registry.json"), graveRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(fakeRepo, ".venv", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	markerFile := filepath.Join(fakeRepo, "python_invoked.marker")
	canaryPy := filepath.Join(fakeRepo, ".venv", "bin", "python")
	canaryScript := fmt.Sprintf(`#!/bin/sh
if [ -n "${AR_V6_PYTHON:-}" ]; then
  echo "AR_V6_PYTHON leaked" >&2
  exit 99
fi
printf '%%s\n' "$*" > %q
case "$*" in
  *engine.v6.compressor*)
    printf '{"verified":true,"target_decl":"ok_t"}\n'
    ;;
  *engine.v6.publish.publisher*)
    printf '{"live_verified":true}\n'
    ;;
  *)
    printf '{"ok":true}\n'
    ;;
esac
exit 0
`, markerFile)
	if err := os.WriteFile(canaryPy, []byte(canaryScript), 0o700); err != nil {
		t.Fatal(err)
	}

	// Fixtures: valid Challenge, Solution, valid clearance, invalid-sig clearance,
	// expired clearance, mismatched-target clearance, archive-replay manifest, and receipts.
	fixDir := t.TempDir()
	chal := filepath.Join(fixDir, "Challenge.lean")
	sol := filepath.Join(fixDir, "Solution.lean")
	if err := os.WriteFile(chal, []byte("namespace Challenge\ndef ok_t : Prop := 1 = 1\nend Challenge\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sol, []byte("import Challenge\ntheorem ok_t : 1 = 1 := rfl\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	validReceipt := filepath.Join(fixDir, "valid_receipt.json")
	if err := os.WriteFile(validReceipt, []byte(`{"status":"verified","target_decl":"ok_t"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	archiveReceipt := filepath.Join(fixDir, "archive_receipt.json")
	if err := os.WriteFile(archiveReceipt, []byte(`{"status":"verified","outcome":"archive_replay","target_decl":"ok_t"}`), 0o600); err != nil {
		t.Fatal(err)
	}

	// Valid Ed25519 clearance
	validReq := testkeys.Lean(t, chal, "ok_t", "ua01-valid")
	validAuthArgs := validReq.Config.VerifyArgs(validReq.Track, validReq.ProblemID)

	// Invalid signature clearance
	badSigK := testkeys.New(t)
	badSigReq := novelty.Request{Config: badSigK.Config, Path: chal, Kind: novelty.Lean, TargetDecl: "ok_t", Track: "track0", ProblemID: "ua01-badsig"}
	badSigBundle := badSigK.Issue(t, badSigReq)
	badSigBundle.VoteSignature[0] ^= 0xff
	testkeys.Write(t, badSigReq.Config.ClearancePath, badSigBundle)
	badSigArgs := badSigReq.Config.VerifyArgs(badSigReq.Track, badSigReq.ProblemID)

	// Expired clearance (2h old with TTL=1h)
	expK := testkeys.New(t)
	expReq := novelty.Request{Config: expK.Config, Path: chal, Kind: novelty.Lean, TargetDecl: "ok_t", Track: "track0", ProblemID: "ua01-exp"}
	expBundle := expK.Issue(t, expReq)
	past := time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339)
	expBundle.Sweep.CheckedAt = past
	expBundle.Vote.CheckedAt = past
	expK.Sign(&expBundle)
	testkeys.Write(t, expReq.Config.ClearancePath, expBundle)
	expArgs := expReq.Config.VerifyArgs(expReq.Track, expReq.ProblemID)

	// Mismatched target clearance (issued for other_t, invoked for ok_t)
	mismatchReq := testkeys.Lean(t, chal, "other_t", "ua01-mismatch")
	mismatchArgs := mismatchReq.Config.VerifyArgs(mismatchReq.Track, mismatchReq.ProblemID)

	// Valid v3 archive replay manifest (must STILL be rejected for both compress and publish!)
	archK := testkeys.New(t)
	snap, err := novelty.ResolveTargetSnapshot(chal, novelty.Lean)
	if err != nil {
		t.Fatal(err)
	}
	archPath := filepath.Join(fixDir, "archive_v3.json")
	am := novelty.ArchiveManifest{
		SchemaVersion: 3,
		Entries:       []novelty.ArchiveEntry{{ChallengeSHA256: snap.Digest(), TargetDecl: "ok_t"}},
	}
	testkeys.Write(t, archPath, novelty.ArchiveEnvelope{
		Manifest:  am,
		Signature: testkeys.SignArchive(archK.Priv["owner"], am),
	})
	archCfg := archK.Config
	archCfg.ClearancePath = ""
	archCfg.ReplayArchive = true
	archCfg.ArchiveManifest = archPath
	archArgs := archCfg.VerifyArgs("track0", "ua01-arch")

	runBin := func(bin string, args []string) (int, string, string) {
		_ = os.Remove(markerFile)
		cmd := exec.Command(bin, args...)
		cmd.Dir = fakeRepo
		cmd.Env = append(os.Environ(), "AR_V6_PYTHON=/nonexistent/hijack-attempt")
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		err := cmd.Run()
		code := 0
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) {
				code = exitErr.ExitCode()
			} else {
				t.Fatalf("exec %s failed unexpectedly: %v", bin, err)
			}
		}
		return code, outBuf.String(), errBuf.String()
	}

	binaries := []struct {
		name           string
		path           string
		wantDeprecated bool
	}{
		{"autoresearcher", arBin, false},
		{"ar-v6", v6Bin, true},
	}

	for _, b := range binaries {
		for _, sub := range []string{"compress", "publish"} {
			baseArgs := []string{
				sub,
				"--challenge", chal,
				"--solution", sol,
				"--target", "ok_t",
				"--out", filepath.Join(fixDir, "out_"+b.name+"_"+sub),
			}
			negCases := []struct {
				label string
				extra []string
			}{
				{"missing_clearance", []string{"--domain", "general-math", "--problem-id", "p1"}},
				{"invalid_signature", badSigArgs},
				{"expired_clearance", expArgs},
				{"mismatched_target", mismatchArgs},
				{"archive_replay_clearance", archArgs},
				{"offline_eq_1", append(append([]string{}, validAuthArgs...), "--offline=1")},
				{"offline_eq_TRUE", append(append([]string{}, validAuthArgs...), "--offline=TRUE")},
				{"verifier_bin_override", append(append([]string{}, validAuthArgs...), "--verifier-bin", "/tmp/stub.sh")},
			}
			if sub == "publish" {
				negCases = append(negCases, struct {
					label string
					extra []string
				}{"receipt_only_missing_clearance", nil})
			}

			for _, nc := range negCases {
				t.Run(b.name+"/"+sub+"/neg/"+nc.label, func(t *testing.T) {
					var args []string
					if nc.label == "receipt_only_missing_clearance" {
						args = []string{
							"publish",
							"--challenge", chal,
							"--solution", sol,
							"--receipt", validReceipt,
							"--out", filepath.Join(fixDir, "out_rec_only"),
							"--domain", "general-math",
							"--problem-id", "p1",
						}
					} else {
						args = append(append([]string{}, baseArgs...), nc.extra...)
					}
					code, stdout, stderr := runBin(b.path, args)
					if code != 2 {
						t.Fatalf("expected exit 2, got %d (stdout=%q stderr=%q)", code, stdout, stderr)
					}
					if _, serr := os.Stat(markerFile); !os.IsNotExist(serr) {
						raw, _ := os.ReadFile(markerFile)
						t.Fatalf("UA-01 VIOLATION: Python was spawned on %s/%s/%s! args=%s", b.name, sub, nc.label, string(raw))
					}
					if b.wantDeprecated && !strings.Contains(stderr, "deprecated") {
						t.Fatalf("ar-v6 missing deprecation warning on stderr: %q", stderr)
					}
				})
			}

			// Positive case: valid Ed25519 clearance succeeds and locks --verifier-bin to self.
			t.Run(b.name+"/"+sub+"/pos/valid_clearance", func(t *testing.T) {
				args := append(append([]string{}, baseArgs...), validAuthArgs...)
				code, stdout, stderr := runBin(b.path, args)
				if code != 0 {
					t.Fatalf("expected exit 0 with valid clearance, got %d (stdout=%q stderr=%q)", code, stdout, stderr)
				}
				rawMarker, err := os.ReadFile(markerFile)
				if err != nil {
					t.Fatalf("expected Python canary to run with valid clearance: %v", err)
				}
				if !strings.Contains(string(rawMarker), b.path) {
					t.Fatalf("expected locked --verifier-bin=%s in Python args, got %q", b.path, string(rawMarker))
				}
				if b.wantDeprecated && !strings.Contains(stderr, "deprecated") {
					t.Fatalf("ar-v6 missing deprecation warning on stderr: %q", stderr)
				}
			})
		}

		// Publish with archive_replay receipt MUST fail closed BEFORE spawning Python
		// both when --target is omitted AND when --target is explicitly supplied (P2-1).
		for _, tc := range []struct {
			name  string
			extra []string
		}{
			{"archive_receipt_outcome", []string{"--receipt", archiveReceipt}},
			{"archive_receipt_with_explicit_target", []string{"--target", "ok_t", "--receipt", archiveReceipt}},
			{"target_disagrees_with_receipt", []string{"--target", "other_t", "--receipt", validReceipt}},
		} {
			t.Run(b.name+"/publish/neg/"+tc.name, func(t *testing.T) {
				args := append([]string{
					"publish",
					"--challenge", chal,
					"--solution", sol,
					"--out", filepath.Join(fixDir, "out_"+tc.name),
				}, tc.extra...)
				args = append(args, validAuthArgs...)
				code, _, stderr := runBin(b.path, args)
				if code != 2 {
					t.Fatalf("expected exit 2 for %s, got %d (stderr=%q)", tc.name, code, stderr)
				}
				if _, serr := os.Stat(markerFile); !os.IsNotExist(serr) {
					t.Fatalf("Python was spawned despite %s", tc.name)
				}
			})
		}

		// Publish receipt-only (omitting --target) with valid clearance succeeds.
		t.Run(b.name+"/publish/pos/receipt_only_valid_clearance", func(t *testing.T) {
			args := append([]string{
				"publish",
				"--challenge", chal,
				"--solution", sol,
				"--receipt", validReceipt,
				"--out", filepath.Join(fixDir, "out_rec_pos"),
			}, validAuthArgs...)
			code, _, stderr := runBin(b.path, args)
			if code != 0 {
				t.Fatalf("expected exit 0 for receipt-only publish with valid clearance, got %d (stderr=%q)", code, stderr)
			}
			if _, serr := os.Stat(markerFile); serr != nil {
				t.Fatalf("expected Python canary to run: %v", serr)
			}
		})
	}
}
