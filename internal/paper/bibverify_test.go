package paper

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"autoresearcher/internal/novelty"
)

func testRoot(t *testing.T) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { root.Close() })
	return root
}

func putTest(t *testing.T, root *os.Root, name string, b []byte) {
	t.Helper()
	if err := root.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := root.WriteFile(name, b, 0600); err != nil {
		t.Fatal(err)
	}
}

func readTest(t *testing.T, root *os.Root, name string) []byte {
	t.Helper()
	b, err := root.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func hasCode(fs []Contour0Finding, c Contour0Code) bool {
	return slices.ContainsFunc(fs, func(f Contour0Finding) bool { return f.Code == c && f.Severity == "FATAL" && f.FindingID != "" })
}

func TestAW02GoldenSurnames(t *testing.T) {
	b, err := os.ReadFile("testdata/surname_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Author, Surname, Registry string
		Match                     bool
	}
	if err := json.Unmarshal(b, &cases); err != nil || len(cases) < 10 {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := extractFirstSurname(c.Author); got != c.Surname {
			t.Errorf("%s, got %s", c.Author, got)
		}
		if sameSurname(c.Author, c.Registry) != c.Match || sameSurname(c.Registry, c.Author) != c.Match {
			t.Errorf("identity: %+v", c)
		}
	}
	if len(transliteration) != 33 || transliterate("АБВГДЕЁЖЗИЙКЛМНОПРСТУФХЦЧШЩЪЫЬЭЮЯ") != "abvgdeezhziiklmnoprstufkhtschshshchyeyuya" {
		t.Fatal("Russian alphabet drift")
	}
	if got := foldCrossScript("kh ye iu ia ii iy yy yj ij tc tz ks"); got != "h e yu ya i i y y i ts ts x" {
		t.Error(got)
	}
}

func TestAW02JaccardBoundaries(t *testing.T) {
	words := "a b c d e f g h i j k l m n o p q r s t"
	for _, c := range []struct {
		a, b   string
		search bool
		score  float64
		want   bool
	}{
		{"A b a c", "a b c d", false, 0.75, true}, {"a b c", "a b c d", true, 0.75, false},
		{"a b", "a b c d e f", false, 1.0 / 3, false}, {"a b c d e f g h i j k l m n o p q", words, true, 0.85, true},
		{"a b c d e f g h i j k l m n o p", words, true, 0.8, false}, {"", "", false, 0, false},
		{"Функция Харина", "Funktsiya Harina", false, 1, true}, {"Harin", "Kharin", false, 0, false},
	} {
		s, ok := titleMatch(c.a, c.b, c.search)
		if ok != c.want || s != c.score {
			t.Errorf("%+v → %v %v", c, s, ok)
		}
	}
}

const testBib = `@article{one, author={Kharin, A. and Smith, Jane}, title={Sharp {LP} bounds}, year=2025, doi={10.1234/ONE}}`
const crossItem = `{"DOI":"10.1234/one","title":["Sharp LP bounds"],"author":[{"family":"Kharin","given":"A."}],"published":{"date-parts":[[2025,1]]},"abstract":"Verified metadata"}`
const crossResponse = `{"status":"ok","message":` + crossItem + `}`
const openResponse = `{"doi":"https://doi.org/10.1234/one","title":"Sharp LP bounds","publication_year":2025,"authorships":[{"author":{"display_name":"A. Kharin"}}],"abstract_inverted_index":{"metadata":[1],"Verified":[0]}}`
const atomResponse = `<feed xmlns="http://www.w3.org/2005/Atom" xmlns:arxiv="http://arxiv.org/schemas/atom"><entry><id>http://arxiv.org/abs/2501.12345v2</id><author><name>А. Харин</name></author><title>Sharp LP bounds</title><summary>Abstract</summary><published>2024-10-01T12:00:00Z</published><arxiv:doi>10.1234/one</arxiv:doi></entry></feed>`
const mathResponse = `<html><head><meta name="citation_title" content="Sharp LP bounds"><meta name="citation_author" content="А. Харин"><meta content="2026/01/01" name="citation_date"><meta name="citation_abstract" content="Sharp &amp; exact"></head></html>`

func TestBibTeXAndOccurrences(t *testing.T) {
	bib := `% comment
@comment{not a paper}
@string{tm = "Sharp "}
@article(one, title=tm # " {LP} bounds", author={A. Kharin and B. Smith},year="2025",month=jan,doi={https://doi.org/10.1234/ONE},)
@misc{two, author="Smith, A.", title={A {nested, {Title}}},year={2024},url={https://arxiv.org/abs/2501.12345}}`
	entries, err := parseBib([]byte(bib))
	if err != nil || len(entries) != 2 || entries[1].ids[0] != "arxiv:2501.12345" || entries[0].ids[0] != "doi:10.1234/one" {
		t.Fatal(entries, err)
	}
	for _, bad := range []string{"", testBib + testBib, testBib[:len(testBib)-1], strings.Replace(testBib, "year=", "year=2025,year=", 1), strings.Replace(testBib, "2025", "00", 1), strings.Replace(testBib, "10.1234/ONE", "https://example.test/bad", 1), "@preamble{malicious}" + testBib, "@article{key,title=unknown}", "@book{broken"} {
		if _, err := parseBib([]byte(bad)); err == nil {
			t.Errorf("accepted invalid bibliography %s", bad)
		}
	}
	tex := `% \begin{thebibliography}{9} \cite{absent}
Escaped \% remains \citep*[see {a[b]}][p. 2]{one, two} \cite{one}. % \cite{no}
\\cite{ignored} \\% \cite{alsoignored}
\citet
 [n. 3]{two} \nocite{*}`
	occ, code := ExtractCitations(tex)
	if code != "" || len(occ) != 4 {
		t.Fatal(code, occ)
	}
	for i, want := range []string{"CITE-one-L2-1", "CITE-two-L2-2", "CITE-one-L2-3", "CITE-two-L4-1"} {
		if occ[i].OccurrenceID != want || strings.Contains(occ[i].ContextSnippet, "{no}") {
			t.Error(occ[i])
		}
	}
	for _, bad := range []string{`\begin {thebibliography}{9}`, "\\begin%\n{thebibliography}", `\bibitem{one}`} {
		if _, code := ExtractCitations(bad); code != C0BibInline {
			t.Error(bad, code)
		}
	}
	for _, bad := range []string{`\cite{one,}`, `\cite{`, `\cite[see]{\dynamic}`, `\cite[unclosed{one}`} {
		if _, code := ExtractCitations(bad); code != C0BibInvalid {
			t.Error(bad, code)
		}
	}
}

type testRoundTrip func(*http.Request) (*http.Response, error)

func (f testRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func httpReply(status int, body string) (*http.Response, error) {
	return &http.Response{StatusCode: status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func bibRoot(t *testing.T) *os.Root {
	t.Helper()
	root := testRoot(t)
	putTest(t, root, texFile, []byte(`\cite{one}`))
	putTest(t, root, bibFile, []byte(testBib))
	putTest(t, root, extractsFile, []byte("# Frozen sources\n- DOI `10.1234/one`. Physical pp. 1–2 (printed 111–112), SHA-256 `"+strings.Repeat("a", 64)+"`."))
	return root
}

func onlyCrossref(t *testing.T) BibOptions {
	t.Helper()
	return BibOptions{Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != "GET" || req.URL.Scheme != "https" || req.URL.Host != crossrefHost || req.URL.Path != "/works/10.1234/one" || req.URL.RawQuery != "" {
			t.Fatal("unexpected request", req.URL)
		}
		return httpReply(200, crossResponse)
	})}
}

func TestRC01ExactExtractSourceBinding(t *testing.T) {
	root := bibRoot(t)
	sha := strings.Repeat("b", 64)
	src := string(readTest(t, root, extractsFile)) + `
- canonical_id: arXiv:2501.12345
  - source_pdf_sha256: ` + sha + `
  - verified_pages: [3, 5, 7-9]

## Another paper
canonical_id: MathNet:sm1234
source_pdf_sha256: ` + strings.Repeat("c", 64) + `
verified_pages: [11]

- DOI 10.1234/other with no page evidence.
- A different source, physical page 7, SHA-256 ` + sha
	bindings, err := ParseSourceExtracts([]byte(src))
	if err != nil || len(bindings) != 3 || !slices.Equal(bindings["arxiv:2501.12345"].VerifiedPages, []int{3, 5, 7, 8, 9}) || !slices.Equal(bindings["doi:10.1234/one"].VerifiedPages, []int{1, 2}) {
		t.Fatal(bindings, err)
	}
	if _, err := ParseSourceExtracts([]byte(src + "\n" + src)); err == nil {
		t.Fatal("duplicate source accepted")
	}
	if _, err := ParseSourceExtracts([]byte(strings.Replace(src, "[11]", "[0]", 1))); err == nil {
		t.Fatal("accepted page zero")
	}
	putTest(t, root, extractsFile, []byte(src))
	other := strings.NewReplacer("{one,", "{other,", "10.1234/ONE", "10.1234/other").Replace(testBib)
	putTest(t, root, bibFile, []byte(testBib+"\n"+other))
	calls := 0
	v, err := VerifyBib(t.Context(), root, BibOptions{Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		return httpReply(200, strings.ReplaceAll(crossResponse, "10.1234/one", strings.TrimPrefix(req.URL.Path, "/works/")))
	})})
	if err != nil || len(v.Findings) != 0 || calls != 2 || len(v.Occurrences) != 1 || !v.Entries["other"].Verified {
		t.Fatal(v, err, calls)
	}
	if b := v.Entries["one"].ExtractSourceBinding; b.SourcePDFSHA256 != strings.Repeat("a", 64) || b.CanonicalID != "doi:10.1234/one" || !slices.Equal(b.VerifiedPages, []int{1, 2}) {
		t.Fatal(b)
	}
	if v.Entries["other"].ExtractSourceBinding.SourcePDFSHA256 != "" {
		t.Fatal("borrowed pages from another DOI")
	}
	if sumBytes(readTest(t, root, extractsFile)) != v.SourceExtractsSHA256 || sumBytes(readTest(t, root, bibFile)) != v.ReferencesBibSHA256 {
		t.Fatal("not bound to exact input bytes")
	}
	var disk BibVerification
	if err := novelty.Decode(readTest(t, root, bibReportFile), &disk); err != nil {
		t.Fatal(err)
	}
}

