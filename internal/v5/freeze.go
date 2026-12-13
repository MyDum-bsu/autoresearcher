// Package v5 coordinates an offline, one-card research run. The independent
// maintainer owns the private store and conveys the freeze digest separately.
// The only input a search worker supplies is bounded candidate content.
package v5

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"autoresearcher/internal/v5/lean"
	"autoresearcher/internal/v5/oracle"
	"autoresearcher/internal/v5/review"
	"autoresearcher/internal/v5/search"
)

var idRE = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,95}$`)

type problem struct {
	Version    int             `json:"schema_version"`
	ID         string          `json:"problem_id"`
	Scope      string          `json:"scope"`
	Authors    []string        `json:"authors"`
	Oracle     string          `json:"oracle"`
	Conditions json.RawMessage `json:"conditions"`
	Priority   priority        `json:"priority"`
}

type frozen struct {
	Commit     string         `json:"commit"`
	Problem    problem        `json:"problem"`
	Pin        oracle.Pin     `json:"oracle_pin"`
	Screen     priorityReport `json:"priority"`
	RuntimeSHA string         `json:"runtime_sha256"`
	Authors    []string       `json:"authors"`
	Policy     []byte         `json:"policy_bytes,omitempty"`
	Parent     string         `json:"parent_sha256,omitempty"`
	Reason     string         `json:"reason,omitempty"`
	Changes    []string       `json:"changed_fields,omitempty"`
}

type adapter struct {
	pin    func(context.Context, json.RawMessage) (oracle.Pin, error)
	attack func(context.Context, json.RawMessage) (oracle.Attack, error)
	prove  func(context.Context, json.RawMessage, json.RawMessage) (oracle.Evidence, error)
	verify func(context.Context, json.RawMessage, oracle.Pin, oracle.Evidence) error
}

func (p problem) adapter() (adapter, error) {
	switch p.Oracle {
	case "lean":
		return adapter{lean.Pin, lean.Attack, lean.Prove, lean.Verify}, nil
	case "search":
		return adapter{search.Pin, search.Attack, search.Prove, search.Verify}, nil
	default:
		return adapter{}, errors.New("unsupported oracle")
	}
}

func (p problem) check(ctx context.Context) (oracle.Pin, error) {
	if p.Version != 1 || !idRE.MatchString(p.ID) || strings.TrimSpace(p.Scope) == "" || len(p.Authors) == 0 {
		return oracle.Pin{}, errors.New("expected version 1, problem ID, scope and author provenance")
	}
	for i, author := range p.Authors {
		if !slices.Contains([]string{"human", "deterministic", "openai", "google", "anthropic"}, author) ||
			slices.Contains(p.Authors[:i], author) {
			return oracle.Pin{}, errors.New("ambiguous author provenance")
		}
	}
	a, err := p.adapter()
	if err != nil {
		return oracle.Pin{}, err
	}
	pin, err := a.pin(ctx, p.Conditions)
	if err != nil {
		return oracle.Pin{}, err
	}
	if pin.Statement == "" || pin.Type == "" || oracle.SHA([]byte(pin.Statement)) != pin.StatementSHA256 || !hashRE.MatchString(pin.EnvironmentSHA256) {
		return oracle.Pin{}, errors.New("invalid oracle pin")
	}
	return pin, nil
}

func sameJSON(a, b any) bool {
	x, e1 := json.Marshal(a)
	y, e2 := json.Marshal(b)
	return e1 == nil && e2 == nil && bytes.Equal(x, y)
}

// Return sorted JSON pointer paths. Both sides of every change remain
// addressable by the parent and child digests, including removed conditions.
func changes(a, b frozen) ([]string, error) {
	parse := func(v frozen) (map[string]any, error) {
		v.Parent, v.Reason, v.Changes = "", "", nil
		data, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		dec := json.NewDecoder(bytes.NewReader(data))
		dec.UseNumber()
		var m map[string]any
		if err := dec.Decode(&m); err != nil {
			return nil, err
		}
		return m, nil
	}
	before, err := parse(a)
	if err != nil {
		return nil, err
	}
	after, err := parse(b)
	if err != nil {
		return nil, err
	}
	var out []string
	var diff func(string, any, any)
	diff = func(path string, old, next any) {
		if sameJSON(old, next) {
			return
		}
		left, lok := old.(map[string]any)
		right, rok := next.(map[string]any)
		if lok && rok {
			keys := maps.Clone(left)
			maps.Copy(keys, right)
			for k := range keys {
				key := strings.NewReplacer("~", "~0", "/", "~1").Replace(k)
				diff(path+"/"+key, left[k], right[k])
			}
			return
		}
		x, xok := old.([]any)
		y, yok := next.([]any)
		if xok && yok && len(x) == len(y) {
			for i := range x {
				diff(fmt.Sprintf("%s/%d", path, i), x[i], y[i])
			}
			return
		}
		out = append(out, path)
	}
	diff("", before, after)
	slices.Sort(out)
	return out, nil
}

func describe(ctx context.Context, file string) (frozen, error) {
	var f frozen
	data, err := readInput(file)
	if err != nil {
		return f, err
	}
	if err := oracle.Decode(data, &f.Problem); err != nil {
		return f, err
	}
	raw := jsontext.Value(f.Problem.Conditions)
	if err := raw.Format(jsontext.ReorderRawObjects(true)); err != nil {
		return f, err
	}
	f.Problem.Conditions = json.RawMessage(raw)
	f.Pin, err = f.Problem.check(ctx)
	if err != nil {
		return f, err
	}
	f.Screen, err = screen(f.Problem, f.Pin)
	return f, err
}

func (s *ledger) freeze(ctx context.Context, opts options) (Result, error) {
	var result Result
	if s.current != opts.parent || (opts.parent == "") != (strings.TrimSpace(opts.reason) == "") {
		return result, errors.New("a revision requires the current parent pin and a reason")
	}
	if err := checkout(ctx, opts.commit); err != nil {
		return result, err
	}
	f, err := describe(ctx, opts.spec)
	if err != nil {
		return result, err
	}
	if opts.policy != "" {
		f.Policy, err = readInput(opts.policy)
		if err != nil {
			return result, err
		}
		if err := review.ValidatePolicy(f.Policy); err != nil {
			return result, err
		}
	}
	f.Commit = opts.commit
	f.RuntimeSHA, err = runtimePin(ctx, f.Commit)
	if err != nil {
		return result, err
	}
	f.Authors = slices.Clone(f.Problem.Authors)
	var parent frozen
	if opts.parent != "" {
		if err := s.get(opts.parent, &parent); err != nil {
			return result, err
		}
		if f.Problem.ID != parent.Problem.ID {
			return result, errors.New("cannot change the problem ID in one ledger")
		}
		f.Authors = append(f.Authors, parent.Authors...)
		for _, event := range s.events {
			if event.Pin == opts.parent && event.Kind == "REVIEW_RECEIPT" {
				var report signedReview
				if err := s.get(event.Object, &report); err != nil {
					return result, err
				}
				f.Authors = append(f.Authors, report.Authors...)
			}
		}
	}
	slices.Sort(f.Authors)
	f.Authors = slices.Compact(f.Authors)
	if opts.parent != "" {
		f.Parent, f.Reason = opts.parent, opts.reason
		f.Changes, err = changes(parent, f)
		if err != nil || len(f.Changes) == 0 {
			return result, errors.New("empty or invalid revision")
		}
	}
	if err := checkout(ctx, f.Commit); err != nil {
		return result, err
	}
	_, err = s.record("FROZEN", "", f)
	return Result{Status: "FROZEN", OraclePin: &f.Pin, Priority: &f.Screen, ChangedFields: f.Changes}, err
}

func (s *ledger) validate(ctx context.Context, pin string) (frozen, error) {
	var f frozen
	if pin == "" || pin != s.current {
		return f, errors.New("missing or superseded trusted pin")
	}
	if err := s.get(pin, &f); err != nil {
		return f, err
	}
	if err := checkout(ctx, f.Commit); err != nil {
		return f, err
	}
	runtime, err := runtimePin(ctx, f.Commit)
	if err != nil || runtime != f.RuntimeSHA {
		return f, errors.New("calibration runtime changed or unavailable")
	}
	checked, err := f.Problem.check(ctx)
	if err != nil || checked != f.Pin {
		return f, errors.New("statement, type or environment mismatch")
	}
	if len(f.Policy) > 0 {
		if err := review.ValidatePolicy(f.Policy); err != nil {
			return f, err
		}
	}
	return f, nil
}
