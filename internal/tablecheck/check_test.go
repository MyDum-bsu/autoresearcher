package tablecheck

import (
	"context"
	"encoding/json"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func fixture(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("testdata/star_convex_p3.tex")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
func TestStarConvex(t *testing.T) {
	tex := fixture(t)
	m := StarConvex()
	raw, _ := json.Marshal(m)
	m, err := Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err = Check(tex, m); err != nil {
		t.Fatal(err)
	}
	if len(m.Tables[0].Cells) != 40 || !strings.Contains(tex, "22.25") {
		t.Fatal("missing horizons or boundary")
	}
	v, _ := a3(7).Rat(nil)
	if v.FloatString(8) != "22.24507584" {
		t.Fatal(v.FloatString(60))
	}
	// N=2, kappa=1: 2*(w + sqrt(1-w)*0 + sqrt(w*w)) = 4*w.
	// Thus (value/2)^3=(8/5)^4, an independent exact precision check.
	a, _ := recA(1, 1, 2).Rat(nil)
	cube := new(big.Rat).Mul(a, a)
	cube.Mul(cube, a)
	d := cube.Sub(cube, big.NewRat(4096, 625))
	tol, _ := new(big.Rat).SetString("1e-50")
	if d.Abs(d).Cmp(tol) >= 0 {
		t.Fatal(d)
	}
}
func TestImmutableTuples(t *testing.T) {
	for _, mutate := range []func(*Table){func(tab *Table) { tab.Cells = append(tab.Cells[:2], tab.Cells[3:]...) }, func(tab *Table) { tab.Cells[2].Abs = "100" }, func(tab *Table) { tab.Cells = append(tab.Cells, tab.Cells[0]) }, func(tab *Table) { tab.Headers[2].Col = 6 }, func(tab *Table) { tab.Skip = append(tab.Skip, "7") }} {
		m := StarConvex()
		mutate(&m.Tables[0])
		raw, _ := json.Marshal(m)
		got, err := Decode(raw)
		if err == nil && Check(fixture(t), got) == nil {
			t.Fatal("accepted altered producer")
		}
	}
	for _, s := range []string{`{"producer":"x","producer":"y"}`, `{"command":"false"}`, `{} {}`} {
		if _, err := Decode([]byte(s)); err == nil {
			t.Fatal(s)
		}
	}
}
func TestSwappedHeadersAndMalformedRows(t *testing.T) {
	tex := fixture(t)
	for _, s := range []string{strings.NewReplacer("Thm A2", "Thm A3", "Thm A3", "Thm A2").Replace(tex), strings.Replace(tex, "22.25", `\input{22.25}`, 1), strings.Replace(tex, "22.25", "22.25 &", 1), strings.Replace(tex, " 7 &", " 5 &", 1)} {
		if err := Check(s, StarConvex()); err == nil {
			t.Fatal("accepted malformed table")
		}
	}
}
func TestTolerances(t *testing.T) {
	for _, tt := range []struct {
		a, e string
		r    Rule
		ok   bool
	}{{"1.005", "1", Rule{}, true}, {"1.0050001", "1", Rule{}, false}, {"810.0", "810", Rule{Mode: "exact_int"}, false}, {"1.0", "1", Rule{Mode: "exact_str"}, false}, {"1.01", "1", Rule{Mode: "rel", Rel: "0.01"}, true}, {"1.01", "1", Rule{Mode: "both", Rel: "0.01"}, false}, {"0", "0", Rule{Mode: "rel", Rel: "0.1"}, false}, {"1", "1", Rule{Abs: "-0"}, false}} {
		if matches(tt.a, tt.e, tt.r) != tt.ok {
			t.Fatal(tt)
		}
	}
}
func TestScalarScope(t *testing.T) {
	m := Metrics{Version: "ar.metrics.v1", Producer: "reference", Digest: strings.Repeat("1", 64), Scalars: []Scalar{{Name: "total", Type: "comment_tag", Anchor: "total", Value: "810", Rule: Rule{Mode: "exact_int"}}}}
	for _, line := range []string{"1810", "810.5", "-810", "810e3", "810.0", "810,500", "1,810", "810/2", "2/810", "810^2", "2^810", "810 810", "other % 810", "other\n\n810", "other % @metric:total"} {
		if err := Check("% @metric:total\n"+line, m); err == nil {
			t.Fatal(line)
		}
	}
	if Check("Wrong % @metric:total\n810", m) == nil {
		t.Fatal("cross-line leak")
	}
	for _, s := range []string{"810 % @metric:total", "810, exactly % @metric:total", "% @metric:total\n\n% comment\nCount: 810."} {
		if err := Check(s, m); err != nil {
			t.Fatal(err)
		}
	}
}
func TestMakeIsolatedParent(t *testing.T) {
	if os.Getenv("AR_TABLE_PARENT") != "" {
		t.Fatal("recursive make regression")
	}
	dir := t.TempDir()
	root := "../.."
	for _, name := range []string{"go.mod", "go.sum", "Makefile", "cmd/autoresearcher", "internal", "verification/lean/lean-toolchain"} {
		err := filepath.WalkDir(filepath.Join(root, name), func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				if strings.HasPrefix(entry.Name(), ".") {
					return filepath.SkipDir
				}
				return nil
			}
			if !entry.Type().IsRegular() || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(root, path)
			to := filepath.Join(dir, rel)
			if err := os.MkdirAll(filepath.Dir(to), 0700); err != nil {
				return err
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(to, b, 0600)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	makefile, _ := os.ReadFile(filepath.Join(dir, "Makefile"))
	for _, target := range []string{"verify-offline", "verify-all"} {
		if !regexp.MustCompile(`(?m)^` + target + `:[^\n]*\bverify-tables\b`).Match(makefile) {
			t.Fatal(target)
		}
	}
	run := func(target string) (string, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "make", target)
		cmd.Dir = dir
		env := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + os.Getenv("HOME"), "AR_TABLE_PARENT=1"}
		for _, k := range []string{"GOTMPDIR", "TMPDIR", "GOROOT", "GOMODCACHE", "GOCACHE", "GOPATH"} {
			if v := os.Getenv(k); v != "" {
				env = append(env, k+"="+v)
			}
		}
		cmd.Env = env
		b, err := cmd.CombinedOutput()
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		return string(b), err
	}
	if out, err := run("verify-tables"); err != nil || !strings.Contains(out, "TABLE CHECK OK") {
		t.Fatal(err, out)
	}
	corrupt := fixture(t)
	for i, v := range []string{"4.00", "7.00", "10.50", "17.50", "24.75", "36.00", "55.00", "74.00", "152.00", "227.07"} {
		old := []string{"2.00", "4.83", "8.03", "14.96", "22.25", "33.48", "52.62", "72.01", "150.56", "229.73"}[i]
		if i == 0 {
			corrupt = strings.Replace(corrupt, "4.5616 &   2.00", "4.5616 &   "+v, 1)
		} else {
			corrupt = strings.Replace(corrupt, old, v, 1)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "internal/tablecheck/testdata/star_convex_p3.tex"), []byte(corrupt), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := run("verify-offline")
	if err == nil {
		t.Fatal("accepted bad A3")
	}
	for _, s := range []string{"tab:pep", "N=1", "A3", "expected", "actual 4.00"} {
		if !strings.Contains(out, s) {
			t.Fatal(out)
		}
	}
}
