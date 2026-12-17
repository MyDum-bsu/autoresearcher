package novelty

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"unicode/utf8"
)

type providerRT func(*http.Request) (*http.Response, error)

func (f providerRT) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newProviderAdapter(name string, status int, contentType, body string, reqErr error) *adapter {
	return &adapter{
		SourceResult: &SourceResult{Name: name},
		ctx:          context.Background(),
		s: &Sweeper{
			Transport: providerRT(func(*http.Request) (*http.Response, error) {
				if reqErr != nil {
					return nil, reqErr
				}
				hdr := make(http.Header)
				hdr.Set("Content-Type", contentType)
				return &http.Response{
					StatusCode: status,
					Header:     hdr,
					Body:       io.NopCloser(strings.NewReader(body)),
				}, nil
			}),
		},
	}
}

func TestCrossrefAndSemanticScholar(t *testing.T) {
	t.Parallel()
	p := Policy{RequireCrossref: true, RequireSemanticScholar: true}
	s := withEnv(t, fixtureEnv, func(name string, _ http.ResponseWriter, r *http.Request, _ string) bool {
		q := r.URL.Query()
		switch name {
		case "crossref_works":
			if r.URL.Path != "/works" || q.Get("rows") != "25" || q.Get("select") != "DOI,title,published,URL" {
				t.Error("incorrect Crossref search")
			}
		case "semantic_scholar":
			if r.URL.Path != "/graph/v1/paper/search" || q.Get("limit") != "25" || q.Get("fields") != "paperId,title,year,url,externalIds" || r.Header.Get("x-api-key") != "s2-fixture-value" {
				t.Error("incorrect Semantic Scholar search")
			}
		default:
			return false
		}
		if r.Method != http.MethodGet || q.Get("query") != "testing topic" || len(q) != 3 || r.Header.Get("Authorization") != "" || r.UserAgent() != "Autoresearcher/0.2 (+https://github.com/amidrent/autoresearcher)" {
			t.Error("unexpected query or headers for", name)
		}
		return false
	})
	r := s.Sweep(t.Context(), sample(), p)
	if r.State != WithHits {
		t.Fatal(r.State, r.Reason)
	}
	for name, want := range map[string]Evidence{
		"crossref_works":   {Related, "Related paper", "https://doi.org/10.1234/ABC"},
		"semantic_scholar": {Related, "Semantic hit", "https://www.semanticscholar.org/paper/abc"},
	} {
		got := source(t, r, name)
		if !covered(got) || got.ReportedCount == nil || *got.ReportedCount != 1 || got.CollectedCount == nil || *got.CollectedCount != 1 || len(got.Evidence) != 1 || got.Evidence[0] != want {
			t.Error("incorrect counts or evidence for", name)
		}
	}
}

func TestCrossrefComponentsAndLegacyDOI(t *testing.T) {
	const sici = "10.1002/(SICI)1099-0844(199912)17:4<290::AID-CBF849>3.0.CO;2-[A]+B#part?x"
	body := `{"status":"ok","message":{"total-results":3,"items":[{"DOI":"10.1234/component"},{"DOI":"10.1234/dataset","title":[" \t "]},{"DOI":"` + sici + `","title":["SICI paper"]}]}}`
	a := newProviderAdapter("crossref_works", 200, "application/json", body, nil)
	if err := a.crossref("topic"); err != nil || len(a.Evidence) != 3 || *a.ReportedCount != 3 || *a.CollectedCount != 3 {
		t.Fatal("valid Crossref page rejected", err)
	}
	for i, id := range []string{"10.1234/component", "10.1234/dataset", sici} {
		got := a.Evidence[i]
		want := "Crossref work " + id
		if i == 2 {
			want = "SICI paper"
		}
		u, err := url.Parse(got.URL)
		if err != nil || got.Title != want || u.Scheme != "https" || u.Host != "doi.org" || u.Path != "/"+id || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(got.URL, "#?<>") {
			t.Error("lost DOI path or title", got)
		}
	}
	for _, bad := range []string{"10.123/a", "10.1234/", "10.1234/../suffix", "10.1234/a b", "10.1234/a\u00a0b", "10.1234/a\x00b", "10.1234/a\x7fb"} {
		if doiURL(bad) != "" {
			t.Errorf("invalid DOI accepted: %q", bad)
		}
	}
}

