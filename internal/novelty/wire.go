package novelty

import (
	"bytes"
	"context"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const wireLimit = 2 << 20

var errHTTP = errors.New("HTTP status")

type adapter struct {
	*SourceResult
	ctx         context.Context
	s           *Sweeper
	m           CandidateManifest
	p           Policy
	keys        credentials
	doctorProbe bool // only Doctor may stop after a validated first page
	token       string
	openAlexKey string
	s2Key       string
	header      http.Header
	media       string
}

func denyRedirect(*http.Request, []*http.Request) error { return errors.New("redirect denied") }
func (a *adapter) request(endpoint string, params url.Values, body []byte, headers http.Header) ([]byte, error) {
	a.HTTPStatus = 0
	if a.s.Offline {
		return nil, errors.New("offline")
	}
	if len(params) > 0 {
		endpoint += "?" + params.Encode()
	}
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(a.ctx, method, endpoint, bytes.NewReader(body))
	if err != nil || req.URL.Scheme != "https" {
		return nil, errWire
	}
	if headers != nil {
		req.Header = headers.Clone()
	}
	if req.Header.Get("User-Agent") == "" {
		req.Header.Set("User-Agent", "Autoresearcher/0.2 (+https://github.com/amidrent/autoresearcher)")
	}
	if a.token != "" {
		req.Header.Set("Authorization", "Bearer "+a.token)
	}
	if a.s2Key != "" && req.URL.Host == "api.semanticscholar.org" {
		req.Header.Set("x-api-key", a.s2Key)
	}
	client := http.Client{Transport: a.s.Transport, CheckRedirect: denyRedirect}
	if a.Name == "loogle_mathlib4" {
		client.Timeout = 30 * time.Second
	}
	switch req.URL.Host {
	case "api.openalex.org":
		err = a.s.paceOpenAlex(a.ctx)
	case "api.semanticscholar.org":
		err = a.s.paceSemanticScholar(a.ctx)
	}
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		if res != nil {
			a.HTTPStatus = res.StatusCode
			if res.Body != nil {
				res.Body.Close()
			}
		}
		// net/http wraps transport errors with the request URL, which can
		// contain the OpenAlex key. Never propagate that error or URL.
		if a.hasSecret(err.Error()) {
			return nil, errWire
		}
		return nil, errors.New("request failed or timed out")
	}
	defer res.Body.Close()
	a.HTTPStatus = res.StatusCode
	a.header = res.Header
	a.media, _, _ = mime.ParseMediaType(res.Header.Get("Content-Type"))
	raw, err := io.ReadAll(io.LimitReader(res.Body, wireLimit+1))
	if err != nil {
		return nil, errWire
	}
	if len(raw) > wireLimit {
		return nil, errBodyLimit
	}
	if a.hasSecret(string(raw)) {
		return nil, errWire
	}
	if a.HTTPStatus != 200 {
		return raw, errHTTP
	}
	return raw, nil
}
func (a *adapter) hasSecret(text string) bool {
	if a.keys.contains(text) {
		return true
	}
	// Also guard adapters invoked directly with a single active credential.
	for _, secret := range []string{a.token, a.openAlexKey, a.s2Key} {
		if secret != "" && strings.Contains(text, secret) {
			return true
		}
	}
	return false
}

func wireJSON(raw []byte, v any) error {
	if json.Unmarshal(raw, v, jsontext.AllowDuplicateNames(false)) != nil {
		return errWire
	}
	return nil
}
func (a *adapter) getJSON(endpoint string, q url.Values, v any) error {
	raw, err := a.request(endpoint, q, nil, nil)
	if err != nil {
		return err
	}
	if a.media != "application/json" {
		return errWire
	}
	return wireJSON(raw, v)
}
func (a *adapter) cleanURL(link string, keepQuery bool) (string, error) {
	u, err := url.Parse(link)
	if err != nil || u.User != nil || u.Host == "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", errWire
	}
	// Unescape components independently: a bad query must not mask a secret
	// in a valid path, even when the query would otherwise be stripped.
	path, err := url.PathUnescape(u.EscapedPath())
	if err != nil {
		return "", errWire
	}
	query, err := url.QueryUnescape(u.RawQuery)
	if err != nil {
		return "", errWire
	}
	for _, part := range []string{link, u.Host, u.Path, u.RawPath, u.RawQuery, u.Fragment, path, query} {
		if a.hasSecret(part) {
			return "", errWire
		}
	}
	if !keepQuery {
		u.RawQuery, u.ForceQuery = "", false
	}
	u.Scheme, u.RawPath, u.Fragment, u.RawFragment = "https", "", "", ""
	clean := u.String()
	if a.hasSecret(clean) {
		return "", errWire
	}
	return clean, nil
}

