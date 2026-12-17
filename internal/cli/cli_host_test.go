//go:build host_lean

package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"autoresearcher/internal/novelty"
	"autoresearcher/internal/novelty/testdata/testkeys"
	"autoresearcher/internal/telemetry"
)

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

func TestInProcessCandidateDBVerifyHostLean(t *testing.T) {
	tmp := t.TempDir()
	var out, errBuf bytes.Buffer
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
	candDB := filepath.Join(tmp, "cand.db")
	telDB := filepath.Join(tmp, "cand_tel.db")

	// 1. Standard verified run with candidate DB + telemetry DB
	r := testkeys.Lean(t, chal, "ok_t", "cand-std")
	stdArgs := append([]string{"verify", "--db", candDB, "--telemetry-db", telDB, "--challenge", chal, "--solution", solDir, "--target", "ok_t"}, r.Config.VerifyArgs(r.Track, r.ProblemID)...)
	if c, e := runWithConfig(t.Context(), stdArgs, runConfig{stdout: &out, stderr: &errBuf}); c != 0 || e != nil {
		t.Fatalf("verified candDB run: code=%d err=%v out=%q", c, e, out.String())
	}

	// 2. Archive replay run with candidate DB + telemetry DB
	k := testkeys.New(t)
	snap, err := novelty.ResolveTargetSnapshot(chal, novelty.Lean)
	if err != nil {
		t.Fatal(err)
	}
	archPath := filepath.Join(tmp, "cand_arch.json")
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
	archArgs := append([]string{"verify", "--db", candDB, "--telemetry-db", telDB, "--challenge", chal, "--solution", solDir, "--target", "ok_t"}, archCfg.VerifyArgs("track0", "cand-arch")...)
	out.Reset()
	if c, e := runWithConfig(t.Context(), archArgs, runConfig{stdout: &out, stderr: &errBuf}); c != 0 || e != nil {
		t.Fatalf("archive candDB run: code=%d err=%v out=%q", c, e, out.String())
	}
}