func TestSemanticScholarApproximateCounts(t *testing.T) {
	check := func(body string, wantErr error) *adapter {
		t.Helper()
		a := newProviderAdapter("semantic_scholar", 200, "application/json", body, nil)
		a.s2Key = "s2-fixture-value"
		if err := a.semanticScholar("topic"); err != wantErr {
			t.Fatalf("S2 response: got %v, want %v", err, wantErr)
		}
		return a
	}
	empty := check(`{"total":0}`, nil)
	if *empty.ReportedCount != 0 || *empty.CollectedCount != 0 || len(empty.Evidence) != 0 {
		t.Fatal("missing data on a zero-hit response was miscounted")
	}
	var papers []string
	for i := range 24 {
		papers = append(papers, fmt.Sprintf(`{"paperId":"paper#%d","title":"  "}`, i))
	}
	a := check(`{"total":50,"data":[`+strings.Join(papers, ",")+`]}`, nil)
	if *a.ReportedCount != 50 || *a.CollectedCount != 24 || len(a.Evidence) != 24 || a.Evidence[0] != (Evidence{Related, "Semantic Scholar paper paper#0", "https://www.semanticscholar.org/paper/paper%230"}) {
		t.Fatal("inaccurate S2 counts or fallback metadata")
	}
	for _, bad := range []string{`{}`, `{"total":-1}`, `{"total":1}`, `{"total":1,"data":[]}`, `{"total":0,"data":[{"paperId":"a"}]}`, `{"total":1,"data":[{"paperId":""}]}`, `{"total":26,"data":[` + strings.Repeat(`{"paperId":"a"},`, 25) + `{"paperId":"b"}]}`} {
		check(bad, errWire)
	}
}

func TestNewProvidersFailClosed(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"crossref_works", 429, `{}`},
		{"crossref_works", 200, `{"message":{"total-results":0,"items":[],"items":[]}}`},
		{"crossref_works", 200, `{"message":{"total-results":1,"items":[]}}`},
		{"crossref_works", 200, `{"message":{"total-results":1,"items":[{"DOI":"bad","title":["hit"]}]}}`},
		{"crossref_works", 200, `{"message":{"total-results":1,"items":[{"DOI":"10.1234/abc","title":["s2-fixture-value"]}]}}`},
		{"semantic_scholar", 429, `{}`},
		{"semantic_scholar", 429, `{"error":"s2-fixture-value"}`},
		{"semantic_scholar", 200, `{"total":0,"data":[],"data":[]}`},
		{"semantic_scholar", 200, `{"total":1,"data":[]}`},
		{"semantic_scholar", 200, `{"total":1,"data":[{"paperId":"foo","title":"s2-fixture-\u0076alue","url":"https://example.org/paper"}]}`},
		{"semantic_scholar", 200, `{"total":1,"data":[{"paperId":"foo","title":"paper","url":"https://example.org/s2-fixture-%76alue"}]}`},
	} {
		s := withEnv(t, fixtureEnv, func(name string, w http.ResponseWriter, _ *http.Request, _ string) bool {
			if name != tc.name {
				return false
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
			return true
		})
		keys, err := s.loadCredentials()
		if err != nil {
			t.Fatal(err)
		}
		got := SourceResult{Name: tc.name}
		a := adapter{SourceResult: &got, ctx: t.Context(), s: s, keys: keys, m: sample()}
		a.execute(a.m.PublicSearchTerms)
		want := errWire
		if tc.status == 429 && tc.body == `{}` {
			want = errHTTP
		}
		if got.EffectiveStatus != "failed" || got.HTTPStatus != tc.status || got.Reason != want.Error() || len(got.Evidence) != 0 {
			t.Errorf("unexpected %s failure: HTTP %d, reason %q", tc.name, got.HTTPStatus, got.Reason)
		}
		if raw, err := Canonical(got); err != nil || strings.Contains(string(raw), "s2-fixture-value") {
			t.Error("unserializable or unredacted report")
		}
	}
}