func TestAW02RegistryMatching(t *testing.T) {
	for _, c := range []struct {
		name, body string
		code       Contour0Code
	}{
		{"exact", crossResponse, ""},
		{"wrong id", strings.Replace(crossResponse, "10.1234/one", "10.1234/other", 1), C0BibMismatch},
		{"first surname", strings.Replace(crossResponse, "Kharin", "Harin", 1), C0BibMismatch},
		{"title threshold", strings.Replace(crossResponse, "Sharp LP bounds", "Sharp LP bounds II", 1), ""},
		{"below threshold", strings.Replace(crossResponse, "Sharp LP bounds", "Sharp LP bounds II revisited", 1), C0BibMismatch},
		{"year plus one", strings.Replace(crossResponse, "2025", "2026", 1), ""},
		{"year minus one", strings.Replace(crossResponse, "2025", "2024", 1), ""},
		{"too recent", strings.Replace(crossResponse, "2025", "2027", 1), C0BibMismatch},
		{"too old", strings.Replace(crossResponse, "2025", "2023", 1), C0BibMismatch},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, err := VerifyBib(t.Context(), bibRoot(t), BibOptions{Transport: testRoundTrip(func(*http.Request) (*http.Response, error) { return httpReply(200, c.body) })})
			if err != nil || (c.code != "" && !hasCode(v.Findings, c.code)) || v.Entries["one"].Verified != (c.code == "") {
				t.Fatal(v, err)
			}
			if c.code != "" && v.Entries["one"].ExtractSourceBinding.CanonicalID != "" {
				t.Fatal("mismatched entry acquired page authority")
			}
		})
	}
}

