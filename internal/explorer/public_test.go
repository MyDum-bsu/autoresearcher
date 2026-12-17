package explorer

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	"autoresearcher/internal/v6/verifier"
)

func TestParseLeanSourceGraph(t *testing.T) {
	files := fstest.MapFS{
		"A.lean": {Data: []byte("namespace A\ndef x := 1\ndef y := x -- z\nend A\n")},
		"B.lean": {Data: []byte("namespace B\ndef x := 2\nlemma z : True := by\n  have q := A.x\n  have s := \"A.y\"\n  trivial\ndef w := x\nend B")},
	}
	paths := []string{"A.lean", "B.lean"}
	got, err := ParseLeanSourceGraph(files, paths)
	if err != nil {
		t.Fatal(err)
	}
	var want []Node
	for _, name := range paths {
		want = append(want, declarations(name, string(files[name].Data))...)
	}
	link(want)
	if !reflect.DeepEqual(got, want) || len(got) != 5 || !reflect.DeepEqual(got[3].Deps, []int{0}) || len(got[4].Deps) != 0 {
		t.Fatalf("source reference guarantees lost: %+v", got)
	}
	for _, name := range []string{"/A.lean", "../A.lean", "A.lean/../B.lean", "A.txt", "%2e%2e/A.lean", "A\\B.lean", "missing.lean", "."} {
		if _, err := ParseLeanSourceGraph(files, []string{name}); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
	if _, err := ParseLeanSourceGraph(files, []string{"A.lean", "A.lean"}); err == nil {
		t.Fatal("accepted duplicate")
	}
}

func TestSourceRootConfinement(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "Outside.lean")
	if err := os.WriteFile(outside, []byte("def x := 1"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "A.lean")); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := ParseLeanSourceGraph(root.FS(), []string{"A.lean"}); err == nil {
		t.Fatal("followed a symlink outside root")
	}
	if _, _, err := ReadVerifiedProof(root, []byte(`{"challenge_path":"../Challenge.lean","sorry_count":0}`)); err == nil {
		t.Fatal("accepted receipt path traversal")
	}
}

func TestReadVerifiedProofUsesBoundSources(t *testing.T) {
	dir := t.TempDir()
	bound := filepath.Join(dir, "controls", "example")
	example(t, bound, func(r *verifier.Receipt) { r.ChallengePath = "controls/example/Challenge.lean" })
	receipt, err := os.ReadFile(filepath.Join(bound, "audit-receipt.json"))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	p, source, err := ReadVerifiedProof(root, receipt)
	if err != nil || source != "controls/example" || p.Target != 1 || p.ReceiptSHA != digest(receipt) {
		t.Fatalf("valid receipt rejected or misbound: %+v %q %v", p, source, err)
	}
	for _, test := range []struct{ old, replacement string }{
		{"controls/example", "controls/%2e%2e/example"},
		{"controls/example", "missing"},
		{"Solution/Main.lean", "Solution/../Main.lean"},
		{"Solution/Main.lean", "Solution/Other.lean"},
		{"Solution/Main.lean", "Solution/Main.txt"},
		{`"sorry_count":0`, `"sorry_count":null`},
		{`"leanchecker_pass":true`, `"leanchecker_pass":false`},
	} {
		changed := bytes.Replace(receipt, []byte(test.old), []byte(test.replacement), 1)
		if _, _, err := ReadVerifiedProof(root, changed); err == nil {
			t.Errorf("accepted modified receipt field %q", test.replacement)
		}
	}
	// Even an identical source outside the root cannot be substituted for
	// either the challenge or its proof.
	for _, name := range []string{"Solution/Main.lean", "Challenge.lean"} {
		f := filepath.Join(bound, name)
		other := filepath.Join(t.TempDir(), filepath.Base(name))
		if err := os.Rename(f, other); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(other, f); err != nil {
			t.Fatal(err)
		}
		if _, _, err := ReadVerifiedProof(root, receipt); err == nil {
			t.Errorf("followed %s outside the archive", name)
		}
		if err := os.Rename(other, f); err != nil {
			t.Fatal(err)
		}
	}
	save(t, bound, "Solution/Main.lean", solution+"-- changed after indexing\n")
	if _, _, err := ReadVerifiedProof(root, receipt); err == nil {
		t.Fatal("accepted a stale solution digest")
	}
}
