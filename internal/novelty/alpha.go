package novelty

import (
	"bytes"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"net/http"
	"regexp"
	"slices"
	"strings"
)

// Each response is bounded before SSE framing. Do not interpret prose, an
// empty stream or an unrelated notification as a zero-hit search.
func frames(raw []byte) ([][]byte, error) {
	raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	var result [][]byte
	for _, frame := range bytes.Split(raw, []byte("\n\n")) {
		var data [][]byte
		for _, line := range bytes.Split(frame, []byte("\n")) {
			if b, ok := bytes.CutPrefix(line, []byte("data:")); ok {
				data = append(data, bytes.TrimSpace(b))
			} else if len(line) > 0 && line[0] != ':' && !bytes.HasPrefix(line, []byte("event:")) && !bytes.HasPrefix(line, []byte("id:")) && !bytes.HasPrefix(line, []byte("retry:")) {
				return nil, errWire
			}
		}
		if len(data) > 0 {
			result = append(result, bytes.Join(data, []byte("\n")))
		}
	}
	return result, nil
}

func rpcResult(items [][]byte, id int, out any) error {
	var result jsontext.Value
	for _, item := range items {
		var msg struct {
			Version string         `json:"jsonrpc"`
			ID      jsontext.Value `json:"id"`
			Method  jsontext.Value `json:"method"`
			Params  jsontext.Value `json:"params"`
			Error   jsontext.Value `json:"error"`
			Result  jsontext.Value `json:"result"`
		}
		if wireJSON(item, &msg) != nil || msg.Version != "2.0" || msg.Error != nil {
			return errWire
		}
		if msg.ID == nil {
			// Only notifications may precede a response. An explicit null id
			// is not a notification, nor is a malformed response.
			var method string
			if msg.Result != nil || wireJSON(msg.Method, &method) != nil || strings.TrimSpace(method) == "" ||
				(msg.Params != nil && msg.Params.Kind() != '{' && msg.Params.Kind() != '[') {
				return errWire
			}
			continue
		}
		var got int
		if result != nil || msg.Method != nil || wireJSON(msg.ID, &got) != nil || got != id || msg.Result.Kind() != '{' {
			return errWire
		}
		result = msg.Result
	}
	if result == nil {
		return errWire
	}
	return wireJSON(result, out)
}

type alphaTool struct {
	Name   string `json:"name"`
	Schema struct {
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	} `json:"inputSchema"`
}

func (t alphaTool) arguments(q string) map[string]any {
	props := t.Schema.Properties
	if t.Name == "discover_papers" {
		if props["keywords"].Type != "array" || props["question"].Type != "string" || props["difficulty"].Type != "number" {
			return nil
		}
		return map[string]any{"keywords": []string{q}, "question": q, "difficulty": 1}
	}
	if props["query"].Type != "string" {
		return nil
	}
	return map[string]any{"query": q}
}

func alphaToolCall(names []string, tools []alphaTool, q string) map[string]any {
	if len(names) == 0 {
		names = []string{"discover_papers", "lookup_paper", "full_text_papers_search", "embedding_similarity_search", "search_papers"}
	}
	for _, name := range names {
		for _, tool := range tools {
			if name == "" || name != tool.Name {
				continue
			}
			if args := tool.arguments(q); args != nil {
				return map[string]any{"name": name, "arguments": args}
			}
		}
	}
	return nil
}