func TestAW02DualIDs(t *testing.T) {
	dual := strings.Replace(testBib, "year=", "eprint={2501.12345}, archivePrefix={arXiv}, year=", 1)
	for _, c := range []struct {
		change, replacement string
		code                Contour0Code
	}{
		{"bounds", "bounds", ""}, {"bounds", "results", C0BibConflict}, {"Харин", "Другой", C0BibConflict}, {"10.1234/one", "10.1234/two", C0BibConflict}, {"2024", "2018", C0BibConflict}, {"2501.12345v2", "2501.54321v1", C0BibConflict},
	} {
		t.Run(c.change, func(t *testing.T) {
			root := bibRoot(t)
			putTest(t, root, bibFile, []byte(dual))
			var calls []string
			v, err := VerifyBib(t.Context(), root, BibOptions{Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
				calls = append(calls, req.URL.Host)
				if len(calls) == 1 {
					return httpReply(200, crossResponse)
				}
				if req.URL.Path != "/api/query" || req.URL.Query().Get("id_list") != "2501.12345" {
					t.Fatal(req.URL)
				}
				return httpReply(200, strings.ReplaceAll(atomResponse, c.change, c.replacement))
			})})
			if err != nil || !slices.Equal(calls, []string{crossrefHost, arxivHost}) || (c.code != "" && !hasCode(v.Findings, c.code)) || v.Entries["one"].Verified != (c.code == "") {
				t.Fatal(err, calls, v)
			}
		})
	}
}

