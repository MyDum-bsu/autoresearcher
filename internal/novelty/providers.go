package novelty

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/xml"
	"errors"
	"html"
	"io"
	"net/http"
	"net/mail"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func xmlDoc(b []byte, v any) error {
	d := xml.NewDecoder(bytes.NewReader(b))
	if d.Decode(v) != nil {
		return errWire
	}
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return nil
		}
		c, ok := tok.(xml.CharData)
		if err != nil || !ok || len(bytes.TrimSpace(c)) != 0 {
			return errWire
		}
	}
}
func (a *adapter) atom(q string) error {
	a.Query = "all:" + phrase(q)
	b, err := a.request("https://export.arxiv.org/api/query", url.Values{"search_query": {a.Query}, "max_results": {"20"}}, nil, nil)
	if err != nil {
		return err
	}
	var feed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Total   []string `xml:"http://a9.com/-/spec/opensearch/1.1/ totalResults"`
		PerPage []string `xml:"http://a9.com/-/spec/opensearch/1.1/ itemsPerPage"`
		Entries []struct {
			ID    string `xml:"id"`
			Title string `xml:"title"`
		} `xml:"entry"`
	}
	if xmlDoc(b, &feed) != nil || len(feed.Total) != 1 || len(feed.PerPage) != 1 {
		return errWire
	}
	total, te := strconv.Atoi(strings.TrimSpace(feed.Total[0]))
	perPage, pe := strconv.Atoi(strings.TrimSpace(feed.PerPage[0]))
	if te != nil || pe != nil || total < 0 || perPage < len(feed.Entries) || len(feed.Entries) != min(total, 20) {
		return errWire
	}
	for _, e := range feed.Entries {
		u, err := url.Parse(e.ID)
		if err != nil || u.Host != "arxiv.org" || !strings.HasPrefix(u.Path, "/abs/") || strings.EqualFold(e.Title, "error") || a.add(Related, e.Title, e.ID) != nil {
			return errWire
		}
	}
	return nil
}

type rssItem struct {
	Title string `xml:"title"`
	Link  string `xml:"link"`
	Date  string `xml:"pubDate"`
	DC    string `xml:"date"`
}

func rssDate(value string) (time.Time, error) {
	value = strings.TrimSpace(value)
	if d, err := time.Parse(time.RFC3339, value); err == nil {
		return d, nil
	}
	return mail.ParseDate(value)
}

func (a *adapter) rss() error {
	a.Query = map[string]string{"optimization": "math.OC,cs.LG", "conjectures-graphs": "math.CO,math.LO", "bsu-control": "math.OC,eess.SY", "general-math": "math.OC,math.CO,math.LO,cs.LG"}[a.m.DomainProfile]
	for _, cat := range strings.Split(a.Query, ",") {
		b, err := a.request("https://rss.arxiv.org/rss/"+cat, nil, nil, nil)
		if err != nil {
			return err
		}
		var feed struct {
			XMLName xml.Name
			Items   []rssItem `xml:"channel>item"`
			RDF     []rssItem `xml:"item"`
		}
		if xmlDoc(b, &feed) != nil || feed.XMLName.Local != "rss" && feed.XMLName.Local != "RDF" {
			return errWire
		}
		var newest time.Time
		for _, e := range append(feed.Items, feed.RDF...) {
			for _, date := range []string{e.Date, e.DC} {
				if d, err := rssDate(date); err == nil && d.After(newest) {
					newest = d
				}
			}
			for _, term := range searchTerms(a.m) {
				if strings.Contains(words(e.Title), words(term)) {
					if a.add(Related, e.Title, e.Link) != nil {
						return errWire
					}
					break
				}
			}
		}
		if time.Since(newest) > 96*time.Hour || time.Until(newest) > 5*time.Minute {
			return errWire
		}
	}
	return nil
}
func (a *adapter) crossref(q string) error {
	var response struct {
		Status  string `json:"status"`
		Message struct {
			Total *int `json:"total-results"`
			Items []struct {
				DOI   string   `json:"DOI"`
				Title []string `json:"title"`
			} `json:"items"`
		} `json:"message"`
	}
	params := url.Values{"query": {q}, "rows": {"25"}, "select": {"DOI,title,published,URL"}}
	if err := a.getJSON("https://api.crossref.org/works", params, &response); err != nil {
		return err
	}
	m := response.Message
	if response.Status != "" && response.Status != "ok" || m.Total == nil || m.Items == nil || len(m.Items) != min(*m.Total, 25) {
		return errWire
	}
	for _, item := range m.Items {
		if !doiRef.MatchString(item.DOI) || len(item.Title) == 0 || a.add(Related, item.Title[0], "https://doi.org/"+item.DOI) != nil {
			return errWire
		}
	}
	a.recordCounts(*m.Total, len(m.Items))
	return nil
}

