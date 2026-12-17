package novelty

import (
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	discoverTool    = `{"name":"discover_papers","inputSchema":{"properties":{"keywords":{"type":"array","items":{"type":"string"}},"question":{"type":"string"},"difficulty":{"type":"number","minimum":1,"maximum":10}}}}`
	lookupTool      = `{"name":"lookup_paper","inputSchema":{"properties":{"query":{"type":"string"}}}}`
	legacyTool      = `{"name":"search_papers","inputSchema":{"properties":{"query":{"type":"string"}}}}`
	alphaQuery      = "adaptive robust optimization"
	alphaSlug       = "2609.world-models-biomedicine-steerability"
	alphaNumericHit = `1. [ID=2609.36275] **Soft Separation for Adaptive Robust Optimization** (https://www.alphaxiv.org/abs/2609.36275?utm_source=alphaxiv-mcp&utm_medium=mcp). Published 2026-09-28 ...`
	alphaSlugHit    = `2. [ID=2609.world-models-biomedicine-steerability] **World Models for Biomedicine** (https://www.alphaxiv.org/abs/2609.world-models-biomedicine-steerability?utm_source=alphaxiv-mcp&utm_medium=mcp)...`
	alphaLookupHit  = `1. [ID=1909.11783] **Robust and Adaptive Sequential Submodular Optimization** (https://www.alphaxiv.org/abs/1909.11783)`
	alphaEmpty      = "No candidates found in the alphaXiv index. Supply a full title or a paper URL; the paper may not be indexed."
)

// Replay a complete MCP handshake, including the real tools/list shape and
// a streamed tools/call response. Compare the entire params object, not just
// the selected name, so unexpected arguments cannot silently reach a server.
func alphaServer(t *testing.T, tools, wantParams, text string) *adapter {
	t.Helper()
	encoded, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || wireJSON(raw, &req) != nil || r.Method != "POST" || r.Host != "api.alphaxiv.org" || r.URL.Path != "/mcp/v1" || r.Header.Get("Authorization") != "Bearer fixture-secret" {
			t.Error("invalid MCP request")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "fixture-session")
			fmt.Fprint(w, `{"jsonrpc":"2.0","id":1,"result":{"protocolVersion":"2025-11-25","serverInfo":{"name":"alphaxiv-assistant","version":"1.0.0"}}}`)
		case "notifications/initialized":
			w.WriteHeader(202)
		case "tools/list":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":2,"result":{"tools":[%s]}}`, tools)
		case "tools/call":
			calls.Add(1)
			params, err := Canonical(req.Params)
			if err != nil || string(params) != wantParams || r.Header.Get("Mcp-Session-Id") != "fixture-session" || r.Header.Get("MCP-Protocol-Version") != "2025-11-25" {
				t.Error("unexpected tools/call payload or protocol headers")
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			fmt.Fprintf(w, "event: message\r\ndata: "+`{"jsonrpc":"2.0","id":3,"result":{"structuredContent":null,"content":[{"type":"text","text":%s}]}}`+"\r\n\r\n", encoded)
		default:
			t.Error("unexpected MCP method")
			w.WriteHeader(400)
		}
	}))
	t.Cleanup(func() {
		server.Close()
		if calls.Load() != 1 {
			t.Errorf("got %d tools/call requests, want one", calls.Load())
		}
	})
	u, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &adapter{SourceResult: &SourceResult{Name: "alphaxiv_mcp"}, ctx: t.Context(), s: &Sweeper{Transport: reroute{u}}, token: "fixture-secret"}
}

func TestAlphaLiveAndLegacyMCP(t *testing.T) {
	const discoverParams = `{"arguments":{"difficulty":1,"keywords":["adaptive robust optimization"],"question":"adaptive robust optimization"},"name":"discover_papers"}`
	const lookupParams = `{"arguments":{"query":"adaptive robust optimization"},"name":"lookup_paper"}`
	const legacyParams = `{"arguments":{"query":"adaptive robust optimization"},"name":"search_papers"}`
	const both = lookupTool + "," + discoverTool
	lookupEvidence := []Evidence{{Related, "Robust and Adaptive Sequential Submodular Optimization", "https://www.alphaxiv.org/abs/1909.11783"}}
	for _, tc := range []struct {
		name, tools, params, text string
		override                  []string
		want                      []Evidence
		wantErr                   error
	}{
		{"discover preferred", both, discoverParams, "Papers:\r\n" + alphaNumericHit + "\r\n\r\n" + alphaSlugHit, nil, []Evidence{
			{Related, "Soft Separation for Adaptive Robust Optimization", "https://www.alphaxiv.org/abs/2609.36275"},
			{Related, "World Models for Biomedicine", "https://www.alphaxiv.org/abs/" + alphaSlug},
		}, nil},
		{"lookup before legacy", legacyTool + "," + lookupTool, lookupParams, alphaLookupHit, nil, lookupEvidence, nil},
		{"lookup override", both, lookupParams, alphaEmpty, []string{"lookup_paper"}, nil, nil},
		{"discover override", both, discoverParams, alphaLookupHit, []string{"discover_papers"}, lookupEvidence, nil},
		{"unrecognized prose", lookupTool, lookupParams, "Search temporarily unavailable", nil, nil, errWire},
		{"legacy JSON", legacyTool, legacyParams, `{"papers":[{"title":"Legacy","arxiv_id":"1909.11783"}]}`, nil, []Evidence{{Related, "Legacy", "https://arxiv.org/abs/1909.11783"}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := alphaServer(t, tc.tools, tc.params, tc.text)
			a.p.AlphaXivToolNames = tc.override
			if err := a.alpha(alphaQuery); err != tc.wantErr || !slices.Equal(a.Evidence, tc.want) {
				t.Fatalf("alpha: err=%v, evidence=%v", err, a.Evidence)
			}
		})
	}
}