func TestStrictIdentityAndMultiCitations(t *testing.T) {
	for _, id := range []string{"doi:2501.12345", "arxiv:10.1234/one", "mathnet:10.1234/one", "10.1234/../one", "https://doi.org@127.0.0.1/10.1234/one"} {
		if canonicalID(id, "") != "" {
			t.Error("conflicting or unsafe identity", id)
		}
	}
	if _, err := recordIDs(map[string]string{"url": "https://doi.org/invalid"}); err == nil {
		t.Fatal("invalid identifier became a title search")
	}
	occ, code := ExtractCitations(`\parencites[pre][3]{one}[4]{two} \textcite{one} \citeauthor{two}`)
	if code != "" || len(occ) != 4 || occ[1].BibKey != "two" || occ[3].OccurrenceID != "CITE-two-L1-4" {
		t.Fatal(code, occ)
	}
	if _, err := ParseSourceExtracts([]byte("canonical_id: doi:10.1234/one\nsource_pdf_sha256: " + strings.Repeat("a", 64) + "\nverified_pages: [1, wrong]")); err == nil {
		t.Fatal("partial page list accepted")
	}
	raw, err := decodeMathNet([]byte{0xd5, 0xe0, 0xf0, 0xe8, 0xed}, "text/html; charset=windows-1251")
	if err != nil || string(raw) != "Харин" {
		t.Fatal(string(raw), err)
	}
	if _, err := decodeMathNet([]byte{0x98}, "text/html; charset=windows-1251"); err == nil {
		t.Fatal("invalid encoding accepted")
	}
}

func TestAW02AmbiguousTitleSearch(t *testing.T) {
	root := bibRoot(t)
	putTest(t, root, bibFile, []byte(strings.Replace(testBib, ", doi={10.1234/ONE}", "", 1)))
	other := strings.Replace(crossItem, "10.1234/one", "10.1234/two", 1)
	v, err := VerifyBib(t.Context(), root, BibOptions{Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != crossrefHost || req.URL.Query().Get("query.title") == "" {
			t.Fatal("expected a title search", req.URL)
		}
		return httpReply(200, `{"message":{"items":[`+crossItem+`,`+other+`]}}`)
	})})
	entry := v.Entries["one"]
	if err != nil || !hasCode(v.Findings, C0BibMismatch) || entry.TitleJaccard != 1 || entry.Verified || entry.ExtractSourceBinding.CanonicalID != "" {
		t.Fatal("tied exact matches must not confer source authority", v, err)
	}
}