func (a *adapter) add(class, title, link string) error {
	return a.addLink(class, title, link, false)
}

func (a *adapter) addLink(class, title, link string, keepQuery bool) error {
	title = strings.TrimSpace(title)
	clean, err := a.cleanURL(link, keepQuery)
	if err != nil || title == "" || a.hasSecret(title) {
		a.Evidence = []Evidence{}
		return errWire
	}
	a.Evidence = append(a.Evidence, Evidence{class, title, clean})
	return nil
}
func (a *adapter) run(terms []string) error {
	q := strings.Join(terms, " ")
	if a.keys.contains(q) || a.keys.containsSearch(a.m) {
		return errWire
	}
	a.Query = q
	switch a.Name {
	case "openalex_works", "openalex_arxiv", "openalex_citations":
		a.openAlexKey = a.keys.values[openAlexEnv]
		if a.p.RequireOpenAlexKey && a.openAlexKey == "" {
			return errors.New("missing openalex api key")
		}
		if a.Name == "openalex_citations" {
			a.Query = strings.Join(a.m.ParentWorkDOIs, " ")
			return a.citations()
		}
		if a.Name == "openalex_arxiv" {
			return a.works(q)
		}
		return a.byLanguage(terms, a.works)
	case "zbmath_open":
		return a.byLanguage(terms, a.zbmath)
	case "mathnet_ru":
		return a.byLanguage(terms, a.mathnet)
	case "semantic_scholar":
		a.s2Key = a.keys.values[s2Env]
		return a.semanticScholar(q)
	case "crossref_works":
		return a.crossref(q)
	case "arxiv_rss":
		return a.rss()
	case "arxiv_api":
		return a.atom(q)
	case "github_issues", "github_code":
		a.token = a.keys.values[githubEnv]
		return a.github(q)
	case "erdos_problems_yaml":
		a.Query = "problems.yaml"
		return a.erdos()
	case "alphaxiv_mcp":
		a.token = a.keys.values[alphaEnv]
		if a.token == "" {
			return errors.New("missing alphaXiv credential")
		}
		return a.alpha(q)
	case "loogle_mathlib4":
		a.Query = a.m.LeanTypeQuery
		return a.loogle()
	case "optimization_online":
		return a.wordpress(q)
	case "openreview_v2":
		a.Query = phrase(q)
		return a.openReview(a.Query)
	case "hal_api", "mathoverflow_api", "zenodo_api":
		return a.repositories(q)
	}
	return errWire
}

var latinTerm = regexp.MustCompile(`\p{Latin}`)
var cyrillicTerm = regexp.MustCompile(`\p{Cyrillic}`)

func (a *adapter) byLanguage(terms []string, search func(string) error) error {
	if a.m.DomainProfile != "bsu-control" {
		return search(a.Query)
	}
	if len(terms) < 2 || !latinTerm.MatchString(a.Query) || !cyrillicTerm.MatchString(a.Query) {
		return errors.New("provide separate Latin and Cyrillic public terms")
	}
	if a.Name != "openalex_works" {
		a.Query = strings.Join(terms, "; ")
	}
	for _, term := range terms {
		if err := search(term); err != nil {
			return err
		}
	}
	return nil
}

func phrase(q string) string {
	if strings.Contains(q, " ") && !strings.Contains(q, `"`) {
		return `"` + q + `"`
	}
	return q
}

var arxivRef = regexp.MustCompile(`(?i)^arxiv:([0-9]{4}\.[0-9]{4,5})(?:v[0-9]+)?$`)
var doiRef = regexp.MustCompile(`^10\.[0-9]{4,9}/[^\s\p{Z}\p{Cc}]+$`)