func (a *adapter) alpha(q string) error {
	headers := http.Header{"Accept": {"application/json, text/event-stream"}, "Content-Type": {"application/json"}}
	rpc := func(id int, method string, params any, out any) error {
		req := map[string]any{"jsonrpc": "2.0", "method": method, "params": params}
		if id != 0 {
			req["id"] = id
		}
		body, err := json.Marshal(req)
		if err != nil {
			return errWire
		}
		raw, err := a.request("https://api.alphaxiv.org/mcp/v1", nil, body, headers)
		if id == 0 && (err == nil || a.HTTPStatus == 202 && err == errHTTP) {
			if len(bytes.TrimSpace(raw)) == 0 {
				return nil
			}
			var ack map[string]jsontext.Value
			if wireJSON(raw, &ack) != nil || ack == nil || ack["error"] != nil {
				return errWire
			}
			return nil
		}
		if err != nil {
			return err
		}
		items := [][]byte{raw}
		switch a.media {
		case "text/event-stream":
			items, err = frames(raw)
		case "application/json":
		default:
			return errWire
		}
		if err != nil {
			return err
		}
		return rpcResult(items, id, out)
	}
	var init struct {
		Version string `json:"protocolVersion"`
	}
	if err := rpc(1, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "autoresearcher", "version": "6.2"}}, &init); err != nil {
		return err
	}
	if !slices.Contains([]string{"2025-11-25", "2025-06-18", "2025-03-26"}, init.Version) {
		return errWire
	}
	if session := a.header.Get("Mcp-Session-Id"); session != "" {
		headers.Set("Mcp-Session-Id", session)
	}
	headers.Set("MCP-Protocol-Version", init.Version)
	if err := rpc(0, "notifications/initialized", map[string]any{}, nil); err != nil {
		return err
	}
	var list struct {
		Tools []alphaTool `json:"tools"`
	}
	if err := rpc(2, "tools/list", map[string]any{}, &list); err != nil {
		return err
	}
	params := alphaToolCall(a.p.AlphaXivToolNames, list.Tools, q)
	if params == nil {
		return errWire
	}
	var call struct {
		IsError    bool           `json:"isError"`
		Structured jsontext.Value `json:"structuredContent"`
		Content    []alphaContent `json:"content"`
	}
	if err := rpc(3, "tools/call", params, &call); err != nil {
		return err
	}
	if call.IsError {
		return errWire
	}
	if call.Structured != nil && !bytes.Equal(bytes.TrimSpace(call.Structured), []byte("null")) {
		return a.alphaResults(call.Structured)
	}
	return a.alphaText(call.Content)
}

type alphaContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

// A single path segment with at least one non-dot character and no "..".
// Only Markdown may carry tracking parameters, outside the captured URL.
const alphaLink = `https://(?:www\.alphaxiv\.org|arxiv\.org)/abs/(?:\.?[A-Za-z0-9_-])+\.?`

var (
	alphaURL   = regexp.MustCompile(`^` + alphaLink + `$`)
	alphaEntry = regexp.MustCompile(`^\d+\.\s+\[ID=`)
	alphaHit   = regexp.MustCompile(`^\d+\.\s+\[ID=([A-Za-z0-9._-]+)\]\s+\*\*(.+?)\*\*\s+\((` + alphaLink + `)(?:\?[^\s)]*)?\)`)
)

func (a *adapter) alphaText(content []alphaContent) error {
	before := len(a.Evidence)
	var parsedJSON, noCandidates bool
	for _, item := range content {
		if item.Type != "text" {
			continue
		}
		text := strings.TrimSpace(item.Text)
		if strings.HasPrefix(text, "{") {
			if err := a.alphaResults([]byte(text)); err != nil {
				return err
			}
			parsedJSON = true
			continue
		}
		explicitEmpty := strings.Contains(text, "No candidates found in the alphaXiv index.")
		noCandidates = noCandidates || explicitEmpty
		if err := a.alphaMarkdown(text); err != nil {
			return err
		}
		// An empty legacy envelope followed by an unrecognized error message
		// must not count as a successful zero-hit search.
		if parsedJSON && len(a.Evidence) == before && text != "" && !explicitEmpty {
			return errWire
		}
	}
	hits := len(a.Evidence) > before
	if (noCandidates && hits) || (!hits && !parsedJSON && !noCandidates) {
		return errWire
	}
	return nil
}

func (a *adapter) alphaMarkdown(text string) error {
	for line := range strings.SplitSeq(text, "\n") {
		line = strings.TrimSpace(line)
		if !alphaEntry.MatchString(line) {
			continue // headings and publication notes are not results
		}
		m := alphaHit.FindStringSubmatch(line)
		if m == nil || !strings.HasSuffix(m[3], "/"+m[1]) {
			return errWire
		}
		if err := a.add(Related, m[2], m[3]); err != nil {
			return err
		}
	}
	return nil
}

func (a *adapter) alphaResults(raw []byte) error {
	type paper struct {
		Title string `json:"title"`
		ID    string `json:"id"`
		ArXiv string `json:"arxiv_id"`
		URL   string `json:"url"`
	}
	var p struct {
		Results []paper `json:"results"`
		Papers  []paper `json:"papers"`
	}
	if wireJSON(raw, &p) != nil || (p.Results == nil) == (p.Papers == nil) {
		return errWire
	}
	for _, e := range append(p.Results, p.Papers...) {
		link := e.URL
		if link == "" {
			link = e.ID
			if link == "" {
				link = e.ArXiv
			}
			if !strings.HasPrefix(link, "https://") {
				link = "https://arxiv.org/abs/" + strings.TrimPrefix(link, "arXiv:")
			}
		}
		if !alphaURL.MatchString(link) || a.add(Related, e.Title, link) != nil {
			return errWire
		}
	}
	return nil
}