func TestMathNetWindows1251RoundTrip(t *testing.T) {
	const encodedTitle = "\xd2\xe5\xee\xf0\xe8\xff \xf3\xef\xf0\xe0\xe2\xeb\xe5\xed\xe8\xff"
	const title = "Теория управления"
	const page = `<form action="search.phtml"></form><a href="/php/archive.phtml?wshow=paper&amp;id=123">` + encodedTitle + `</a>`
	a := newProviderAdapter("mathnet_ru", 200, "text/html; charset=Windows-1251", page, nil)
	rt := a.s.Transport
	a.s.Transport = providerRT(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.RawQuery, "search=%D3%EF%F0%E0%E2%EB%E5%ED%E8%E5") {
			t.Error("Math-Net search did not send percent-encoded CP1251")
		}
		return rt.RoundTrip(r)
	})
	if err := a.mathnet("Управление"); err != nil || len(a.Evidence) != 1 || a.Evidence[0].Title != title || a.Evidence[0].URL != "https://www.mathnet.ru/php/archive.phtml?wshow=paper&id=123" {
		t.Fatal("bad Math-Net response decoding", err, a.Evidence)
	}
	if b, err := Canonical(a.SourceResult); err != nil || !utf8.Valid(b) || !strings.Contains(string(b), title) {
		t.Fatal("invalid canonical UTF-8 evidence", err)
	}
	for _, media := range []string{"text/html; charset=UTF-8", "text/html", "text/html; charset=Windows-1251"} {
		if decoded, err := mathnetHTML([]byte(title), media); err != nil || decoded != title {
			t.Fatal("UTF-8 response double-decoded")
		}
	}
	if _, err := mathnetHTML([]byte{0x98}, "text/html; charset=CP1251"); err == nil {
		t.Fatal("undefined CP1251 byte accepted")
	}
	if encoded, err := encodeCP1251("Ёж и ёлка"); err != nil || encoded != "\xa8\xe6 \xe8 \xb8\xeb\xea\xe0" {
		t.Fatal("CP1251 extension characters encoded incorrectly")
	}
	if _, err := encodeCP1251("∑"); err == nil {
		t.Fatal("unrepresentable query silently substituted")
	}
}

func TestMathNetDecodedSecretsClearAllEvidence(t *testing.T) {
	s := &Sweeper{CredentialsEnv: writeTest(t, "credentials.env", fixtureEnv, 0600)}
	keys, err := s.loadCredentials()
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range []string{
		`<a href="/eng/test/124">s2-fixture-&#118;alue</a>`,
		`<a href="/php/archive.phtml?wshow=paper&amp;id=s2-fixture-%76alue">unsafe link</a>`,
	} {
		page := `<form>search</form><a href="/eng/test/123">safe result</a>` + hit
		a := newProviderAdapter("mathnet_ru", 200, "text/html", page, nil)
		a.keys = keys
		a.execute([]string{"topic"})
		if a.EffectiveStatus != "failed" || a.Reason != errWire.Error() || a.Evidence == nil || len(a.Evidence) != 0 {
			t.Error("decoded credential not rejected or partial evidence retained")
		}
	}
}