func doiURL(id string) string {
	if !doiRef.MatchString(id) || strings.Contains(id, "..") {
		return ""
	}
	prefix, suffix, _ := strings.Cut(id, "/")
	return "https://doi.org/" + prefix + "/" + url.PathEscape(suffix)
}

func doi(s string) string {
	if m := arxivRef.FindStringSubmatch(s); m != nil {
		s = "10.48550/arxiv." + m[1]
	}
	return doiURL(strings.TrimPrefix(s, "https://doi.org/"))
}

const (
	worksEndpoint            = "https://api.openalex.org/works"
	openAlexSelectFields     = "id,title,display_name"
	openAlexWorksPerPage     = 100
	openAlexWorksMaxPages    = 5
	openAlexWorksMaxCount    = 500
	openAlexCitationsMaxPage = 20
	openAlexCitationsMax     = 2000
)

var workID = regexp.MustCompile(`^(?:https://openalex\.org/)?(W[0-9]+)$`)

type work struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Display string `json:"display_name"`
}

func (w work) id() string {
	if m := workID.FindStringSubmatch(w.ID); m != nil {
		return m[1]
	}
	return ""
}

type worksPage struct {
	Meta struct {
		Count *int           `json:"count"`
		Page  *int           `json:"page"`
		Next  jsontext.Value `json:"next_cursor"`
	} `json:"meta"`
	Results []work `json:"results"`
}

// Serialize request starts across all OpenAlex adapters and pages, including
// DOI resolution. Waiting for a slot consumes the same source deadline as I/O.
func (s *Sweeper) paceOpenAlex(ctx context.Context) error {
	pace := s.openAlexPace
	if pace <= 0 {
		pace = 150 * time.Millisecond
	}
	return paceRequest(ctx, &s.openAlexMu, &s.nextOpenAlex, pace)
}

// Semantic Scholar shares one request per second across all API endpoints.
func (s *Sweeper) paceSemanticScholar(ctx context.Context) error {
	pace := s.s2Pace
	if pace <= 0 {
		pace = 1150 * time.Millisecond
	}
	return paceRequest(ctx, &s.s2Mu, &s.nextS2, pace)
}

func paceRequest(ctx context.Context, mu *sync.Mutex, next *time.Time, pace time.Duration) error {
	for {
		mu.Lock()
		if err := ctx.Err(); err != nil {
			mu.Unlock()
			return err
		}
		wait := time.Until(*next)
		if wait <= 0 {
			*next = time.Now().Add(pace)
			mu.Unlock()
			return nil
		}
		mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
}

func openAlexOverflow(reported, cap int) error {
	return fmt.Errorf("%w; reported %d > cap %d", errOpenAlexPaginationCap, reported, cap)
}

func (a *adapter) recordCounts(reported, collected int) {
	if a.ReportedCount == nil {
		r := reported
		a.ReportedCount = &r
	} else {
		*a.ReportedCount += reported
	}
	if a.CollectedCount == nil {
		c := collected
		a.CollectedCount = &c
	} else {
		*a.CollectedCount += collected
	}
}

func (a *adapter) openAlexGetJSON(endpoint string, q url.Values, v any) error {
	params := q
	if a.openAlexKey != "" {
		params = make(url.Values, len(q)+1)
		for k, vals := range q {
			params[k] = vals
		}
		params.Set("api_key", a.openAlexKey)
	}
	raw, err := a.request(endpoint, params, nil, nil)
	if err != nil {
		if errors.Is(err, errBodyLimit) {
			return errOpenAlexBodyLimit
		}
		return err
	}
	if a.media != "application/json" || wireJSON(raw, v) != nil {
		return errOpenAlexInvalidJSON
	}
	return nil
}

func (a *adapter) page(q url.Values) (worksPage, error) {
	var p worksPage
	if err := a.openAlexGetJSON(worksEndpoint, q, &p); err != nil {
		return p, err
	}
	if p.Meta.Count == nil || *p.Meta.Count < 0 || p.Results == nil {
		return p, errOpenAlexInvalidJSON
	}
	if a.doctorProbe && len(p.Results) > *p.Meta.Count {
		return p, errOpenAlexCountMismatch
	}
	return p, nil
}

func parseNextCursor(raw jsontext.Value) (string, bool, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return "", false, errOpenAlexInvalidJSON
	}
	if string(trimmed) == "null" {
		return "", false, nil
	}
	var next string
	if wireJSON(raw, &next) != nil || strings.TrimSpace(next) == "" {
		return "", false, errOpenAlexInvalidJSON
	}
	return next, true, nil
}

