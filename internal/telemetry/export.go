package telemetry

import (
	"fmt"
	"html"
	"sort"
	"strconv"
	"strings"
)

func (r Report) rows() [][]string {
	rows := [][]string{{"Track", "Candidate", "Wall (s)", "In", "Out", "USD", "Lean", "Sorry Δ", "Pass", "Duplicate", "Weaker", "Review", "Verified", "Dead ends", "USD / proof"}}
	add := func(t, c string, m Metrics) {
		cost := "—"
		if m.CostPerVerified != nil {
			cost = fmt.Sprintf("%.4f", *m.CostPerVerified)
		}
		n := strconv.Itoa
		rows = append(rows, []string{t, c, fmt.Sprintf("%.3f", m.WallMS/1000), n(m.TokensIn), n(m.TokensOut), fmt.Sprintf("%.4f", m.CostUSD), n(m.LeanAttempts), n(m.SorryBurned), n(m.Passed), n(m.Duplicate), n(m.Weaker), n(m.Manual), n(m.Verified), n(m.DeadEnds), cost})
	}
	add("All", "All", r.Total)
	var tracks []string
	for t := range r.Tracks {
		tracks = append(tracks, t)
	}
	sort.Strings(tracks)
	for _, t := range tracks {
		add(t, "All", *r.Tracks[t])
	}
	for _, c := range r.Candidates {
		add(c.Track, c.ID, c.Metrics)
	}
	return rows
}
func (r Report) Markdown() string {
	var b strings.Builder
	b.WriteString("# Research efficiency\n\n")
	escape := strings.NewReplacer("|", "&#124;", "\n", " ", "\r", " ", "\\", "&#92;")
	for i, row := range r.rows() {
		for j, v := range row {
			row[j] = escape.Replace(html.EscapeString(v))
		}
		fmt.Fprintf(&b, "| %s |\n", strings.Join(row, " | "))
		if i == 0 {
			b.WriteString("|" + strings.Repeat(" --- |", len(row)) + "\n")
		}
	}
	return b.String()
}

func (r Report) SVG() string {
	var b strings.Builder
	b.WriteString(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 820 218" role="img" aria-label="Cumulative verified novel theorems by active day, UTC" font-family="sans-serif" font-size="14" fill="#233539"><rect width="820" height="218" fill="#f5f4ee"/><text x="26" y="30">Cumulative verified theorems · UTC</text>`)
	if len(r.Trend) == 0 {
		return b.String() + `<text x="26" y="100">No events</text></svg>`
	}
	denom := max(1, len(r.Trend)-1)
	total := 0
	var points strings.Builder
	for i, d := range r.Trend {
		total += d.Verified
		x := 64 + 690*float64(i)/float64(denom)
		y := 167 - 110*float64(total)/float64(max(1, r.Total.Verified))
		fmt.Fprintf(&points, "%.2f,%.2f ", x, y)
		fmt.Fprintf(&b, `<circle cx="%.2f" cy="%.2f" r="3" fill="#0072b2"><title>%s · %d</title></circle>`, x, y, html.EscapeString(d.Date), total)
		if i == 0 || i == len(r.Trend)-1 {
			fmt.Fprintf(&b, `<text x="%.2f" y="197" text-anchor="middle">%s</text><text x="%.2f" y="%.2f">%d</text>`, x, html.EscapeString(d.Date), x+9, y-7, total)
		}
	}
	fmt.Fprintf(&b, `<polyline points="%s" fill="none" stroke="#0072b2" stroke-width="2"/></svg>`, points.String())
	return b.String()
}
func (r Report) HTML() string {
	var b strings.Builder
	b.WriteString(`<!doctype html><html lang="en"><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>Research efficiency</title><style>body{background:#f5f4ee;color:#203639;margin:4vw;font:15px system-ui;font-variant-numeric:tabular-nums}h1{font:2.5rem Georgia,serif}svg{max-width:820px;width:100%}div{overflow:auto}table{border-collapse:collapse;width:100%;white-space:nowrap}th,td{padding:12px 10px;text-align:right;border-bottom:1px solid #b9c7c4}tr:nth-child(2){background:#dcebf3}td:nth-child(-n+2),th:nth-child(-n+2){text-align:left}</style><h1>Research efficiency</h1>`)
	b.WriteString(r.SVG())
	b.WriteString("<div><table>")
	for i, row := range r.rows() {
		tag := "td"
		if i == 0 {
			tag = "th"
		}
		b.WriteString("<tr>")
		for _, v := range row {
			fmt.Fprintf(&b, "<%s>%s</%s>", tag, html.EscapeString(v), tag)
		}
		b.WriteString("</tr>")
	}
	return b.String() + "</table></div></html>\n"
}
