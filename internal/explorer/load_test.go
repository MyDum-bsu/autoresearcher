package explorer

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"autoresearcher/internal/v6/verifier"
)

const challenge = `namespace Challenge
def sample : Prop := True
end Challenge
`
const solution = `namespace Solution.Main
/- theorem hidden : False := by sorry -/
lemma helper : True := by
  trivial
-- Another comment
theorem sample : Challenge.sample := by
  exact helper
end Solution.Main
`

func save(t *testing.T, dir, path, text string) {
	t.Helper()
	file := filepath.Join(dir, path)
	if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func example(t *testing.T, dir string, alter func(*verifier.Receipt)) {
	t.Helper()
	save(t, dir, "Challenge.lean", challenge)
	save(t, dir, "Solution/Main.lean", solution)
	r := verifier.Receipt{
		SchemaVersion: "ar-v6.audit.v1", Status: "verified", TargetDecl: "sample", ChallengeDecl: "Challenge.sample",
		ChallengePath: "Challenge.lean", ChallengeSHA256: digest([]byte(challenge)), LeanVersion: "Lean 4 (fixture)",
		ResolvedGoalDecl: "Challenge.sample", ResolvedProofDecl: "Solution.Main.sample",
		Axioms: []string{}, ComparatorPass: true, SandboxEnforced: true, SandboxBackend: "bwrap-unshare-net", LeancheckerPass: true,
		SolutionFiles: []verifier.FileDigest{{Path: "Solution/Main.lean", SHA256: digest([]byte(solution)), LOC: 8}},
	}
	if alter != nil {
		alter(&r)
	}
	b, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	save(t, dir, "audit-receipt.json", string(b))
}

func TestBundle(t *testing.T) {
	dir := t.TempDir()
	example(t, dir, nil)
	save(t, dir, "showcase.json", `{"title":"</script><script>attack()</script>","formula":"x^2","chart":{"title":"Illustration","source":"Synthetic fixture","prior":"A","current":"B","points":[{"label":"1","prior":2,"current":1}]}}`)
	doc, err := load(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	p := doc.Proofs[0]
	if len(p.Nodes) != 2 || p.Target != 1 || len(p.Nodes[1].Deps) != 1 || p.Nodes[1].Deps[0] != 0 || p.Nodes[1].Source != "theorem sample : Challenge.sample := by\n  exact helper" || p.Nodes[0].Line != 3 {
		t.Fatalf("%+v", p)
	}
	file, err := Generate(dir, filepath.Join(t.TempDir(), "preview"), "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "</script><script>attack") || !strings.Contains(string(b), `<svg id="chart"`) || strings.Contains(string(b), dir) {
		t.Fatal("unsafe or incomplete HTML")
	}
	save(t, dir, "Solution/Main.lean", solution+"-- stale")
	if _, err := load(dir, ""); err == nil {
		t.Fatal("accepted stale proof")
	}
}

func TestInvalidEvidence(t *testing.T) {
	for _, mutate := range []func(*verifier.Receipt){
		func(r *verifier.Receipt) { r.LeancheckerPass = false },
		func(r *verifier.Receipt) { r.SorryCount = 1 },
		func(r *verifier.Receipt) { r.Axioms = []string{"sorryAx"} },
		func(r *verifier.Receipt) { r.SandboxBackend = "none" },
		func(r *verifier.Receipt) { r.ResolvedProofDecl = "Solution.fake" },
		func(r *verifier.Receipt) { r.ChallengeSHA256 = "bad" },
		func(r *verifier.Receipt) { r.SolutionFiles[0].Path = "../Main.lean" },
	} {
		dir := t.TempDir()
		example(t, dir, mutate)
		if _, err := load(dir, ""); err == nil {
			t.Fatal("accepted invalid receipt")
		}
	}
}

func TestPaperLedger(t *testing.T) {
	root := t.TempDir()
	example(t, filepath.Join(root, "research/v6/example"), nil)
	dir := filepath.Join(root, "papers", "test")
	save(t, dir, "paper.tex", `\title{A sample}
\author{}
A & \texttt{`+digest([]byte(challenge))[:12]+`} & 8`)
	doc, err := load(dir, "")
	if err != nil || len(doc.Proofs) != 1 || doc.Title != "A sample" {
		t.Fatal(doc.Title, err)
	}
	save(t, dir, "paper.tex", `A & \texttt{ffffffffffff} & 8`)
	if _, err := load(dir, ""); err == nil {
		t.Fatal("accepted missing receipt")
	}
}