func checkWorksDrift(reported, collected int) error {
	if reported > 0 && collected == 0 {
		return errOpenAlexEmptyPage
	}
	if collected > reported+5 || (reported-collected) > max(5, reported/20) {
		return errOpenAlexCountMismatch
	}
	return nil
}

func (a *adapter) paper(w work) error {
	id := w.id()
	if id == "" {
		return errOpenAlexBadID
	}
	title := strings.TrimSpace(w.Title)
	if title == "" {
		title = strings.TrimSpace(w.Display)
	}
	if title == "" {
		title = "OpenAlex work " + id
	}
	return a.add(Related, title, "https://openalex.org/"+id)
}

func (a *adapter) collectWorks(p worksPage, reported int, seen map[string]bool) error {
	if !a.doctorProbe && reported > openAlexWorksMaxCount {
		return openAlexOverflow(reported, openAlexWorksMaxCount)
	}
	if len(p.Results) > openAlexWorksPerPage {
		return errOpenAlexInvalidJSON
	}
	for _, w := range p.Results {
		id := w.id()
		if !seen[id] {
			if err := a.paper(w); err != nil {
				return err
			}
			seen[id] = true
		}
	}
	return nil
}

func (a *adapter) works(q string) error {
	if a.openAlexKey != "" {
		return a.worksCursor(q)
	}
	return a.worksOffset(q)
}

func (a *adapter) worksCursor(q string) error {
	cursors, seen := map[string]bool{}, map[string]bool{}
	reported := -1
	defer func() {
		if reported >= 0 {
			a.recordCounts(reported, len(seen))
		}
	}()
	cursor := "*"
	for pageNum := 0; pageNum < openAlexWorksMaxPages; pageNum++ {
		if cursors[cursor] {
			return errOpenAlexPaginationCap
		}
		cursors[cursor] = true
		v := url.Values{
			"search":   {q},
			"select":   {openAlexSelectFields},
			"per-page": {strconv.Itoa(openAlexWorksPerPage)},
			"cursor":   {cursor},
			"sort":     {"publication_date:desc"},
		}
		if a.Name == "openalex_arxiv" {
			v.Set("filter", "primary_location.source.id:S4306400194")
		}
		p, err := a.page(v)
		if err != nil {
			return err
		}
		if reported < 0 || *p.Meta.Count > reported {
			reported = *p.Meta.Count
		}
		if err := a.collectWorks(p, reported, seen); err != nil {
			return err
		}
		next, hasNext, err := parseNextCursor(p.Meta.Next)
		if err != nil {
			return err
		}
		if pageNum == 0 && len(p.Results) == 0 {
			if reported > 0 {
				return errOpenAlexEmptyPage
			}
			if hasNext {
				return errOpenAlexInvalidJSON
			}
			return nil
		}
		if a.doctorProbe {
			return nil
		}
		if !hasNext || (pageNum > 0 && len(p.Results) == 0) {
			return checkWorksDrift(reported, len(seen))
		}
		if pageNum == openAlexWorksMaxPages-1 || len(seen) >= openAlexWorksMaxCount {
			return errOpenAlexPaginationCap
		}
		cursor = next
	}
	return errOpenAlexPaginationCap
}

