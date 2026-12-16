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
		Tools []struct {
			Name   string `json:"name"`
			Schema struct {
				Properties map[string]struct {
					Type string `json:"type"`
				} `json:"properties"`
			} `json:"inputSchema"`
		} `json:"tools"`
	}
	if err := rpc(2, "tools/list", map[string]any{}, &list); err != nil {
		return err
	}
	names := a.p.AlphaXivToolNames
	if len(names) == 0 {
		names = []string{"full_text_papers_search", "embedding_similarity_search", "search_papers"}
	}
	selected := ""
	for _, name := range names {
		for _, t := range list.Tools {
			if t.Name == name && t.Schema.Properties["query"].Type == "string" {
				selected = name
				break
			}
		}
		if selected != "" {
			break
		}
	}
	if selected == "" {
		return errWire
	}
	var call struct {
		IsError    bool           `json:"isError"`
		Structured jsontext.Value `json:"structuredContent"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := rpc(3, "tools/call", map[string]any{"name": selected, "arguments": map[string]string{"query": q}}, &call); err != nil {
		return err
	}
	if call.IsError {
		return errWire
	}
	if call.Structured != nil {
		return a.alphaResults(call.Structured)
	}
	found := false
	for _, item := range call.Content {
		if item.Type == "text" && strings.HasPrefix(strings.TrimSpace(item.Text), "{") {
			if a.alphaResults([]byte(item.Text)) != nil {
				return errWire
			}
			found = true
		}
	}
	if !found {
		return errWire
	}
	return nil
}

var alphaURL = regexp.MustCompile(`^https://(arxiv\.org|www\.alphaxiv\.org)/abs/[0-9]{4}\.[0-9]{4,5}(v[0-9]+)?$`)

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