func TestAW02SearchArxivAndMathNet(t *testing.T) {
	for _, c := range []struct {
		field, host, reply, id string
		code                   Contour0Code
	}{
		{"", crossrefHost, `{"message":{"items":[` + crossItem + `]}}`, "doi:10.1234/one", ""},
		{"", crossrefHost, `{"message":{"items":[` + strings.Replace(crossItem, "bounds", "bounds II", 1) + `]}}`, "", C0BibMismatch},
		{"", crossrefHost, `{"message":{"items":[]}}`, "", C0BibPhantom},
		{"eprint={2501.12345}", arxivHost, atomResponse, "arxiv:2501.12345", ""},
		{"eprint={2501.12345v1}", arxivHost, atomResponse, "arxiv:2501.12345v2", C0BibMismatch},
		{"mathnet={sm1234}", mathnetHost, mathResponse, "mathnet:sm1234", ""},
		{"url={https://www.mathnet.ru/eng/sm1234}", mathnetHost, mathResponse, "mathnet:sm1234", ""},
	} {
		t.Run(c.host+c.field, func(t *testing.T) {
			root := bibRoot(t)
			putTest(t, root, bibFile, []byte(strings.Replace(testBib, "doi={10.1234/ONE}", c.field, 1)))
			v, err := VerifyBib(t.Context(), root, BibOptions{Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
				if req.URL.Host != c.host || req.URL.Scheme != "https" || c.host == crossrefHost && req.URL.Query().Get("query.title") == "" {
					t.Fatal(req.URL)
				}
				return httpReply(200, c.reply)
			})})
			if err != nil || v.Entries["one"].CanonicalID != c.id || v.Entries["one"].Verified != (c.code == "") || (c.code != "" && !hasCode(v.Findings, c.code)) {
				t.Fatal(v, err)
			}
		})
	}
}

func testCredentials(t *testing.T) novelty.RegistryCredentials {
	t.Helper()
	file := filepath.Join(t.TempDir(), "credentials.env")
	if err := os.WriteFile(file, []byte("OPENALEX_API_KEY=fixture/key==\nGITHUB_READONLY_TOKEN=another-token\n"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := novelty.LoadRegistryCredentials(file)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAW02FallbackOnlyOnTransientCrossref(t *testing.T) {
	for _, status := range []int{404, 401, 403, 400, 302, 429, 500, 503, 599, 0, -1} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			creds := testCredentials(t)
			v, err := VerifyBib(t.Context(), bibRoot(t), BibOptions{Credentials: creds, Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					if req.URL.Host != crossrefHost || req.URL.RawQuery != "" {
						t.Fatal("sent key to Crossref")
					}
					if status == 0 {
						return nil, context.DeadlineExceeded
					}
					if status == -1 {
						return nil, errors.New("permanent transport failure")
					}
					r, _ := httpReply(status, "not found")
					r.Header.Set("Location", "http://127.0.0.1/")
					return r, nil
				}
				if req.URL.Host != openAlexHost || req.URL.Query().Get("api_key") != creds.OpenAlexKey() {
					t.Fatal("redirect or wrong fallback")
				}
				return httpReply(200, openResponse)
			})})
			switch {
			case status == 404:
				if calls != 1 || err != nil || !hasCode(v.Findings, C0BibPhantom) {
					t.Fatal(calls, v, err)
				}
			case status == 429 || status >= 500 || status == 0:
				if calls != 2 || err != nil || !v.Entries["one"].Verified || v.Entries["one"].Abstract != "Verified metadata" {
					t.Fatal(calls, v, err)
				}
			default:
				if calls != 1 || err == nil {
					t.Fatal("illegal fallback", calls, err)
				}
			}
		})
	}
}

