package novelty

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ArXiv serializes calls across a discovery loop, including transient retries.
type ArXiv struct {
	client   *http.Client
	endpoint string
	interval time.Duration
	sem      chan struct{}
	next     time.Time
}

func NewArXiv() *ArXiv {
	return &ArXiv{
		client:   &http.Client{Timeout: 10 * time.Second, CheckRedirect: denyRedirect},
		endpoint: "https://export.arxiv.org/api/query",
		interval: 3 * time.Second,
		sem:      make(chan struct{}, 1),
	}
}

func (a *ArXiv) Search(ctx context.Context, keywords []string) ([]Paper, error) {
	var terms []string
	for _, k := range keywords {
		phrase := words(k)
		if phrase == "" || len(phrase) > 256 {
			return nil, errors.New("invalid arXiv keywords")
		}
		terms = append(terms, `all:"`+phrase+`"`)
	}
	if len(terms) == 0 || len(terms) > 12 {
		return nil, errors.New("supply 1 to 12 keywords")
	}
	params := url.Values{"search_query": {strings.Join(terms, " AND ")}, "sortBy": {"submittedDate"}, "sortOrder": {"descending"}, "max_results": {"10"}}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	select {
	case a.sem <- struct{}{}:
		defer func() { <-a.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	for attempt := 0; ; attempt++ {
		if delay := time.Until(a.next); delay > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
			}
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.endpoint+"?"+params.Encode(), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", "Autoresearcher/6.1")
		req.Header.Set("Accept", "application/atom+xml")
		resp, err := a.client.Do(req)
		a.next = time.Now().Add(a.interval)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if attempt == 0 {
				continue
			}
			return nil, errors.New("arXiv request failed")
		}
		if resp.StatusCode == http.StatusOK {
			defer resp.Body.Close()
			return parseFeed(resp.Body)
		}
		resp.Body.Close()
		if attempt > 0 || (resp.StatusCode != 429 && resp.StatusCode < 500) {
			return nil, fmt.Errorf("arXiv HTTP %d", resp.StatusCode)
		}
		if s := resp.Header.Get("Retry-After"); s != "" {
			then, err := http.ParseTime(s)
			if seconds, e := strconv.ParseUint(s, 10, 31); e == nil {
				then = time.Now().Add(time.Duration(seconds) * time.Second)
			} else if err != nil {
				return nil, errors.New("invalid arXiv retry time")
			}
			if then.After(a.next) {
				a.next = then
			}
		}
	}
}

func parseFeed(r io.Reader) ([]Paper, error) {
	var feed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		Totals  []string `xml:"http://a9.com/-/spec/opensearch/1.1/ totalResults"`
		Items   []struct {
			ID      string `xml:"id"`
			Title   string `xml:"title"`
			Summary string `xml:"summary"`
		} `xml:"entry"`
	}
	const limit = 2 << 20
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil || len(data) > limit || xmlDoc(data, &feed) != nil || len(feed.Totals) != 1 {
		return nil, errors.New("invalid or incomplete arXiv feed")
	}
	totalText := strings.TrimSpace(feed.Totals[0])
	total, err := strconv.Atoi(totalText)
	if totalText == "" || err != nil || total < 0 || len(feed.Items) != min(10, total) {
		return nil, errors.New("invalid or incomplete arXiv feed")
	}
	var papers []Paper
	for _, p := range feed.Items {
		u, err := url.Parse(p.ID)
		if err != nil || u.Host != "arxiv.org" || !strings.HasPrefix(u.Path, "/abs/") || strings.TrimSpace(p.Title) == "" || strings.EqualFold(p.Title, "error") || strings.TrimSpace(p.Summary) == "" {
			return nil, errors.New("invalid arXiv entry")
		}
		papers = append(papers, Paper{p.ID, p.Title, p.Summary})
	}
	return papers, nil
}