func (a *adapter) worksOffset(q string) error {
	seen := map[string]bool{}
	reported := -1
	defer func() {
		if reported >= 0 {
			a.recordCounts(reported, len(seen))
		}
	}()
	for pageNum := 1; pageNum <= openAlexWorksMaxPages; pageNum++ {
		v := url.Values{
			"search":   {q},
			"select":   {openAlexSelectFields},
			"per-page": {strconv.Itoa(openAlexWorksPerPage)},
			"page":     {strconv.Itoa(pageNum)},
			"sort":     {"publication_date:desc"},
		}
		if a.Name == "openalex_arxiv" {
			v.Set("filter", "primary_location.source.id:S4306400194")
		}
		p, err := a.page(v)
		if err != nil {
			return err
		}
		if p.Meta.Page != nil && *p.Meta.Page != pageNum {
			return errOpenAlexInvalidJSON
		}
		if reported < 0 || *p.Meta.Count > reported {
			reported = *p.Meta.Count
		}
		if err := a.collectWorks(p, reported, seen); err != nil {
			return err
		}
		if pageNum == 1 && len(p.Results) == 0 {
			if reported > 0 {
				return errOpenAlexEmptyPage
			}
			return nil
		}
		if a.doctorProbe {
			return nil
		}
		if len(p.Results) < openAlexWorksPerPage {
			return checkWorksDrift(reported, len(seen))
		}
		if pageNum == openAlexWorksMaxPages {
			if reported > openAlexWorksMaxCount || len(seen) < reported-max(5, reported/20) {
				return errOpenAlexPaginationCap
			}
			return checkWorksDrift(reported, len(seen))
		}
		if pageNum*openAlexWorksPerPage >= reported {
			return checkWorksDrift(reported, len(seen))
		}
	}
	return errOpenAlexPaginationCap
}

