package paper

import (
	"fmt"
	"slices"
	"strings"
)

// Bindings start *after* their types/initializers. Recording intervals rather
// than deleting names from a declaration-wide word set preserves a global use
// in `let h := h`, before an intro, or in a sibling proof branch.
type localBinding struct {
	name string
	end  int
}

type leanBindings struct {
	ts     []leanToken
	stop   int
	heads  map[int]bool
	ignore map[int]bool
	begin  map[int][]localBinding
}

func binderGroup(s string) bool { return s == "(" || s == "{" || s == "⦃" || s == "[" }

// Bare type-class arguments [Group G] introduce no source name; [g : Group G]
// binds g. Never bind the names on the type side of a colon.
func binderNames(ts []leanToken, start, end int, instance bool) []int {
	var names []int
	for i := start; i < end; i++ {
		if ts[i].text == ":" {
			return names
		}
		if !ts[i].ident {
			break
		}
		names = append(names, i)
	}
	if instance {
		return nil
	}
	return names
}

func (b *leanBindings) bind(i, start, end int) {
	if b.ts[i].text == "_" {
		return
	}
	b.ignore[i] = true
	if start < end {
		b.begin[start] = append(b.begin[start], localBinding{b.ts[i].text, end})
	}
}

func (b *leanBindings) group(i, end int) {
	close := b.ts[i].mate
	for _, j := range binderNames(b.ts, i+1, close, b.ts[i].text == "[") {
		b.bind(j, close+1, end)
	}
}

func (b *leanBindings) pattern(first, last, start, end int) {
	for i := first; i < last; i++ {
		t := b.ts[i]
		if t.text == ":" {
			break
		}
		if t.ident && t.text != "rfl" && t.text != "with" {
			b.bind(i, start, end)
		}
	}
}

// The minimum continuation column is the first tactic's column, except
// after an inline `by`: its body must be deeper than the enclosing line.
func (b *leanBindings) scopeIndent(i int) int {
	j := i
	for j > 0 && !b.ts[j].first && b.ts[j-1].text != "·" {
		j--
		if b.ts[j].text == "by" && b.ts[j].depth == b.ts[i].depth {
			for j > 0 && !b.ts[j].first && b.ts[j-1].text != "·" {
				j--
			}
			return b.ts[j].column + 1
		}
	}
	return b.ts[j].column
}

// A sibling bullet, a dedent, or the closing delimiter terminates a tactic
// scope. A semicolon separates steps *within* that scope, not sibling scopes.
func (b *leanBindings) scopeEnd(i int) int {
	t := b.ts[i]
	indent := b.scopeIndent(i)
	for j := i + 1; j < b.stop; j++ {
		u := b.ts[j]
		if u.depth < t.depth {
			return j
		}
		// A nested group's closing delimiter shares its opener's depth.
		if u.depth != t.depth || u.mate >= 0 && u.mate < j {
			continue
		}
		if u.first && u.column < indent || u.text == "·" && u.column <= indent {
			return j
		}
	}
	return b.stop
}

func (b *leanBindings) stepEnd(i, stop int) int {
	t := b.ts[i]
	for j := i + 1; j < stop; j++ {
		u := b.ts[j]
		if u.depth < t.depth {
			return j
		}
		if u.depth > t.depth {
			continue
		}
		if u.text == ";" || u.text == "<;>" || u.text == "·" || u.first && u.column <= t.column {
			return j
		}
	}
	return stop
}

func (b *leanBindings) localValue(i int) {
	ts := b.ts
	end := b.scopeEnd(i)
	step := b.stepEnd(i, end)
	start := step
	// `let x := rhs in expr` has a body on the very same line.
	if ts[i].text == "let" {
		for j := i + 1; j < step; j++ {
			if ts[j].depth == ts[i].depth && ts[j].text == "in" {
				start = j + 1
				end = step
				break
			}
		}
	}
	if i+1 >= step {
		return
	}
	if ts[i].text == "obtain" || ts[i+1].text == "⟨" {
		last := i + 1
		for last < step && ts[last].text != ":=" && ts[last].text != "←" {
			last++
		}
		b.pattern(i+1, last, start, end)
		return
	}
	if !ts[i+1].ident {
		return
	}
	b.bind(i+1, start, end)
	for j := i + 2; j < step && binderGroup(ts[j].text); j = ts[j].mate + 1 {
		b.group(j, step)
	}
}

func (b *leanBindings) intro(i int) {
	end := b.scopeEnd(i)
	step := b.stepEnd(i, end)
	start := i + 1
	if b.ts[i].text == "rcases" || b.ts[i].text == "cases" {
		for start < step && b.ts[start].text != "with" {
			start++
		}
		start++
	}
	b.pattern(start, step, step, end)
}

func binderSeparator(word string) string {
	switch word {
	case "fun", "λ":
		return "=>"
	case "∀", "forall", "∃", "exists":
		return ","
	}
	return ""
}