func TestAlphaToolSchemaAndPolicy(t *testing.T) {
	for _, property := range []string{"keywords", "question", "difficulty"} {
		// A query property must never make an incompatible discover tool eligible.
		bad := strings.Replace(discoverTool, `"`+property+`":`, `"query":{"type":"string"},"wrong":`, 1)
		var tools []alphaTool
		if wireJSON([]byte("["+bad+","+lookupTool+"]"), &tools) != nil {
			t.Fatal("invalid tool fixture")
		}
		if got := alphaToolCall(nil, tools, alphaQuery); got["name"] != "lookup_paper" {
			t.Error("did not fall back from malformed discover schema", property)
		}
		if alphaToolCall([]string{"discover_papers"}, tools, alphaQuery) != nil {
			t.Error("explicit policy fell back to an unlisted tool", property)
		}
	}
	var tools []alphaTool
	if wireJSON([]byte(`[{"name":"lookup_paper","inputSchema":{"properties":{"query":{"type":"array"}}}}]`), &tools) != nil || alphaToolCall(nil, tools, alphaQuery) != nil {
		t.Fatal("wrong lookup query type accepted")
	}
}

func TestAlphaEmptyJSONCannotHideError(t *testing.T) {
	a := &adapter{SourceResult: &SourceResult{}}
	items := []alphaContent{{Type: "text", Text: `{"papers":[]}`}, {Type: "text", Text: "Index temporarily unavailable"}}
	if err := a.alphaText(items); err != errWire {
		t.Fatal("trailing provider error was masked by empty results")
	}
}

func TestAlphaTextAndCanonicalLinks(t *testing.T) {
	if a := (&adapter{SourceResult: &SourceResult{}}); a.alphaText(nil) != errWire || a.alphaText([]alphaContent{{Type: "image", Text: alphaEmpty}}) != errWire {
		t.Fatal("missing text accepted as a result")
	}
	for _, invalid := range []string{
		"", " ", "no hits", "No candidates found", `{}`, alphaEmpty + "\n" + alphaLookupHit,
		alphaLookupHit + "\n2. [ID=bad] **broken**",
		`1. [ID=a] **title** (https://arxiv.org/abs/b)`,
		`1. [ID=a..b] **title** (https://arxiv.org/abs/a..b)`,
		`1. [ID=a] **title** (https://arxiv.org.example.org/abs/a)`,
		`1. [ID=a] **   ** (https://arxiv.org/abs/a)`,
	} {
		a := &adapter{SourceResult: &SourceResult{}}
		if a.alphaText([]alphaContent{{Type: "text", Text: invalid}}) != errWire {
			t.Errorf("unexpected success for %q", invalid)
		}
	}
	for _, link := range []string{"https://arxiv.org/abs/1909.11783v2", "https://www.alphaxiv.org/abs/" + alphaSlug, "https://arxiv.org/abs/slug_A-1"} {
		a := &adapter{SourceResult: &SourceResult{}}
		if err := a.alphaResults([]byte(`{"results":[{"title":"hit","url":"` + link + `"}]}`)); err != nil || !slices.Equal(a.Evidence, []Evidence{{Related, "hit", link}}) {
			t.Error("canonical link rejected", link)
		}
	}
	for _, link := range []string{
		"https://arxiv.org/abs/.", "https://arxiv.org/abs/..", "https://arxiv.org/abs/a..b",
		"https://arxiv.org/abs/../paper", "https://arxiv.org/abs/%2e%2e", "https://arxiv.org/abs/a/b",
		"https://arxiv.org/abs/a?utm_source=x", "https://arxiv.org/abs/a#x",
		"https://arxiv.org.example.org/abs/a", "http://arxiv.org/abs/a",
	} {
		if alphaURL.MatchString(link) {
			t.Error("unsafe canonical URL accepted", link)
		}
	}
}