func (a *adapter) citations() error {
	all := map[string]bool{}
	pages := 0
	for _, parent := range a.m.ParentWorkDOIs {
		var resolved work
		if err := a.openAlexGetJSON(worksEndpoint+"/"+doi(parent), url.Values{"select": {openAlexSelectFields}}, &resolved); err != nil {
			return err
		}
		if resolved.id() == "" {
			return errOpenAlexBadID
		}
		var err error
		if a.openAlexKey != "" {
			err = a.citationsCursor(resolved.id(), all, &pages)
		} else {
			err = a.citationsOffset(resolved.id(), all, &pages)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *adapter) collectCitations(page worksPage, seen, all map[string]bool) error {
	if !a.doctorProbe && *page.Meta.Count > openAlexCitationsMax {
		return openAlexOverflow(*page.Meta.Count, openAlexCitationsMax)
	}
	for _, w := range page.Results {
		id := w.id()
		if !all[id] {
			if err := a.paper(w); err != nil {
				return err
			}
			all[id] = true
		}
		seen[id] = true
	}
	return nil
}

func (a *adapter) citationsCursor(workID string, all map[string]bool, pages *int) error {
	cursors, seen := map[string]bool{}, map[string]bool{}
	count := -1
	defer func() {
		if count >= 0 {
			a.recordCounts(count, len(seen))
		}
	}()
	cursor := "*"
	for parentPage := 0; cursor != ""; parentPage++ {
		if cursors[cursor] || *pages >= openAlexCitationsMaxPage || len(all) >= openAlexCitationsMax {
			return errOpenAlexPaginationCap
		}
		cursors[cursor] = true
		*pages++
		page, err := a.page(url.Values{
			"filter":   {"cites:" + workID},
			"select":   {openAlexSelectFields},
			"per-page": {strconv.Itoa(openAlexWorksPerPage)},
			"cursor":   {cursor},
		})
		if err != nil {
			return err
		}
		if len(page.Results) > openAlexWorksPerPage {
			return errOpenAlexInvalidJSON
		}
		if count != -1 && *page.Meta.Count != count {
			return errOpenAlexCountMismatch
		}
		count = *page.Meta.Count
		if err := a.collectCitations(page, seen, all); err != nil {
			return err
		}
		next, hasNext, err := parseNextCursor(page.Meta.Next)
		if err != nil {
			return err
		}
		if parentPage == 0 && len(page.Results) == 0 {
			if count > 0 {
				return errOpenAlexEmptyPage
			}
			if hasNext {
				return errOpenAlexInvalidJSON
			}
			break
		}
		if a.doctorProbe {
			return nil
		}
		if !hasNext || (parentPage > 0 && len(page.Results) == 0) {
			break
		}
		cursor = next
	}
	if count > 0 && len(seen) == 0 {
		return errOpenAlexEmptyPage
	}
	if len(seen) != count {
		return errOpenAlexCountMismatch
	}
	return nil
}

func (a *adapter) citationsOffset(workID string, all map[string]bool, pages *int) error {
	seen := map[string]bool{}
	count := -1
	defer func() {
		if count >= 0 {
			a.recordCounts(count, len(seen))
		}
	}()
	for parentPage := 1; ; parentPage++ {
		if *pages >= openAlexCitationsMaxPage || len(all) >= openAlexCitationsMax {
			return errOpenAlexPaginationCap
		}
		*pages++
		page, err := a.page(url.Values{
			"filter":   {"cites:" + workID},
			"select":   {openAlexSelectFields},
			"per-page": {strconv.Itoa(openAlexWorksPerPage)},
			"page":     {strconv.Itoa(parentPage)},
			"sort":     {"publication_date:desc"},
		})
		if err != nil {
			return err
		}
		if page.Meta.Page != nil && *page.Meta.Page != parentPage {
			return errOpenAlexInvalidJSON
		}
		if len(page.Results) > openAlexWorksPerPage {
			return errOpenAlexInvalidJSON
		}
		if count != -1 && *page.Meta.Count != count {
			return errOpenAlexCountMismatch
		}
		count = *page.Meta.Count
		if err := a.collectCitations(page, seen, all); err != nil {
			return err
		}
		if parentPage == 1 && len(page.Results) == 0 {
			if count > 0 {
				return errOpenAlexEmptyPage
			}
			break
		}
		if a.doctorProbe {
			return nil
		}
		if len(page.Results) < openAlexWorksPerPage || parentPage*openAlexWorksPerPage >= count {
			break
		}
	}
	if count > 0 && len(seen) == 0 {
		return errOpenAlexEmptyPage
	}
	if len(seen) != count {
		return errOpenAlexCountMismatch
	}
	return nil
}
func (a *adapter) zbmath(q string) error {
	for page := 0; page < 5; page++ {
		params := url.Values{"search_string": {q}, "results_per_page": {"20"}, "page": {strconv.Itoa(page)}}
		raw, err := a.request("https://api.zbmath.org/v1/document/_search", params, nil, nil)
		if err != nil && !(err == errHTTP && a.HTTPStatus == http.StatusNotFound) {
			return err
		}
		var p struct {
			Status struct {
				Code         int    `json:"status_code"`
				InternalCode string `json:"internal_code"`
			} `json:"status"`
			Result jsontext.Value `json:"result"`
		}
		if a.media != "application/json" || wireJSON(raw, &p) != nil || p.Status.Code != a.HTTPStatus {
			return errWire
		}
		if a.HTTPStatus == http.StatusNotFound {
			// A missing result member is not the provider's explicit null sentinel.
			if p.Status.InternalCode == "successful access. No results found." && p.Result.Kind() == 'n' {
				return nil
			}
			return errWire
		}
		var results []struct {
			Identifier string         `json:"identifier"`
			ID         int            `json:"id"`
			URL        string         `json:"zbmath_url"`
			Title      jsontext.Value `json:"title"`
		}
		if wireJSON(p.Result, &results) != nil || results == nil || len(results) > 20 {
			return errWire
		}
		for _, e := range results {
			var title string
			if wireJSON(e.Title, &title) != nil {
				var obj struct {
					Title string `json:"title"`
				}
				if wireJSON(e.Title, &obj) != nil {
					return errWire
				}
				title = obj.Title
			}
			id := strings.TrimSpace(e.Identifier)
			if id == "" {
				id = strconv.Itoa(e.ID)
				if e.ID <= 0 || e.URL != "" && e.URL != "https://zbmath.org/"+id {
					return errWire
				}
			}
			if err := a.add(Related, title, "https://zbmath.org/"+url.PathEscape(id)); err != nil {
				return err
			}
		}
		if a.doctorProbe || len(results) < 20 {
			return nil
		}
	}
	return errCap
}