func TestOpenAlexTransportErrorsWithKey(t *testing.T) {
	creds := testCredentials(t)
	for _, status := range []int{429, 503} {
		for _, tc := range []struct {
			name        string
			cause, want error
		}{
			{"timeout", context.DeadlineExceeded, errRegistry},
			{"network", errors.New("connection refused"), errRegistry},
			{"cancel", context.Canceled, context.Canceled},
		} {
			t.Run(fmt.Sprintf("%d/%s", status, tc.name), func(t *testing.T) {
				root := bibRoot(t)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				var calls []string
				v, err := VerifyBib(ctx, root, BibOptions{Credentials: creds, Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
					calls = append(calls, req.URL.Host)
					if req.URL.Host == crossrefHost {
						return httpReply(status, "unavailable")
					}
					if req.URL.Host != openAlexHost || req.URL.Query().Get("api_key") != creds.OpenAlexKey() {
						t.Fatal("wrong fallback credential or host")
					}
					if tc.cause == context.Canceled {
						cancel()
					}
					return nil, tc.cause
				})})
				if !slices.Equal(calls, []string{crossrefHost, openAlexHost}) || err == nil || err != tc.want || creds.ContainsSecret(err.Error()) || hasCode(v.Findings, C0SecretLeak) {
					t.Fatal("expected a sanitized infrastructure failure after keyed fallback")
				}
				if _, err := root.Stat(bibReportFile); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("published a report after transport failure")
				}
			})
		}
	}
}

func TestOpenAlexInvertedIndex(t *testing.T) {
	w := openAlexWork{Inverted: map[string][]int{"two": {5}, "one": {2, 9}}}
	if got, err := w.work(); err != nil || got.abstract != "one two one" {
		t.Fatal(got.abstract, err)
	}
	if got, err := invertedAbstract(map[string][]int{"last": {65535}}); err != nil || got != "last" {
		t.Fatal("last allowed position", got, err)
	}
	for name, bad := range map[string]map[string][]int{
		"past last position":  {"a": {65536}},
		"negative":            {"a": {-1}},
		"huge":                {"a": {math.MaxInt}},
		"duplicate":           {"a": {1}, "b": {1}},
		"empty word":          {"": {0}},
		"no positions":        {"a": {}},
		"oversized expansion": {strings.Repeat("a", 1<<20): {0, 1, 2, 3}},
	} {
		w.Inverted = bad
		if _, err := w.work(); !errors.Is(err, errRegistry) {
			t.Errorf("accepted %s index: %v", name, err)
		}
	}
}

func TestRegistryResponseLimit(t *testing.T) {
	const limit = 4 << 20
	for _, n := range []int{limit, limit + 1} {
		r := newBibResolver(BibOptions{Transport: testRoundTrip(func(*http.Request) (*http.Response, error) {
			return httpReply(200, strings.Repeat("a", n))
		})})
		got, err := r.get(t.Context(), crossrefHost, "/works", nil)
		if n == limit && (err != nil || len(got) != n) || n > limit && (!errors.Is(err, errRegistry) || got != nil) {
			t.Fatalf("response size %d: read %d bytes, err = %v", n, len(got), err)
		}
	}
}