func (b *leanBindings) termBinder(i, stop int, sep string) {
	ts := b.ts
	depth := ts[i].depth
	mid := i + 1
	for ; mid < stop; mid++ {
		t := ts[mid]
		if t.depth < depth || t.depth == depth && (t.text == ":=" || t.text == ";") {
			return
		}
		if t.depth == depth && (t.text == sep || sep == "=>" && t.text == "↦") {
			break
		}
	}
	if mid == stop {
		return
	}
	end := stop
	pending := 0
	tacticBody := mid+1 < stop && ts[mid+1].text == "by"
	indent := ts[i].column
	for j := i; j > 0 && !ts[j].first; j-- {
		indent = ts[j-1].column
	}
	for j := mid + 1; j < stop; j++ {
		t := ts[j]
		if t.depth > depth {
			continue
		}
		if tacticBody {
			// All steps of `fun x => by ...` are still under the lambda.
			if t.depth < depth || t.first && t.column <= indent {
				end = j
				break
			}
			continue
		}
		if t.depth == depth && binderSeparator(t.text) == "," {
			pending++
		}
		if t.text == "," && pending > 0 {
			pending--
			continue
		}
		if t.depth < depth || t.text == "," || t.text == ";" || t.text == "<;>" || t.text == ":=" || b.heads[j] && t.first {
			end = j
			break
		}
	}
	for j := i + 1; j < mid; {
		if binderGroup(ts[j].text) {
			b.group(j, end)
			j = ts[j].mate + 1
			continue
		}
		if ts[j].text == "⟨" {
			b.pattern(j+1, ts[j].mate, mid+1, end)
			j = ts[j].mate + 1
			continue
		}
		if !ts[j].ident {
			break
		}
		b.bind(j, mid+1, end)
		j++
	}
}

func (d *leanSyntax) bindings(heads map[int]bool) leanBindings {
	ts := d.module.tokens
	b := leanBindings{ts: ts, stop: d.stop, heads: heads, ignore: map[int]bool{}, begin: map[int][]localBinding{}}
	for j := d.params; j < d.typ; j = ts[j].mate + 1 {
		b.group(j, d.stop)
	}
	for i := d.params; i < d.stop; i++ {
		word := ts[i].text
		if sep := binderSeparator(word); sep != "" && !heads[i] {
			stop := d.stop
			if i < d.value {
				stop = d.value
			}
			b.termBinder(i, stop, sep)
		}
		switch word {
		case "let", "have", "obtain", "suffices":
			b.localValue(i)
		case "intro", "intros", "rintro", "rcases", "cases":
			if heads[i] {
				b.intro(i)
			}
		case "by_cases", "by_contra":
			if heads[i] && i+1 < d.stop && ts[i+1].ident && (word == "by_contra" || i+2 < d.stop && ts[i+2].text == ":") {
				b.bind(i+1, b.stepEnd(i, d.stop), b.scopeEnd(i))
			}
		}
	}
	return b
}

// Ignore dots inside «quoted.names» when traversing namespaces or projections.
func nameDots(s string) (first, last int) {
	first, last = -1, -1
	quoted := false
	for i, r := range s {
		switch r {
		case '«':
			quoted = true
		case '»':
			quoted = false
		case '.':
			if !quoted {
				if first < 0 {
					first = i
				}
				last = i
			}
		}
	}
	return first, last
}

func parentName(s string) string {
	if _, i := nameDots(s); i >= 0 {
		return s[:i]
	}
	return ""
}

// Syntactic references are confined to the import closure. A protected name
// cannot be introduced by open; a private declaration never enters an import.
type leanIndex struct {
	decls   map[string]*leanSyntax
	imports map[*leanModule]map[*leanModule]bool
}

func (idx leanIndex) visible(d *leanSyntax, name string, opened bool) bool {
	x := idx.decls[name]
	if x == nil || x == d || opened && x.Visibility == "protected" {
		return false
	}
	if x.module != d.module {
		return x.Visibility != "private" && idx.imports[d.module][x.module]
	}
	return x.params < d.params || x.scope.mutual != 0 && x.scope.mutual == d.scope.mutual
}

func (idx leanIndex) resolve(d *leanSyntax, word string) (string, error) {
	for ; word != ""; word = parentName(word) {
		for ns := d.scope.namespace; ; ns = parentName(ns) {
			candidate := qualify(ns, word)
			if idx.visible(d, candidate, false) {
				return candidate, nil
			}
			if ns == "" {
				break
			}
		}
		if strings.HasPrefix(word, "_root_.") {
			continue
		}
		match := ""
		for _, o := range d.scope.opens {
			if len(o.only) > 0 && !slices.Contains(o.only, word) || slices.Contains(o.hiding, word) {
				continue
			}
			for ns := d.scope.namespace; ; ns = parentName(ns) {
				candidate := qualify(qualify(ns, o.name), word)
				if idx.visible(d, candidate, true) {
					if match != "" && candidate != match {
						return "", fmt.Errorf("ambiguous reference %s in %s", word, d.Name)
					}
					match = candidate
					break
				}
				if ns == "" {
					break
				}
			}
		}
		if match != "" {
			return match, nil
		}
	}
	return "", nil
}

func (idx leanIndex) link(d *leanSyntax, m *TacticMetrics) error {
	b := d.bindings(d.tactics(m))
	shadow := map[string]int{}
	for _, v := range d.scope.variables {
		shadow[v] = d.stop
	}
	seen := map[string]bool{}
	d.Dependencies = []string{}
	for i := d.params; i < d.stop; i++ {
		for _, local := range b.begin[i] {
			shadow[local.name] = max(shadow[local.name], local.end)
		}
		t := b.ts[i]
		if t.text == "{" && b.ts[i-1].text == "." {
			i = t.mate // universe application, not a term reference
			continue
		}
		if b.ts[i-1].text == "(" && i+1 < d.stop && b.ts[i+1].text == ":=" {
			continue // named argument label
		}
		if !t.ident || b.ignore[i] || b.heads[i] || !validName(t) || b.ts[i-1].text == "." {
			continue
		}
		first := t.text
		if dot, _ := nameDots(first); dot >= 0 {
			first = first[:dot]
		}
		if shadow[first] > i {
			continue
		}
		name, err := idx.resolve(d, t.text)
		if err != nil {
			return err
		}
		if name != "" && !seen[name] {
			d.Dependencies = append(d.Dependencies, name)
			seen[name] = true
		}
	}
	slices.Sort(d.Dependencies)
	return nil
}