func (a *adapter) semanticScholar(q string) error {
	if a.s2Key == "" {
		return errors.New("missing semantic scholar api key")
	}
	var response struct {
		Total *int `json:"total"`
		Data  []struct {
			ID    string `json:"paperId"`
			Title string `json:"title"`
			URL   string `json:"url"`
		} `json:"data"`
	}
	params := url.Values{"query": {q}, "limit": {"25"}, "fields": {"paperId,title,year,url,externalIds"}}
	if err := a.getJSON("https://api.semanticscholar.org/graph/v1/paper/search", params, &response); err != nil {
		return err
	}
	if response.Total == nil || response.Data == nil || len(response.Data) != min(*response.Total, 25) {
		return errWire
	}
	for _, paper := range response.Data {
		if strings.TrimSpace(paper.ID) == "" || a.add(Related, paper.Title, paper.URL) != nil {
			return errWire
		}
	}
	a.recordCounts(*response.Total, len(response.Data))
	return nil
}

func (a *adapter) wordpress(q string) error {
	var posts []struct {
		ID    int    `json:"id"`
		Date  string `json:"date"`
		Link  string `json:"link"`
		Title struct {
			Rendered string `json:"rendered"`
		} `json:"title"`
	}
	if err := a.getJSON("https://optimization-online.org/wp-json/wp/v2/posts", url.Values{"search": {q}, "per_page": {"20"}}, &posts); err != nil {
		return err
	}
	pages, err := strconv.Atoi(a.header.Get("X-WP-TotalPages"))
	if err != nil || pages < 0 || posts == nil || len(posts) > 20 || pages > 0 && len(posts) == 0 {
		return errWire
	}
	for _, p := range posts {
		if p.ID <= 0 || p.Date == "" || a.add(Related, p.Title.Rendered, p.Link) != nil {
			return errWire
		}
	}
	if pages > 1 {
		return errCap
	}
	return nil
}
func (a *adapter) openReview(q string) error {
	total := -1
	seen := map[string]bool{}
	for page, off := 0, 0; page < 4; page++ {
		var p struct {
			Count jsontext.Value `json:"count"`
			Notes []struct {
				ID      string `json:"id"`
				Forum   string `json:"forum"`
				Content struct {
					Title jsontext.Value `json:"title"`
				} `json:"content"`
			} `json:"notes"`
		}
		if err := a.getJSON("https://api2.openreview.net/notes/search", url.Values{"term": {q}, "source": {"forum"}, "limit": {"25"}, "offset": {strconv.Itoa(off)}}, &p); err != nil {
			return err
		}
		if p.Notes == nil || len(p.Notes) > 25 {
			return errWire
		}
		if len(p.Count) > 0 {
			var n int
			if p.Count.Kind() != '0' || wireJSON(p.Count, &n) != nil || n < 0 || total >= 0 && n != total {
				return errWire
			}
			total = n
		}
		if total >= 0 && off+len(p.Notes) > total {
			return errWire
		}
		for _, note := range p.Notes {
			if strings.TrimSpace(note.ID) == "" || seen[note.ID] {
				return errWire
			}
			seen[note.ID] = true
			var title string
			if note.Content.Title != nil && wireJSON(note.Content.Title, &title) != nil {
				var v struct {
					Value string `json:"value"`
				}
				if wireJSON(note.Content.Title, &v) != nil {
					return errWire
				}
				title = v.Value
			}
			if strings.TrimSpace(title) == "" {
				title = "OpenReview note " + note.ID
			}
			forum := strings.TrimSpace(note.Forum)
			if forum == "" {
				forum = note.ID
			}
			a.Evidence = append(a.Evidence, Evidence{Related, title, "https://openreview.net/forum?id=" + url.QueryEscape(forum)})
		}
		off += len(p.Notes)
		if off == total || total < 0 && len(p.Notes) < 25 {
			return nil
		}
		if len(p.Notes) == 0 {
			return errCap
		}
	}
	return errCap
}
func (a *adapter) repositories(q string) error {
	switch a.Name {
	case "hal_api":
		return a.halAPI(q)
	case "mathoverflow_api":
		return a.mathOverflowAPI(q)
	case "zenodo_api":
		return a.zenodoAPI(q)
	default:
		return nil
	}
}

func (a *adapter) halAPI(q string) error {
	var p struct {
		Response struct {
			Count *int `json:"numFound"`
			Docs  []struct {
				Title []string `json:"title_s"`
				Label string   `json:"label_s"`
				URI   string   `json:"uri_s"`
				ID    string   `json:"halId_s"`
			} `json:"docs"`
		} `json:"response"`
	}
	if err := a.getJSON("https://api.archives-ouvertes.fr/search/", url.Values{"q": {q}, "rows": {"25"}, "wt": {"json"}}, &p); err != nil {
		return err
	}
	r := p.Response
	if r.Count == nil || r.Docs == nil || len(r.Docs) != min(*r.Count, 25) {
		return errWire
	}
	for _, d := range r.Docs {
		title := d.Label
		if len(d.Title) > 0 {
			title = d.Title[0]
		}
		uri := d.URI
		if uri == "" && d.ID != "" {
			uri = "https://hal.science/" + url.PathEscape(d.ID)
		}
		if a.add(Related, title, uri) != nil {
			return errWire
		}
	}
	return nil
}

