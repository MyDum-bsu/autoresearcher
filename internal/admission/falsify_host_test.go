//go:build host_lean

package admission_test

import (
	"bytes"
	"os"
	"testing"

	"autoresearcher/internal/admission"
	"autoresearcher/internal/admission/testdata/runfixture"
	"autoresearcher/internal/cli"
	"autoresearcher/internal/novelty"
	"autoresearcher/internal/v6/tracks"
)

// Host integration: the full scientific checkout has SymPy, PyYAML and pypdf.
// Exercise all 14 real registry witnesses, T1-T7 and the general exact checks.
func TestHostFalsifyAndAdmit(t *testing.T) {
	r := runfixture.New(t)
	if err := os.Remove(r.Path(admission.ReceiptPath)); err != nil {
		t.Fatal(err)
	}
	repo, err := tracks.FindRepoRoot("")
	if err != nil {
		t.Fatal(err)
	}
	var out, diagnostics bytes.Buffer
	common := []string{"--run-dir", r.Dir, "--clearance-policy", r.K.Config.PolicyPath, "--json"}
	args := append([]string{"falsify-run", "--sweep-key", r.SweepKey, "--repo-root", repo}, common...)
	if code := cli.Run(t.Context(), args, &out, &diagnostics); code != 0 {
		t.Fatalf("falsify-run: %d %s", code, diagnostics.String())
	}
	data, err := os.ReadFile(r.Path(admission.ReceiptPath))
	var receipt admission.Receipt
	if err != nil || !bytes.Equal(data, bytes.TrimSpace(out.Bytes())) || novelty.Decode(data, &receipt) != nil || !receipt.SelfTestRefuted || receipt.CheckedPoints != 10 {
		t.Fatal("invalid signed receipt", err)
	}
	out.Reset()
	if code := cli.Run(t.Context(), append([]string{"admit"}, common...), &out, &diagnostics); code != 0 {
		t.Fatalf("admit: %d %s %s", code, diagnostics.String(), out.String())
	}
	card := evaluate(t, r, admission.Admitted)
	if err := admission.CheckScorecard(r.Dir, card); err != nil {
		t.Fatal(err)
	}
}
