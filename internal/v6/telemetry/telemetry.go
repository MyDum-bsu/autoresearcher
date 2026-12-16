// Package telemetry preserves the v6 API over the shared telemetry store.
package telemetry

import (
	"html/template"
	"os"
	"path/filepath"

	ledger "autoresearcher/internal/telemetry"
)

type Store = ledger.Store
type Event = ledger.Event
type Report = ledger.LemmaReport
type TrackSummary = ledger.TrackSummary

func Open(dbPath string) (*Store, error) { return ledger.Open(dbPath) }

// WriteHTML renders a standalone archival HTML report of telemetry metrics.
func WriteHTML(rep Report, outPath string) error {
	const tpl = `<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Autoresearcher v6 Telemetry Report</title>
<style>
body{font-family:Georgia,serif;background:#EFEAE0;color:#1C1917;margin:0;padding:32px;line-height:1.5}
.wrap{max-width:1040px;margin:0 auto}
h1{font-size:28px;margin:0 0 8px;color:#1F4E3D}
.sub{color:#57534E;font-family:monospace;font-size:13px;margin-bottom:24px}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(180px,1fr));gap:14px;margin-bottom:24px}
.card{background:#FCFBF7;border:1px solid #D6CFC2;border-radius:10px;padding:16px;box-shadow:0 2px 6px rgba(28,25,23,.06)}
.k{font-size:12px;color:#57534E;text-transform:uppercase;letter-spacing:.05em}
.v{font-size:26px;font-family:monospace;font-variant-numeric:tabular-nums;color:#1F4E3D;margin-top:4px}
table{width:100%;border-collapse:collapse;background:#FCFBF7;border:1px solid #D6CFC2;border-radius:10px;overflow:hidden}
th,td{padding:10px 12px;border-bottom:1px solid #E5DEC9;text-align:left;font-size:13px;font-family:monospace;font-variant-numeric:tabular-nums}
th{background:#E5DEC9;color:#1C1917}
</style></head><body><div class="wrap">
<h1>Autoresearcher v6 — Telemetry Efficiency Report</h1>
<div class="sub">Runs: {{.TotalRuns}} | Events: {{.TotalEvents}} | Proved Lemmas: {{.ProvedLemmas}}</div>
<div class="grid">
  <div class="card"><div class="k">Cascade Hit Rate</div><div class="v">{{printf "%.1f%%" (mul100 .TacticCascadeHitRate)}}</div></div>
  <div class="card"><div class="k">Median REPL Latency</div><div class="v">{{printf "%.1f ms" .MedianReplLatencyMS}}</div></div>
  <div class="card"><div class="k">Avg Compression Ratio</div><div class="v">{{printf "%.3f" .AvgCompressionRatio}}</div></div>
  <div class="card"><div class="k">Sorry Velocity</div><div class="v">{{printf "%.2f" .SorryVelocity}}</div></div>
  <div class="card"><div class="k">Pass Rate</div><div class="v">{{printf "%.1f%%" (mul100 .PassRate)}}</div></div>
  <div class="card"><div class="k">Pruned Branches</div><div class="v">{{.TotalPrunedBranches}}</div></div>
</div>
<table><thead><tr><th>Track</th><th>Events</th><th>Proved</th><th>Cascade Hit</th><th>Median REPL (ms)</th><th>Compression</th></tr></thead><tbody>
{{range $k, $v := .PerTrack}}
<tr><td>{{$k}}</td><td>{{$v.TotalEvents}}</td><td>{{$v.ProvedLemmas}}</td><td>{{printf "%.1f%%" (mul100 $v.TacticCascadeHitRate)}}</td><td>{{printf "%.1f" $v.MedianReplLatencyMS}}</td><td>{{printf "%.3f" $v.AvgCompressionRatio}}</td></tr>
{{end}}
</tbody></table>
</div></body></html>`

	t, err := template.New("telemetry").Funcs(template.FuncMap{
		"mul100": func(v float64) float64 { return v * 100.0 },
	}).Parse(tpl)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return err
	}
	f, err := os.Create(outPath)
	if err != nil {
		return err
	}
	defer f.Close()
	return t.Execute(f, rep)
}