func TestRegistryDialRejectsUnsafeEndpoints(t *testing.T) {
	// A canceled context prevents any network I/O even on a policy regression.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	reject := func(addr string) {
		t.Helper()
		if conn, err := registryDial(ctx, "tcp", addr); conn != nil || !errors.Is(err, errRegistry) {
			t.Errorf("did not reject %s before DNS or dial: %v", addr, err)
		}
	}
	reject("other.example:443")
	reject(crossrefHost + ":80")
	reject(openAlexHost + ":8443")
	for _, raw := range []string{
		"127.0.0.1", "::1", "10.0.0.1", "172.16.0.1", "192.168.1.2", "fd00::1", "169.254.169.254", "fe80::1",
		"::ffff:127.0.0.1", "::ffff:192.168.1.2", "::ffff:169.254.1.2", "::ffff:100.64.0.1", "100.64.0.0", "100.127.255.255",
		"0.1.2.3", "::ffff:0.255.255.255", "192.0.0.1", "192.0.0.255", "198.18.0.0", "::ffff:198.19.255.255",
		"240.0.0.0", "254.255.255.255", "64:ff9b::808:808", "64:ff9b::ffff:ffff", "100::1", "100::ffff:ffff:ffff:ffff",
		"192.0.2.1", "::ffff:198.51.100.42", "203.0.113.255", "64:ff9b:1:ffff::1", "2001:db8:ffff::1",
	} {
		reject(net.JoinHostPort(raw, "443"))
		// The same address must also be blocked as an allowlisted host's DNS answer.
		if allowedRegistryIP(netip.MustParseAddr(raw)) {
			t.Errorf("unsafe DNS answer accepted: %s", raw)
		}
	}
	for _, raw := range []string{"1.0.0.1", "100.63.255.255", "100.128.0.0", "192.0.1.1", "198.20.0.1", "2606:4700:4700::1111"} {
		if !allowedRegistryIP(netip.MustParseAddr(raw)) {
			t.Errorf("public DNS answer rejected: %s", raw)
		}
	}
}

func TestUA05FailClosedRedaction(t *testing.T) {
	creds := testCredentials(t)
	for _, field := range []string{"title", "URL", "abstract", "error", "fallback error", "serialized", "query"} {
		t.Run(field, func(t *testing.T) {
			root := bibRoot(t)
			if field == "serialized" {
				putTest(t, root, bibFile, []byte(strings.Replace(testBib, "doi={10.1234/ONE}", "mathnet={sm1234}", 1)))
			}
			if field == "query" {
				putTest(t, root, texFile, []byte(`\cite{one} fixture%2fkey%3D%3d`))
			}
			v, err := VerifyBib(t.Context(), root, BibOptions{Credentials: creds, Transport: testRoundTrip(func(req *http.Request) (*http.Response, error) {
				switch field {
				case "fallback error":
					if req.URL.Host == crossrefHost {
						return httpReply(429, "retry")
					}
					return nil, errors.New("unexpected credential in transport cause: " + creds.OpenAlexKey())
				case "title":
					return httpReply(200, strings.Replace(crossResponse, "Sharp", `fixture\u002fkey==`, 1))
				case "URL":
					return httpReply(200, strings.Replace(crossResponse, `"DOI":`, `"URL":"https://example.org/?key=fixture%2Fkey%3D%3D","DOI":`, 1))
				case "abstract":
					return httpReply(200, strings.Replace(crossResponse, "Verified metadata", "another-token", 1))
				case "error":
					return nil, errors.New("problem: fixture%2fkey%3d%3d")
				case "serialized":
					return httpReply(200, strings.Replace(mathResponse, "Sharp &amp; exact", "fixture&#47;key==", 1))
				default:
					t.Fatal("unsafe input reached network")
					return nil, nil
				}
			})})
			if err != nil || !hasCode(v.Findings, C0SecretLeak) || creds.ContainsSecret(fmt.Sprint(v)) {
				t.Fatal("tainted response returned or wrong code")
			}
			if _, err := root.Stat(bibReportFile); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("tainted artifact was published")
			}
		})
	}
}

func TestMandatoryBibAndUnknownCite(t *testing.T) {
	root := bibRoot(t)
	putTest(t, root, texFile, []byte(`\cite{absent}`))
	v, err := VerifyBib(t.Context(), root, onlyCrossref(t))
	if err != nil || !hasCode(v.Findings, C0BibInvalid) {
		t.Fatal(v, err)
	}
	putTest(t, root, texFile, []byte(`\begin{thebibliography}{1}`))
	if err := root.Remove(bibFile); err != nil {
		t.Fatal(err)
	}
	v, err = VerifyBib(t.Context(), root, onlyCrossref(t))
	if err != nil || !hasCode(v.Findings, C0BibInline) || !hasCode(v.Findings, C0BibInvalid) {
		t.Fatal(v, err)
	}
}