func TestMathNetSearchHeadersAndChallenge(t *testing.T) {
	t.Parallel()
	for _, blocked := range []bool{false, true} {
		s := mock(t, func(name string, w http.ResponseWriter, r *http.Request, _ string) bool {
			if name != "mathnet_ru" {
				return false
			}
			if !strings.HasPrefix(r.UserAgent(), "Mozilla/5.0") || r.Header.Get("Accept") != "text/html,application/xhtml+xml" {
				t.Error("mathnet browser headers lost")
			}
			if blocked {
				fmt.Fprint(w, `<form>search</form> <p>Cloudflare CAPTCHA</p>`)
			}
			return blocked
		})
		m := sample()
		m.DomainProfile, m.PublicSearchTerms = "bsu-control", []string{"control", "управление"}
		r := s.Sweep(t.Context(), m, Policy{})
		if covered(source(t, r, "mathnet_ru")) == blocked || (r.State == Incomplete) != blocked {
			t.Fatal("unexpected mathnet result", blocked, r.State)
		}
	}
}

func TestRepositoriesHALAPI(t *testing.T) {
	t.Run("title_and_hal_id_fallback", func(t *testing.T) {
		body := `{"response":{"numFound":2,"docs":[` +
			`{"title_s":["Exact Duality"],"label_s":"fallback","uri_s":"https://hal.science/hal-0001"},` +
			`{"label_s":"Label Only Title","halId_s":"hal-0002"}` +
			`]}}`
		a := newProviderAdapter("hal_api", http.StatusOK, "application/json", body, nil)
		if err := a.repositories("duality"); err != nil {
			t.Fatalf("repositories(hal_api) err = %v", err)
		}
		if len(a.Evidence) != 2 {
			t.Fatalf("got %d evidence entries, want 2", len(a.Evidence))
		}
		if a.Evidence[0].Title != "Exact Duality" || a.Evidence[0].URL != "https://hal.science/hal-0001" {
			t.Fatalf("unexpected doc 0: %+v", a.Evidence[0])
		}
		if a.Evidence[1].Title != "Label Only Title" || a.Evidence[1].URL != "https://hal.science/hal-0002" {
			t.Fatalf("unexpected doc 1: %+v", a.Evidence[1])
		}
	})

	t.Run("http_error", func(t *testing.T) {
		a := newProviderAdapter("hal_api", http.StatusInternalServerError, "application/json", `{}`, nil)
		if err := a.repositories("duality"); !errors.Is(err, errHTTP) {
			t.Fatalf("err = %v, want errHTTP", err)
		}
	})

	t.Run("count_mismatch_or_missing_uri", func(t *testing.T) {
		for _, body := range []string{
			`{"response":{"docs":[]}}`,
			`{"response":{"numFound":3,"docs":[]}}`,
			`{"response":{"numFound":1,"docs":[{"title_s":["No Link"]}]}}`,
		} {
			a := newProviderAdapter("hal_api", http.StatusOK, "application/json", body, nil)
			if err := a.repositories("duality"); !errors.Is(err, errWire) {
				t.Fatalf("body=%s: err = %v, want errWire", body, err)
			}
		}
	})
}

