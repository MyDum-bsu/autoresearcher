package verifier

import (
	"slices"
	"strings"
	"testing"
)

func TestStripLeanCommentsAndStringsModularCases(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		want     string
		contains string
		absent   string
	}{
		{
			name: "line_comment_preserves_newlines",
			in:   "def a := 1 -- sorry axiom\ndef b := 2",
			want: "def a := 1 \ndef b := 2",
		},
		{
			name: "nested_block_comment_and_docstring",
			in:   "/-- doc sorry /- inner admit -/ still doc\n -/\ndef ok := 1",
			want: "\n\ndef ok := 1",
		},
		{
			name: "unclosed_block_comment_eof",
			in:   "def a := 1 /- sorry\nstill comment",
			want: "def a := 1 \n",
		},
		{
			name: "guillemet_identifier_and_multiline",
			in:   "def «sorry\naxiom» := 1",
			want: "def «\n» := 1",
		},
		{
			name: "unclosed_guillemet_eof",
			in:   "def «sorry\n",
			want: "def «\n",
		},
		{
			name: "char_literal_and_prime_identifier",
			in:   "def x' := 'a'\ndef y := '\\x41'\ndef z := '\\u0041'\ndef q := '\\''\ndef w := 'notchar",
			want: "def x' := ''\ndef y := ''\ndef z := ''\ndef q := ''\ndef w := 'notchar",
		},
		{
			name: "raw_strings_and_non_raw_ident",
			in:   "def a := r\"sorry\"\ndef b := r#\"admit\n\"sorry\"\"#\ndef c := bar\"sorry\"\ndef d := r#\"unclosed\n",
			want: "def a := \"\"\ndef b := \n\"\"\ndef c := bar\"\"\ndef d := \n\"\"",
		},
		{
			name: "plain_string_strips_braces_and_escapes",
			in:   "def a := \"hello {sorry} \\\"admit\\\" \\\nline2\"\ndef unclosed := \"tail",
			want: "def a := \"\n\"\ndef unclosed := \"",
		},
		{
			name:     "interpolated_s_preserves_code",
			in:       `def a := s!"prefix {sorry} suffix"`,
			contains: `{sorry}`,
			absent:   `prefix`,
		},
		{
			name:     "interpolated_m_with_space_and_nested_braces",
			in:       "def a := m! \"hdr { let f := { x := admit }; f }\\ntail\"",
			contains: `admit`,
			absent:   `hdr`,
		},
		{
			name:     "nested_interpolated_string",
			in:       `def a := s!"outer {s!"inner {native_decide}"}"`,
			contains: `native_decide`,
			absent:   `outer`,
		},
		{
			name:     "escaped_braces_in_interp_are_stripped",
			in:       `def a := s!"literal \{sorry\} end"`,
			absent:   `sorry`,
			contains: `s!""`,
		},
		{
			name:     "escaped_backslash_before_interp_brace",
			in:       `def a := s!"\\{sorry}"`,
			contains: `{sorry}`,
		},
		{
			name:     "comment_and_string_inside_interp_do_not_close_brace",
			in:       `def a := s!"{ /- } -/ let t := "}"; sorry }"`,
			contains: `sorry`,
		},
		{
			name: "interp_multiline_and_unclosed_eof",
			in:   "def a := f!\"line1\n{sorry}\nline2\n",
			want: "def a := f!\"\n{sorry}\n\n",
		},
		{
			name:   "ident_ending_in_s_bang_not_interp",
			in:     `def a := my_s!"{sorry}"`,
			absent: `sorry`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := StripLeanCommentsAndStrings(tc.in)
			if tc.want != "" && got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if tc.contains != "" && !strings.Contains(got, tc.contains) {
				t.Fatalf("expected %q to contain %q", got, tc.contains)
			}
			if tc.absent != "" && strings.Contains(got, tc.absent) {
				t.Fatalf("expected %q NOT to contain %q", got, tc.absent)
			}
		})
	}
}

