package explorer

import (
	"regexp"
	"strings"

	"autoresearcher/internal/v6/verifier"
)

type Node struct {
	Name   string
	Kind   string
	File   string
	Line   int
	Source string
	Deps   []int
}

var declaration = regexp.MustCompile(`^(?:@\[[^]]+\]\s+)?(?:(?:noncomputable|private|protected|local|scoped)\s+)*(theorem|lemma|def|abbrev|structure|inductive)\s+([\pL\pN_'.]+)`)
var identifier = regexp.MustCompile(`[\pL_][\pL\pN_'.]*`)

// Work on a comment-free copy, but slice the original lines for the inspector.
func declarations(file, src string) []Node {
	raw := strings.Split(src, "\n")
	clean := strings.Split(verifier.StripLeanCommentsAndStrings(src), "\n")
	var nodes []Node
	var scope []string
	namespace := ""
	start := -1
	finish := func(end int) {
		if start < 0 {
			return
		}
		for end > start+1 && strings.TrimSpace(clean[end-1]) == "" {
			end--
		}
		nodes[len(nodes)-1].Source = strings.Join(raw[start:end], "\n")
		start = -1
	}
	for i, line := range clean {
		if strings.TrimSpace(line) == "" || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		fields := strings.Fields(line)
		m := declaration.FindStringSubmatch(line)
		if m != nil {
			finish(i)
			name := m[2]
			if namespace != "" {
				name = namespace + "." + name
			}
			nodes = append(nodes, Node{Name: name, Kind: m[1], File: file, Line: i + 1, Deps: []int{}})
			start = i
			continue
		}
		switch fields[0] {
		case "namespace", "section", "noncomputable":
			finish(i)
			scope = append(scope, namespace)
			if fields[0] == "namespace" && len(fields) > 1 {
				namespace = strings.TrimPrefix(namespace+"."+fields[1], ".")
			}
		case "end":
			finish(i)
			if len(scope) > 0 {
				namespace = scope[len(scope)-1]
				scope = scope[:len(scope)-1]
			}
		case "set_option", "open", "variable", "include", "omit", "attribute", "instance", "example", "notation", "export":
			finish(i)
		default:
			if strings.HasPrefix(line, "#") || strings.HasPrefix(line, "@[") {
				finish(i)
			}
		}
	}
	finish(len(clean))
	return nodes
}

// These are source references, not a kernel dependency trace. Leave ambiguous
// short names unresolved and discard back edges (e.g. shadowed local names).
func link(nodes []Node) {
	aliases := map[string]int{}
	for i, n := range nodes {
		for name := n.Name; name != ""; {
			if _, ok := aliases[name]; ok {
				aliases[name] = -1
			} else {
				aliases[name] = i
			}
			_, name, _ = strings.Cut(name, ".")
		}
	}
	state := make([]uint8, len(nodes))
	var visit func(int)
	visit = func(i int) {
		state[i] = 1
		seen := map[int]bool{}
		for _, word := range identifier.FindAllString(verifier.StripLeanCommentsAndStrings(nodes[i].Source), -1) {
			j, ok := aliases[word]
			if !ok || j < 0 || state[j] == 1 || seen[j] {
				continue
			}
			if nodes[i].File == nodes[j].File && nodes[j].Line >= nodes[i].Line {
				continue
			}
			seen[j] = true
			if state[j] == 0 {
				visit(j)
			}
			nodes[i].Deps = append(nodes[i].Deps, j)
		}
		state[i] = 2
	}
	for i := range nodes {
		if state[i] == 0 {
			visit(i)
		}
	}
}