func TestRepositoriesMathOverflowAPI(t *testing.T) {
	t.Run("ok_without_more", func(t *testing.T) {
		body := `{"items":[{"title":"Spectral gap question","link":"https://mathoverflow.net/questions/12345"}],"has_more":false,"quota_remaining":250}`
		a := newProviderAdapter("mathoverflow_api", http.StatusOK, "application/json", body, nil)
		if err := a.repositories("spectral gap"); err != nil {
			t.Fatalf("repositories(mathoverflow_api) err = %v", err)
		}
		if len(a.Evidence) != 1 || a.Evidence[0].Title != "Spectral gap question" {
			t.Fatalf("unexpected evidence: %+v", a.Evidence)
		}
	})

	t.Run("has_more_returns_errCap", func(t *testing.T) {
		body := `{"items":[{"title":"Q1","link":"https://mathoverflow.net/questions/1"}],"has_more":true,"quota_remaining":10}`
		a := newProviderAdapter("mathoverflow_api", http.StatusOK, "application/json", body, nil)
		if err := a.repositories("q"); !errors.Is(err, errCap) {
			t.Fatalf("err = %v, want errCap", err)
		}
	})

	t.Run("wire_and_http_errors", func(t *testing.T) {
		aNet := newProviderAdapter("mathoverflow_api", 0, "", "", errors.New("boom"))
		if err := aNet.repositories("q"); err == nil {
			t.Fatal("expected network error")
		}
		for _, body := range []string{
			`{"items":[],"has_more":false}`,
			`{"items":[],"has_more":false,"quota_remaining":-1}`,
			`{"items":[{"title":"","link":"https://mathoverflow.net/q/1"}],"has_more":false,"quota_remaining":5}`,
		} {
			a := newProviderAdapter("mathoverflow_api", http.StatusOK, "application/json", body, nil)
			if err := a.repositories("q"); !errors.Is(err, errWire) {
				t.Fatalf("body=%s: err = %v, want errWire", body, err)
			}
		}
	})
}

func TestRepositoriesZenodoAPIAndUnknown(t *testing.T) {
	t.Run("integer_total_and_self_link_fallback", func(t *testing.T) {
		body := `{"hits":{"total":2,"hits":[` +
			`{"metadata":{"title":"Dataset A"},"links":{"self_html":"https://zenodo.org/records/1"}},` +
			`{"metadata":{"title":"Dataset B"},"links":{"self":"https://zenodo.org/api/records/2"}}` +
			`]}}`
		a := newProviderAdapter("zenodo_api", http.StatusOK, "application/json", body, nil)
		if err := a.repositories("dataset"); err != nil {
			t.Fatalf("repositories(zenodo_api) err = %v", err)
		}
		if len(a.Evidence) != 2 || a.Evidence[1].URL != "https://zenodo.org/api/records/2" {
			t.Fatalf("unexpected evidence: %+v", a.Evidence)
		}
	})

	t.Run("object_total_value", func(t *testing.T) {
		body := `{"hits":{"total":{"value":1},"hits":[{"metadata":{"title":"Object Total"},"links":{"self_html":"https://zenodo.org/records/3"}}]}}`
		a := newProviderAdapter("zenodo_api", http.StatusOK, "application/json", body, nil)
		if err := a.repositories("dataset"); err != nil {
			t.Fatalf("repositories(zenodo_api) err = %v", err)
		}
		if len(a.Evidence) != 1 || a.Evidence[0].Title != "Object Total" {
			t.Fatalf("unexpected evidence: %+v", a.Evidence)
		}
	})

	t.Run("wire_and_http_errors", func(t *testing.T) {
		aErr := newProviderAdapter("zenodo_api", http.StatusBadGateway, "application/json", `{}`, nil)
		if err := aErr.repositories("q"); !errors.Is(err, errHTTP) {
			t.Fatalf("err = %v, want errHTTP", err)
		}
		for _, body := range []string{
			`{"hits":{"total":"bad","hits":[]}}`,
			`{"hits":{"total":null,"hits":[]}}`,
			`{"hits":{"total":{"value":2},"hits":[]}}`,
			`{"hits":{"total":1,"hits":[{"metadata":{"title":"Missing Link"},"links":{}}]}}`,
		} {
			a := newProviderAdapter("zenodo_api", http.StatusOK, "application/json", body, nil)
			if err := a.repositories("q"); !errors.Is(err, errWire) {
				t.Fatalf("body=%s: err = %v, want errWire", body, err)
			}
		}
	})

	t.Run("unknown_repository_noop", func(t *testing.T) {
		a := newProviderAdapter("other_source", http.StatusOK, "application/json", `{}`, nil)
		if err := a.repositories("q"); err != nil {
			t.Fatalf("unknown repository returned err = %v", err)
		}
	})
}