func (a *adapter) mathOverflowAPI(q string) error {
	var p struct {
		Items []struct {
			Title string `json:"title"`
			Link  string `json:"link"`
		} `json:"items"`
		More  *bool `json:"has_more"`
		Quota *int  `json:"quota_remaining"`
	}
	if err := a.getJSON("https://api.stackexchange.com/2.3/search/advanced", url.Values{"order": {"desc"}, "sort": {"relevance"}, "q": {q}, "site": {"mathoverflow"}, "pagesize": {"25"}}, &p); err != nil {
		return err
	}
	if p.Items == nil || p.More == nil || p.Quota == nil || *p.Quota < 0 {
		return errWire
	}
	for _, item := range p.Items {
		if a.add(Related, item.Title, item.Link) != nil {
			return errWire
		}
	}
	if *p.More {
		return errCap
	}
	return nil
}

func decodeZenodoTotal(raw jsontext.Value) (*int, error) {
	var n *int
	if wireJSON(raw, &n) == nil {
		return n, nil
	}
	var total struct {
		Value *int `json:"value"`
	}
	if wireJSON(raw, &total) != nil {
		return nil, errWire
	}
	return total.Value, nil
}

func (a *adapter) zenodoAPI(q string) error {
	var p struct {
		Hits struct {
			Total jsontext.Value `json:"total"`
			Hits  []struct {
				Metadata struct {
					Title string `json:"title"`
				} `json:"metadata"`
				Links struct {
					HTML string `json:"self_html"`
					Self string `json:"self"`
				} `json:"links"`
			} `json:"hits"`
		} `json:"hits"`
	}
	if err := a.getJSON("https://zenodo.org/api/records", url.Values{"q": {q}, "size": {"25"}}, &p); err != nil {
		return err
	}
	n, err := decodeZenodoTotal(p.Hits.Total)
	if err != nil || n == nil || p.Hits.Hits == nil || len(p.Hits.Hits) != min(*n, 25) {
		return errWire
	}
	for _, h := range p.Hits.Hits {
		link := h.Links.HTML
		if link == "" {
			link = h.Links.Self
		}
		if a.add(Related, h.Metadata.Title, link) != nil {
			return errWire
		}
	}
	return nil
}
func (a *adapter) loogle() error {
	var p struct {
		Error *string `json:"error"`
		Hits  []struct {
			Name   string `json:"name"`
			Type   string `json:"type"`
			Module string `json:"module"`
		} `json:"hits"`
	}
	if err := a.getJSON("https://loogle.lean-lang.org/json", url.Values{"q": {a.Query}}, &p); err != nil {
		return err
	}
	if (p.Error != nil && *p.Error != "") || p.Hits == nil {
		return errWire
	}
	for _, h := range p.Hits {
		if h.Name == "" {
			return errWire
		}
		class := Reference
		if sorryWord.MatchString(h.Type) {
			class = OpenStatement
		}
		a.Evidence = append(a.Evidence, Evidence{class, h.Name + " : " + h.Type, "https://leanprover-community.github.io/mathlib4_docs/" + strings.ReplaceAll(h.Module, ".", "/") + ".html#" + url.PathEscape(h.Name)})
	}
	return nil
}

var paperLink = regexp.MustCompile(`<a href="(/php/archive\.phtml\?wshow=paper[^"]+|/eng/[a-z0-9_]+/[0-9]+)">([^<]+)</a>`)

func (a *adapter) mathnet(q string) error {
	headers := http.Header{
		"User-Agent": {"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36"},
		"Accept":     {"text/html,application/xhtml+xml"},
	}
	b, err := a.request("https://www.mathnet.ru/php/search.phtml", url.Values{"jrnid": {""}, "wshow": {"search"}, "option_lang": {"eng"}, "search": {q}}, nil, headers)
	if err != nil {
		return err
	}
	if a.media != "text/html" || !regexp.MustCompile(`(?is)<form\b[^>]*>.*?search`).Match(b) && !regexp.MustCompile(`(?i)<form\b[^>]*search`).Match(b) || regexp.MustCompile(`(?i)captcha|cloudflare|access denied|verify you are human|just a moment|challenge-platform`).Match(b) {
		return errWire
	}
	for _, match := range paperLink.FindAllStringSubmatch(string(b), -1) {
		a.Evidence = append(a.Evidence, Evidence{Related, html.UnescapeString(match[2]), "https://www.mathnet.ru" + html.UnescapeString(match[1])})
	}
	return nil
}