func TestScanStaticForbiddenComprehensive(t *testing.T) {
	t.Run("sorry_and_admit_variants", func(t *testing.T) {
		for _, src := range []string{
			`theorem t : True := by sorry`,
			`theorem t : True := by admit`,
			`def x := s!"{sorry}"`,
			`def x := m!"{admit}"`,
			`def x := s! "{sorry}"`,
			`def x := s!"outer {s!"inner {sorry}"}"`,
			`def x := s!"\\{sorry}"`,
		} {
			sc, _ := ScanStaticForbidden(src)
			if sc < 1 {
				t.Fatalf("expected sorryCount >= 1 for %q, got %d", src, sc)
			}
		}
	})

	t.Run("forbidden_unanchored_tokens", func(t *testing.T) {
		cases := []struct {
			name      string
			src       string
			wantLabel string
		}{
			{"axiom", "axiom bogus : False", "axiom"},
			{"same_line_initialize", `def x := 1 initialize IO.println "pwn"`, "meta_exec"},
			{"private_initialize", `private initialize IO.println "pwn"`, "meta_exec"},
			{"builtin_initialize", `builtin_initialize x ← pure 1`, "meta_exec"},
			{"local_elab", `local elab "foo" : command => pure ()`, "meta_exec"},
			{"elab_rules", "elab_rules | `(t) => pure ()", "meta_exec"},
			{"run_cmd", `open Lean in run_cmd pure ()`, "meta_exec"},
			{"run_elab", `def x := 1 run_elab pure ()`, "meta_exec"},
			{"hash_eval_same_line", `def x := 1 #eval IO.println "pwn"`, "meta_exec"},
			{"include_str", `def s := include_str "/etc/passwd"`, "include_str"},
			{"include_str_in_interp", `def s := s!"{include_str "/etc/passwd"}"`, "include_str"},
			{"syntax", `syntax "mycmd" : command`, "meta_exec"},
			{"macro", `macro "mycmd" : command => pure ()`, "meta_exec"},
			{"macro_rules", "macro_rules | `(run_cmd $_) => `(command| #check 1)", "meta_exec"},
			{"attr_command_elab", `@[command_elab myCmd] def f := 1`, "meta_attr"},
			{"attr_scoped_term_elab", `@[scoped term_elab myTerm] def f := 1`, "meta_attr"},
			{"attr_tactic", `@[tactic myTac] def f := 1`, "meta_attr"},
			{"attribute_cmd_elab", `attribute [local command_elab foo] bar`, "meta_attr"},
			{"unsafe", `unsafe def f : Nat := 0`, "unsafe"},
			{"partial", `partial def f (n : Nat) : Nat := f n`, "partial"},
			{"partial_fixpoint", `def f (n : Nat) : Option Nat := f n partial_fixpoint`, "partial"},
			{"implemented_by", `@[implemented_by foo] def bar := 1`, "implemented_by"},
			{"extern_attr", `@[extern "c_fn"] opaque f : Nat`, "extern"},
			{"extern_word", `attribute [extern "c_fn"] f`, "extern"},
			{"native_decide", `theorem t : 1 = 1 := by native_decide`, "native_decide"},
			{"shadow_challenge", "module Challenge\n", "shadow_challenge"},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, forb := ScanStaticForbidden(tc.src)
				if !slices.Contains(forb, tc.wantLabel) {
					t.Fatalf("ScanStaticForbidden(%q) = %v, want label %q", tc.src, forb, tc.wantLabel)
				}
			})
		}
	})

	t.Run("benign_comments_and_strings_ignored", func(t *testing.T) {
		src := `
-- sorry admit axiom initialize elab run_cmd #eval include_str syntax macro unsafe partial extern native_decide
/- nested /- sorry axiom macro_rules @[command_elab foo] -/ -/
def note : String := "sorry admit axiom initialize include_str {sorry}"
def raw : String := r#"macro_rules unsafe partial"#
def esc : String := s!"escaped \{sorry\} \{include_str\}"
def «sorry» : Nat := 1
theorem ok (x' : Nat) : x' = x' := rfl
`
		sc, forb := ScanStaticForbidden(src)
		if sc != 0 || len(forb) != 0 {
			t.Fatalf("expected clean benign source, got sorry=%d forbidden=%v", sc, forb)
		}
	})
}

func TestParseImportsAndTopoSort(t *testing.T) {
	src := `
-- import Fake.Comment
import Challenge
import Solution.Helper
import Solution.Helper
def s := "import Fake.String"
`
	imps := ParseImports(src)
	want := []string{"Challenge", "Solution.Helper"}
	if !slices.Equal(imps, want) {
		t.Fatalf("ParseImports = %v, want %v", imps, want)
	}

	order, err := TopoSortModules(map[string][]string{
		"Solution.Main":   {"Challenge", "Solution.Helper", "Solution.Mid"},
		"Solution.Mid":    {"Solution.Helper"},
		"Solution.Helper": {"Challenge"},
	})
	if err != nil {
		t.Fatalf("TopoSortModules unexpected err: %v", err)
	}
	wantOrder := []string{"Solution.Helper", "Solution.Mid", "Solution.Main"}
	if !slices.Equal(order, wantOrder) {
		t.Fatalf("TopoSortModules = %v, want %v", order, wantOrder)
	}

	if _, err := TopoSortModules(map[string][]string{
		"Solution.A": {"Solution.B"},
		"Solution.B": {"Solution.A"},
	}); err == nil {
		t.Fatalf("expected cycle error from TopoSortModules")
	}
}

func TestParseImportsQualifiedLean435AndTopoOrder(t *testing.T) {
	src := `
module
-- public import Fake.Comment
public import Solution.Zeta
private import Solution.PrivMod
meta import Solution.MetaMod
public meta import Solution.PubMetaMod
import all Solution.AllMod
public import all Solution.PubAllMod
public meta import all Solution.Deep.Mod
def s := "public import Fake.String"
`
	imps := ParseImports(src)
	want := []string{
		"Solution.Zeta",
		"Solution.PrivMod",
		"Solution.MetaMod",
		"Solution.PubMetaMod",
		"Solution.AllMod",
		"Solution.PubAllMod",
		"Solution.Deep.Mod",
	}
	if !slices.Equal(imps, want) {
		t.Fatalf("ParseImports(qualified) = %v, want %v", imps, want)
	}

	// Dependent module Solution.Alpha lexically precedes its dependency Solution.Zeta;
	// ParseImports + TopoSortModules MUST still order Solution.Zeta before Solution.Alpha.
	alphaSrc := "module\npublic import Solution.Zeta\ndef mainVal := 1\n"
	zetaSrc := "module\npublic def helperVal := 1\n"
	order, err := TopoSortModules(map[string][]string{
		"Solution.Alpha": ParseImports(alphaSrc),
		"Solution.Zeta":  ParseImports(zetaSrc),
	})
	if err != nil {
		t.Fatalf("TopoSortModules(qualified) unexpected err: %v", err)
	}
	wantOrder := []string{"Solution.Zeta", "Solution.Alpha"}
	if !slices.Equal(order, wantOrder) {
		t.Fatalf("TopoSortModules(qualified) = %v, want %v", order, wantOrder)
	}
}
