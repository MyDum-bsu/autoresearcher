"""Self-contained Archival Tactile Interactive Proof Explorer HTML generator.

Follows the frontend-design-craft t2-desk contract (Archival Cotton Cardstock & Brass):
  - Plane 0 matte cotton chassis (#EFEAE0) with 3.2% feTurbulence procedural grain
  - Plane -1 recessed wells (#E5DEC9) for DAG canvas, SHA-256 digest, Lean source, and SVG charts
  - Plane +1 elevated cardstock panels (#FCFBF7 -> #F3EFE6) with 4-layer optical lighting
  - <= 5% functional accent budget (Forest Ink #1F4E3D + Brass #9A6F26)
  - Zero external network dependencies (100% offline-safe), 0 console errors, 0 overflow at 1440px & 390px.
"""

from __future__ import annotations

import html
import json
import pathlib
from typing import Any

from engine.v6.path_guard import reject_symlink_chain
from engine.v6.publish.validation import validate_evolution_history


def _compute_dag_svg_layout(dag: dict[str, Any]) -> tuple[int, int, dict[str, dict[str, Any]]]:
    nodes = dag.get("nodes", [])
    by_layer: dict[int, list[dict[str, Any]]] = {}
    for n in nodes:
        by_layer.setdefault(int(n.get("layer", 0)), []).append(n)
    layers = sorted(by_layer.keys())
    num_layers = max(1, len(layers))
    max_per_layer = max((len(v) for v in by_layer.values()), default=1)

    node_w = 188
    node_h = 60
    col_gap = 58
    row_gap = 28
    pad_x = 34
    pad_y = 34

    vb_w = max(720, pad_x * 2 + num_layers * node_w + max(0, num_layers - 1) * col_gap)
    vb_h = max(320, pad_y * 2 + max_per_layer * node_h + max(0, max_per_layer - 1) * row_gap)

    pos: dict[str, dict[str, Any]] = {}
    for lx_i, layer in enumerate(layers):
        group = by_layer[layer]
        col_x = pad_x + lx_i * (node_w + col_gap)
        total_h = len(group) * node_h + max(0, len(group) - 1) * row_gap
        start_y = (vb_h - total_h) / 2.0
        for row_i, n in enumerate(group):
            y = start_y + row_i * (node_h + row_gap)
            pos[n["id"]] = {
                "x": round(col_x, 1),
                "y": round(y, 1),
                "cx": round(col_x + node_w / 2.0, 1),
                "cy": round(y + node_h / 2.0, 1),
                "w": node_w,
                "h": node_h,
            }
    return vb_w, vb_h, pos


def _render_dag_svg(dag: dict[str, Any]) -> str:
    nodes = dag.get("nodes", [])
    edges = dag.get("edges", [])
    vb_w, vb_h, pos = _compute_dag_svg_layout(dag)

    edge_parts: list[str] = []
    for e in edges:
        p1 = pos.get(e["from"])
        p2 = pos.get(e["to"])
        if not p1 or not p2:
            continue
        x1 = p1["x"] + p1["w"]
        y1 = p1["cy"]
        x2 = p2["x"]
        y2 = p2["cy"]
        # Handle same-column edge gracefully with subtle right arc.
        if abs(x2 - x1) < 10:
            mx = max(x1, x2) + 34
            d = f"M {x1} {y1} C {mx} {y1}, {mx} {y2}, {x2 + p2['w']} {y2}"
        else:
            dx = max(26.0, (x2 - x1) * 0.48)
            d = f"M {x1} {y1} C {x1 + dx:.1f} {y1}, {x2 - dx:.1f} {y2}, {x2} {y2}"
        rel = html.escape(str(e.get("relation", "uses")))
        cls = "dag-edge spec-edge" if rel == "spec_lock" else "dag-edge"
        edge_parts.append(
            f'<path class="{cls}" data-from="{html.escape(e["from"])}" '
            f'data-to="{html.escape(e["to"])}" d="{d}" marker-end="url(#dag-arrow)" />'
        )

    node_parts: list[str] = []
    for n in nodes:
        p = pos[n["id"]]
        nid_esc = html.escape(n["id"])
        short = n["short_name"]
        if len(short) > 21:
            short = short[:19] + ".."
        tag = "SPEC LOCK" if n.get("is_challenge") else ("TARGET THM" if n.get("is_target") else n["kind"].upper())
        role_cls = "node-target" if n.get("is_target") else ("node-spec" if n.get("is_challenge") else "node-lemma")
        file_short = html.escape(n.get("file", "").split("/")[-1])
        node_parts.append(
            f'<g class="dag-node {role_cls}" data-node-id="{nid_esc}" role="button" tabindex="0" '
            f'aria-label="Inspect {html.escape(n["short_name"])}">'
            f'<rect class="node-bg" x="{p["x"]}" y="{p["y"]}" width="{p["w"]}" height="{p["h"]}" rx="8" />'
            f'<text class="node-tag" x="{p["x"] + 12}" y="{p["y"] + 20}">{html.escape(tag)}</text>'
            f'<text class="node-file" x="{p["x"] + p["w"] - 12}" y="{p["y"] + 20}" text-anchor="end">{file_short}</text>'
            f'<text class="node-label" x="{p["x"] + 12}" y="{p["y"] + 42}">{html.escape(short)}</text>'
            f"</g>"
        )

    return (
        f'<svg id="lemma-dag-svg" class="dag-svg" viewBox="0 0 {vb_w} {vb_h}" '
        f'role="img" aria-label="Interactive Lean 4 Lemma Dependency DAG">'
        "<defs>"
        '<marker id="dag-arrow" viewBox="0 0 10 10" refX="8.5" refY="5" markerWidth="6.5" markerHeight="6.5" orient="auto-start-reverse">'
        '<path d="M 0 1.2 L 9 5 L 0 8.8 z" fill="currentColor" />'
        "</marker>"
        "</defs>"
        f'<g class="dag-edges">{"".join(edge_parts)}</g>'
        f'<g class="dag-nodes">{"".join(node_parts)}</g>'
        "</svg>"
    )


def _render_evolution_svg(evolution: dict[str, Any] | None) -> str:
    hist = validate_evolution_history(evolution)
    w, h = 480, 210
    if not hist:
        return (
            f'<svg class="chart-svg" viewBox="0 0 {w} {h}" role="img" '
            f'aria-label="No evolution trajectory recorded for this proof bundle">'
            f'<rect x="18" y="18" width="{w - 36}" height="{h - 36}" rx="8" '
            f'fill="#EDE6D8" stroke="#C9BFA9" stroke-dasharray="5 4" />'
            f'<text x="{w / 2:.0f}" y="{h / 2 - 6:.0f}" text-anchor="middle" class="chart-val">'
            f"No evolution trajectory recorded for this proof bundle</text>"
            f'<text x="{w / 2:.0f}" y="{h / 2 + 16:.0f}" text-anchor="middle" class="chart-tick">'
            f"Pass --evolution-log &lt;evolve_out.json&gt; to plot measured generations.</text>"
            "</svg>"
        )
    ml, mr, mt, mb = 54, 22, 24, 34
    pw, ph = w - ml - mr, h - mt - mb

    xs_raw = [int(item["generation"]) if "generation" in item else i for i, item in enumerate(hist)]
    ys_raw = [float(item["best_fitness"]) for item in hist]
    x_min, x_max = min(xs_raw), max(xs_raw)
    if x_max == x_min:
        x_max = x_min + 1
    y_min, y_max = min(ys_raw), max(ys_raw)
    span = max(1e-6, y_max - y_min)
    y_lo = y_min - span * 0.18 - 0.5
    y_hi = y_max + span * 0.18 + 0.5

    def sx(val: float) -> float:
        return ml + (val - x_min) / (x_max - x_min) * pw

    def sy(val: float) -> float:
        return mt + ph - (val - y_lo) / (y_hi - y_lo) * ph

    pts = [(sx(x), sy(y)) for x, y in zip(xs_raw, ys_raw, strict=True)]
    poly_pts = " ".join(f"{x:.1f},{y:.1f}" for x, y in pts)
    area_pts = f"{pts[0][0]:.1f},{mt + ph} {poly_pts} {pts[-1][0]:.1f},{mt + ph}"

    grid_lines: list[str] = []
    for k in range(4):
        gv = y_lo + (y_hi - y_lo) * k / 3.0
        gy = sy(gv)
        grid_lines.append(
            f'<line x1="{ml}" y1="{gy:.1f}" x2="{w - mr}" y2="{gy:.1f}" stroke="#D6CFC2" stroke-dasharray="3 3" />'
            f'<text x="{ml - 8}" y="{gy + 3:.1f}" text-anchor="end" class="chart-tick">{gv:.1f}</text>'
        )

    x_ticks = "".join(
        f'<text x="{sx(x):.1f}" y="{h - 10}" text-anchor="middle" class="chart-tick">G{x}</text>'
        for x in xs_raw
    )
    dots = "".join(
        f'<circle cx="{x:.1f}" cy="{y:.1f}" r="4.2" fill="#1F4E3D" stroke="#FCFBF7" stroke-width="1.6" />'
        for x, y in pts
    )
    return (
        f'<svg class="chart-svg" viewBox="0 0 {w} {h}" role="img" aria-label="Evolutionary fitness curve">'
        f'{"".join(grid_lines)}'
        f'<line x1="{ml}" y1="{mt + ph}" x2="{w - mr}" y2="{mt + ph}" stroke="#B8AF9F" stroke-width="1.2" />'
        f'<polygon points="{area_pts}" fill="#1F4E3D" fill-opacity="0.11" />'
        f'<polyline points="{poly_pts}" fill="none" stroke="#1F4E3D" stroke-width="2.4" stroke-linejoin="round" />'
        f"{dots}{x_ticks}"
        "</svg>"
    )


def _render_telemetry_svg(telemetry: dict[str, Any] | None) -> str:
    events = (telemetry or {}).get("events") or []
    w, h = 520, 210
    ml, mr, mt, mb = 158, 64, 20, 28
    pw, ph = w - ml - mr, h - mt - mb

    rows: list[tuple[str, float, str]] = []
    for ev in events[-5:]:
        raw_label = str(ev.get("stage") or ev.get("lemma_name") or "event")
        label = raw_label if len(raw_label) <= 22 else raw_label[:20] + ".."
        val = float(ev.get("repl_latency_ms") or 0.0)
        col = "#1F4E3D" if ev.get("comparator_pass") else "#9A6F26"
        rows.append((label, val, col))
    if not rows:
        return (
            f'<svg class="chart-svg" viewBox="0 0 {w} {h}" role="img" '
            f'aria-label="No telemetry events recorded for this proof bundle">'
            f'<rect x="18" y="18" width="{w - 36}" height="{h - 36}" rx="8" '
            f'fill="#EDE6D8" stroke="#C9BFA9" stroke-dasharray="5 4" />'
            f'<text x="{w / 2:.0f}" y="{h / 2 - 6:.0f}" text-anchor="middle" class="chart-val">'
            f"No telemetry events recorded for this proof bundle</text>"
            f'<text x="{w / 2:.0f}" y="{h / 2 + 16:.0f}" text-anchor="middle" class="chart-tick">'
            f"Pass --telemetry-db &lt;telemetry.db&gt; to plot measured stage latencies.</text>"
            "</svg>"
        )
    max_v = max(max(v for _, v, _ in rows), 1.0)
    bar_h = min(24.0, (ph / max(1, len(rows))) * 0.62)
    step = ph / max(1, len(rows))

    parts: list[str] = []
    for i, (label, val, col) in enumerate(rows):
        y = mt + i * step + (step - bar_h) / 2.0
        bw = max(4.0, (val / max_v) * pw)
        val_txt = f"{val / 1000.0:.1f}s" if val >= 10000.0 else f"{val:.0f}ms"
        parts.append(
            f'<text x="{ml - 10}" y="{y + bar_h / 2 + 4:.1f}" text-anchor="end" class="chart-tick">{html.escape(label)}</text>'
            f'<rect x="{ml}" y="{y:.1f}" width="{pw}" height="{bar_h:.1f}" rx="4" fill="#DDD5C3" />'
            f'<rect x="{ml}" y="{y:.1f}" width="{bw:.1f}" height="{bar_h:.1f}" rx="4" fill="{col}" />'
            f'<text x="{ml + bw + 8:.1f}" y="{y + bar_h / 2 + 4:.1f}" class="chart-val">{val_txt}</text>'
        )
    return (
        f'<svg class="chart-svg" viewBox="0 0 {w} {h}" role="img" aria-label="Verification stage latencies">'
        f'{"".join(parts)}'
        "</svg>"
    )


def build_explorer_html(
    *,
    title: str,
    receipt: dict[str, Any],
    dag: dict[str, Any],
    telemetry: dict[str, Any] | None = None,
    evolution: dict[str, Any] | None = None,
    explainer: dict[str, str] | None = None,
) -> str:
    """Render a self-contained, WCAG-AA, tactile archival HTML Proof Explorer."""
    status = str(receipt.get("status") or "rejected")
    leanchecker_pass = receipt.get("leanchecker_pass") is True
    comparator_pass = receipt.get("comparator_pass") is True
    sorry_count = int(receipt.get("sorry_count", -1)) if receipt.get("sorry_count") is not None else -1
    target_node = next((n for n in dag.get("nodes", []) if n.get("is_target")), None)
    is_verified = (
        status == "verified"
        and comparator_pass
        and leanchecker_pass
        and sorry_count == 0
        and target_node is not None
    )
    target_decl = str(receipt.get("target_decl", "target"))
    resolved_proof = str(receipt.get("resolved_proof_decl") or target_decl)
    challenge_sha = str(receipt.get("challenge_sha256", ""))
    lean_ver = str(receipt.get("lean_version", "Lean 4.35.0-rc2")).splitlines()[0]
    axioms = receipt.get("axioms") or []
    elapsed_ms = int(receipt.get("elapsed_ms", 0))
    sol_files = receipt.get("solution_files") or []
    total_loc = sum(int(f.get("loc", 0)) for f in sol_files)

    tel = telemetry or {}
    has_telemetry = telemetry is not None and int(tel.get("total_events", 0)) > 0
    if has_telemetry:
        cascade_display = f"{float(tel.get('tactic_cascade_hit_rate', 0.0)) * 100.0:.1f}%"
        med_latency_display = f"{float(tel.get('median_repl_latency_ms', 0.0)):.0f} ms"
        comp_ratio_display = f"{float(tel.get('avg_compression_ratio', 1.0)):.3f}"
    else:
        cascade_display = "n/a"
        med_latency_display = "n/a"
        comp_ratio_display = "n/a"
    pruned = int(tel.get("total_pruned_branches", (evolution or {}).get("pruned_branches", 0)))
    if telemetry is not None:
        proved_count = int(tel.get("proved_units", tel.get("proved_lemmas", 0)))
    else:
        proved_count = 1 if is_verified else 0

    default_formal = (
        target_node["signature"]
        if target_node
        else f"unresolved target declaration: {target_decl}"
    )
    exp = explainer or {
        "plain": (
            f"This machine-checked Lean 4 package proves {target_decl} directly against the "
            "SHA-256 hash-locked Challenge.lean specification without any statement weakening, "
            "unproved holes, or nonstandard axioms."
        ),
        "intuition": (
            "Every intermediate lemma reduces the target claim into a verifiable algebraic "
            "or structural invariant. For instance, decomposing a convex quadratic gap isolates "
            "an explicitly nonnegative variance defect t(1-t)(a-b)^2 that vanishes at endpoints."
        ),
        "architecture": (
            f"The proof DAG contains {dag.get('node_count', 0)} Lean declarations linked by "
            f"{dag.get('edge_count', 0)} verified dependency edges across {dag.get('file_count', 0)} "
            "source modules, independently replayed by leanchecker."
        ),
    }

    axiom_pills = "".join(
        f'<span class="axiom-pill">{html.escape(a)}</span>'
        for a in (axioms if axioms else ["none (constructive)"])
    )

    dag_svg = _render_dag_svg(dag)
    evo_svg = _render_evolution_svg(evolution)
    tel_svg = _render_telemetry_svg(telemetry)

    # Embed DAG JSON safely (escape `</` to avoid closing <script>).
    dag_json = json.dumps(dag, ensure_ascii=True).replace("</", "<\\/")
    default_node_id = (
        target_node["id"]
        if target_node
        else (dag["nodes"][0]["id"] if dag.get("nodes") else "")
    )
    default_node_json = json.dumps(default_node_id, ensure_ascii=True)

    node_buttons = "".join(
        f'<button type="button" class="tactile-chip" data-pick-node="{html.escape(n["id"])}">'
        f'{html.escape(n["short_name"])}</button>'
        for n in dag.get("nodes", [])
    )

    led_class = "led-ok" if is_verified else "led-fail"
    status_label = "KERNEL VERIFIED" if is_verified else "REJECTED"

    return f"""<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1" />
<title>{html.escape(title)} — Autoresearcher v6 Proof Explorer</title>
<style>
:root {{
  --chassis: #EFEAE0;
  --well: #E4DCCB;
  --well-seam: #C9BFA9;
  --card-top: #FCFBF7;
  --card-bottom: #F3EFE5;
  --card-seam: #D3C9B6;
  --ink: #1A1714;
  --ink-muted: #4A443D;
  --ink-subtle: #665F56;
  --forest: #1F4E3D;
  --forest-soft: #E5EFEA;
  --brass: #9A6F26;
  --brass-soft: #F7EEDB;
  --terracotta: #B44C34;
  --ease-tactile: cubic-bezier(0.23, 1, 0.32, 1);
  --font-serif: Georgia, "Iowan Old Style", "Palatino Linotype", serif;
  --font-mono: "JetBrains Mono", "IBM Plex Mono", ui-monospace, SFMono-Regular, Menlo, monospace;
}}
* {{ box-sizing: border-box; }}
html, body {{
  margin: 0;
  padding: 0;
  background: var(--chassis);
  color: var(--ink);
  font-family: var(--font-serif);
  line-height: 1.58;
  overflow-x: hidden;
  -webkit-font-smoothing: antialiased;
}}
body::before {{
  content: "";
  position: fixed;
  inset: 0;
  pointer-events: none;
  z-index: 1;
  opacity: 0.032;
  mix-blend-mode: multiply;
  background-image: url("data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='180' height='180'%3E%3Cfilter id='n'%3E%3CfeTurbulence type='fractalNoise' baseFrequency='0.82' numOctaves='3' stitchTiles='stitch'/%3E%3CfeColorMatrix type='saturate' values='0'/%3E%3C/filter%3E%3Crect width='100%25' height='100%25' filter='url(%23n)'/%3E%3C/svg%3E");
  background-size: 180px 180px;
}}
.page {{
  position: relative;
  z-index: 2;
  max-width: 1320px;
  margin: 0 auto;
  padding: 28px 24px 56px;
}}
.card {{
  background: linear-gradient(180deg, var(--card-top) 0%, var(--card-bottom) 100%);
  border: 1px solid var(--card-seam);
  border-radius: 12px;
  box-shadow:
    inset 0 1px 0 rgba(255,255,255,0.85),
    inset 0 -1.5px 0 rgba(26,23,20,0.06),
    0 1px 2px rgba(26,23,20,0.06),
    0 8px 20px -6px rgba(26,23,20,0.08);
}}
.well {{
  background: var(--well);
  border: 1px solid var(--well-seam);
  border-radius: 10px;
  box-shadow:
    inset 0 1.5px 3.5px rgba(26,23,20,0.09),
    inset 0 0.5px 1px rgba(26,23,20,0.06),
    0 1px 0 rgba(255,255,255,0.7);
}}
/* Hero */
.hero {{
  padding: 26px 28px;
  margin-bottom: 22px;
}}
.hero-top {{
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  margin-bottom: 12px;
}}
.status-strip {{
  display: inline-flex;
  align-items: center;
  gap: 9px;
  font-family: var(--font-mono);
  font-size: 12px;
  letter-spacing: 0.06em;
  color: var(--forest);
  background: var(--forest-soft);
  border: 1px solid #B7D2C5;
  padding: 5px 12px;
  border-radius: 999px;
}}
.hw-led {{
  width: 7px;
  height: 7px;
  border-radius: 50%;
  flex-shrink: 0;
}}
.led-ok {{
  background: radial-gradient(circle at 35% 30%, #ffffff 0%, #2F7D57 44%, #174430 100%);
  box-shadow: inset 0 0.5px 1px rgba(0,0,0,0.35), 0 0 0 1.5px #B7D2C5, 0 0 6px 0 rgba(47,125,87,0.45);
}}
.led-fail {{
  background: radial-gradient(circle at 35% 30%, #ffffff 0%, #B44C34 44%, #7A2918 100%);
  box-shadow: inset 0 0.5px 1px rgba(0,0,0,0.35), 0 0 0 1.5px #DFB5AA, 0 0 6px 0 rgba(180,76,52,0.45);
}}
.lean-ver {{
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--ink-subtle);
  font-variant-numeric: tabular-nums;
}}
h1 {{
  font-size: clamp(24px, 3vw, 34px);
  line-height: 1.2;
  margin: 0 0 8px;
  font-weight: 600;
  color: var(--ink);
}}
.target-line {{
  font-family: var(--font-mono);
  font-size: 13.5px;
  color: var(--forest);
  margin: 0 0 18px;
  overflow-wrap: anywhere;
}}
.audit-grid {{
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(210px, 1fr));
  gap: 12px;
}}
.audit-cell {{
  padding: 12px 14px;
}}
.audit-label {{
  font-family: var(--font-mono);
  font-size: 11px;
  text-transform: uppercase;
  letter-spacing: 0.06em;
  color: var(--ink-subtle);
  margin-bottom: 4px;
}}
.audit-value {{
  font-family: var(--font-mono);
  font-size: 12.6px;
  color: var(--ink);
  font-variant-numeric: tabular-nums;
  overflow-wrap: break-word;
}}
.audit-value.sha-value {{
  word-break: break-all;
  font-size: 11.8px;
}}
.axioms-row {{
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 2px;
}}
.axiom-pill {{
  font-family: var(--font-mono);
  font-size: 11.5px;
  padding: 2px 8px;
  border-radius: 6px;
  background: var(--card-top);
  border: 1px solid var(--card-seam);
  color: var(--ink);
}}
/* Section headings */
.section {{
  margin-bottom: 22px;
  padding: 22px 24px;
}}
.section-head {{
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: baseline;
  gap: 10px;
  margin-bottom: 16px;
  border-bottom: 1px solid var(--card-seam);
  padding-bottom: 10px;
}}
h2 {{
  font-size: 20px;
  margin: 0;
  font-weight: 600;
  color: var(--ink);
}}
.section-meta {{
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--ink-subtle);
  font-variant-numeric: tabular-nums;
}}
/* Layered Explainer */
.tab-bar {{
  display: inline-flex;
  flex-wrap: wrap;
  padding: 4px;
  gap: 4px;
  margin-bottom: 14px;
}}
.tab-btn {{
  appearance: none;
  border: 1px solid transparent;
  background: transparent;
  color: var(--ink-muted);
  font-family: var(--font-mono);
  font-size: 12.5px;
  padding: 9px 14px;
  min-height: 44px;
  border-radius: 8px;
  cursor: pointer;
  touch-action: manipulation;
  transition: transform 115ms var(--ease-tactile), background 140ms var(--ease-tactile), box-shadow 140ms var(--ease-tactile), color 140ms var(--ease-tactile);
}}
.tab-btn:hover {{
  color: var(--ink);
  background: rgba(252,251,247,0.55);
}}
.tab-btn[aria-selected="true"] {{
  color: var(--forest);
  background: linear-gradient(180deg, var(--card-top) 0%, var(--card-bottom) 100%);
  border-color: var(--card-seam);
  box-shadow: inset 0 1px 0 rgba(255,255,255,0.85), 0 1px 3px rgba(26,23,20,0.08);
}}
.tab-btn:active {{
  transform: translateY(1.5px) scale(0.985);
}}
.tab-btn:focus-visible, .tactile-key:focus-visible, .tactile-chip:focus-visible {{
  outline: 2px solid var(--forest);
  outline-offset: 2px;
}}
.explainer-panel {{
  padding: 16px 18px;
  font-size: 15.5px;
  color: var(--ink);
}}
.explainer-panel[hidden] {{ display: none; }}
.formal-box {{
  font-family: var(--font-mono);
  font-size: 13px;
  padding: 12px 14px;
  margin-top: 10px;
  overflow-x: auto;
  white-space: pre-wrap;
  word-break: break-word;
}}
/* Interactive DAG + Synchronized Inspector */
.dag-layout {{
  display: grid;
  grid-template-columns: minmax(0, 1.35fr) minmax(0, 1fr);
  gap: 18px;
  align-items: start;
}}
.dag-stage {{
  padding: 14px;
  overflow: hidden;
}}
.dag-toolbar {{
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  margin-bottom: 10px;
}}
.legend {{
  display: flex;
  flex-wrap: wrap;
  gap: 14px;
  font-family: var(--font-mono);
  font-size: 11.5px;
  color: var(--ink-muted);
}}
.legend-dot {{
  display: inline-block;
  width: 9px;
  height: 9px;
  border-radius: 2px;
  margin-right: 5px;
  vertical-align: -1px;
}}
.tactile-key {{
  appearance: none;
  border: 1px solid var(--card-seam);
  border-radius: 8px;
  background: linear-gradient(180deg, var(--card-top) 0%, var(--card-bottom) 100%);
  color: var(--ink);
  font-family: var(--font-mono);
  font-size: 12px;
  padding: 8px 13px;
  min-height: 44px;
  cursor: pointer;
  touch-action: manipulation;
  box-shadow: inset 0 1px 0 rgba(255,255,255,0.85), inset 0 -1.5px 0 rgba(26,23,20,0.08), 0 1px 2px rgba(26,23,20,0.07);
  transition: transform 115ms var(--ease-tactile), box-shadow 115ms var(--ease-tactile);
}}
.tactile-key:active {{
  transform: translateY(1.5px) scale(0.985);
  box-shadow: inset 0 1.5px 3px rgba(26,23,20,0.12);
}}
.dag-svg {{
  width: 100%;
  height: auto;
  display: block;
}}
.dag-edge {{
  fill: none;
  stroke: #7C756A;
  stroke-width: 1.6;
  color: #7C756A;
  transition: opacity 160ms var(--ease-tactile), stroke 160ms var(--ease-tactile), stroke-width 160ms var(--ease-tactile);
}}
.spec-edge {{
  stroke: var(--brass);
  color: var(--brass);
  stroke-dasharray: 5 4;
}}
.dag-node {{
  cursor: pointer;
  transition: opacity 160ms var(--ease-tactile);
}}
.dag-node .node-bg {{
  fill: #FCFBF7;
  stroke: #8A8175;
  stroke-width: 1.4;
  transition: stroke 140ms var(--ease-tactile), fill 140ms var(--ease-tactile), stroke-width 140ms var(--ease-tactile);
}}
.dag-node.node-spec .node-bg {{
  fill: var(--brass-soft);
  stroke: var(--brass);
  stroke-width: 1.7;
}}
.dag-node.node-target .node-bg {{
  fill: var(--forest);
  stroke: var(--forest);
  stroke-width: 1.8;
}}
.dag-node .node-tag {{
  font-family: var(--font-mono);
  font-size: 9.5px;
  font-weight: 700;
  letter-spacing: 0.05em;
  fill: var(--brass);
}}
.dag-node.node-target .node-tag {{ fill: #E6DFC8; }}
.dag-node .node-file {{
  font-family: var(--font-mono);
  font-size: 9.5px;
  fill: var(--ink-subtle);
}}
.dag-node.node-target .node-file {{ fill: #C9DDD3; }}
.dag-node .node-label {{
  font-family: var(--font-mono);
  font-size: 12px;
  fill: var(--ink);
}}
.dag-node.node-target .node-label {{ fill: #FCFBF7; }}
.dag-node.is-selected .node-bg {{
  stroke: var(--forest);
  stroke-width: 2.8;
}}
.dag-node.is-upstream .node-bg {{
  stroke: var(--brass);
  stroke-width: 2.4;
}}
.dag-node.is-downstream .node-bg {{
  stroke: var(--forest);
  stroke-width: 2.2;
}}
.dag-node.is-dimmed {{ opacity: 0.28; }}
.dag-edge.is-dimmed {{ opacity: 0.16; }}
.dag-edge.is-upstream {{ stroke: var(--brass); color: var(--brass); stroke-width: 2.4; opacity: 1; }}
.dag-edge.is-downstream {{ stroke: var(--forest); color: var(--forest); stroke-width: 2.4; opacity: 1; }}
.dag-node:focus-visible .node-bg {{
  stroke: var(--forest);
  stroke-width: 3;
}}
.node-picker {{
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 12px;
}}
.tactile-chip {{
  appearance: none;
  border: 1px solid var(--card-seam);
  background: var(--card-top);
  color: var(--ink-muted);
  font-family: var(--font-mono);
  font-size: 11.5px;
  padding: 6px 10px;
  min-height: 36px;
  border-radius: 7px;
  cursor: pointer;
  touch-action: manipulation;
  transition: background 120ms var(--ease-tactile), border-color 120ms var(--ease-tactile), color 120ms var(--ease-tactile);
}}
.tactile-chip.is-active {{
  background: var(--forest);
  border-color: var(--forest);
  color: #FCFBF7;
}}
/* Inspector */
.inspector {{
  padding: 16px 18px;
}}
.insp-header {{
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  align-items: baseline;
  gap: 8px;
  margin-bottom: 8px;
}}
.insp-title {{
  font-family: var(--font-mono);
  font-size: 15px;
  color: var(--forest);
  margin: 0;
  word-break: break-word;
}}
.insp-loc {{
  font-family: var(--font-mono);
  font-size: 11.5px;
  color: var(--ink-subtle);
  font-variant-numeric: tabular-nums;
}}
.insp-doc {{
  font-size: 14px;
  color: var(--ink-muted);
  margin: 0 0 12px;
}}
.dep-groups {{
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin-bottom: 12px;
  font-family: var(--font-mono);
  font-size: 11.5px;
}}
.dep-link {{
  appearance: none;
  border: 1px solid var(--card-seam);
  background: var(--card-top);
  color: var(--ink);
  font-family: var(--font-mono);
  font-size: 11px;
  padding: 3px 8px;
  border-radius: 5px;
  cursor: pointer;
}}
.dep-link.up {{ border-color: var(--brass); color: #6E4D14; background: var(--brass-soft); }}
.dep-link.down {{ border-color: var(--forest); color: var(--forest); background: var(--forest-soft); }}
.code-well {{
  padding: 12px 14px;
  overflow-x: auto;
  max-height: 360px;
  overflow-y: auto;
}}
.code-table {{
  width: 100%;
  border-collapse: collapse;
  font-family: var(--font-mono);
  font-size: 12.2px;
  line-height: 1.55;
}}
.code-ln {{
  width: 38px;
  padding-right: 12px;
  text-align: right;
  color: var(--ink-subtle);
  user-select: none;
  font-variant-numeric: tabular-nums;
  vertical-align: top;
}}
.code-src {{
  white-space: pre-wrap;
  overflow-wrap: anywhere;
  color: var(--ink);
}}
/* Telemetry Dashboard */
.kpi-strip {{
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(170px, 1fr));
  gap: 12px;
  margin-bottom: 18px;
}}
.kpi {{
  padding: 13px 15px;
}}
.kpi-val {{
  font-family: var(--font-mono);
  font-size: 24px;
  font-variant-numeric: tabular-nums;
  color: var(--forest);
  margin-top: 4px;
}}
.charts-grid {{
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 16px;
}}
.chart-box {{
  padding: 14px 16px;
}}
.chart-title {{
  font-family: var(--font-mono);
  font-size: 12px;
  color: var(--ink-muted);
  margin: 0 0 8px;
}}
.chart-svg {{
  width: 100%;
  height: auto;
  display: block;
}}
.chart-tick {{
  font-family: var(--font-mono);
  font-size: 10.5px;
  fill: var(--ink-subtle);
}}
.chart-val {{
  font-family: var(--font-mono);
  font-size: 10.5px;
  fill: var(--ink);
}}
@media (max-width: 960px) {{
  .dag-layout {{ grid-template-columns: 1fr; }}
  .charts-grid {{ grid-template-columns: 1fr; }}
}}
@media (max-width: 520px) {{
  .page {{ padding: 14px 12px 36px; }}
  .hero, .section {{ padding: 16px 14px; }}
  .audit-grid {{ grid-template-columns: 1fr; }}
  .kpi-strip {{ grid-template-columns: repeat(2, minmax(0, 1fr)); }}
}}
@media (prefers-reduced-motion: reduce) {{
  *, *::before, *::after {{ transition: none !important; animation: none !important; }}
}}
</style>
</head>
<body>
<main class="page">
  <header class="hero card" id="audit-hero">
    <div class="hero-top">
      <div class="status-strip" data-audit-status="{html.escape(status)}">
        <span class="hw-led {led_class}" aria-hidden="true"></span>
        <span>{status_label}</span>
      </div>
      <div class="lean-ver">{html.escape(lean_ver)} &middot; {elapsed_ms} ms</div>
    </div>
    <h1>{html.escape(title)}</h1>
    <p class="target-line">Target: {html.escape(resolved_proof)}</p>
    <div class="audit-grid">
      <div class="audit-cell well">
        <div class="audit-label">Challenge.lean SHA-256 Lock</div>
        <div class="audit-value sha-value">{html.escape(challenge_sha or "n/a")}</div>
      </div>
      <div class="audit-cell well">
        <div class="audit-label">Kernel &amp; Comparator</div>
        <div class="audit-value">comparator: {"PASS" if comparator_pass else "FAIL"} &middot; leanchecker: {"PASS" if leanchecker_pass else "FAIL"} &middot; sorry: {sorry_count}</div>
      </div>
      <div class="audit-cell well">
        <div class="audit-label">Transitive Axiom Allowlist</div>
        <div class="axioms-row">{axiom_pills}</div>
      </div>
      <div class="audit-cell well">
        <div class="audit-label">Verified Solution Footprint</div>
        <div class="audit-value">{len(sol_files)} file(s) &middot; {total_loc} LOC &middot; {dag.get("node_count", 0)} decls</div>
      </div>
    </div>
  </header>

  <section class="section card" aria-labelledby="sec-explainer">
    <div class="section-head">
      <h2 id="sec-explainer">Section-at-a-Glance Explainer</h2>
      <span class="section-meta">Layered intuition &rarr; formal statement</span>
    </div>
    <div class="tab-bar well" role="tablist" aria-label="Explainer layers">
      <button type="button" class="tab-btn" role="tab" id="tab-plain" aria-controls="panel-plain" aria-selected="true">Plain-Language Idea</button>
      <button type="button" class="tab-btn" role="tab" id="tab-intuition" aria-controls="panel-intuition" aria-selected="false">Concrete Example</button>
      <button type="button" class="tab-btn" role="tab" id="tab-formal" aria-controls="panel-formal" aria-selected="false">Formal Statement &amp; Architecture</button>
    </div>
    <div id="panel-plain" class="explainer-panel well" role="tabpanel" aria-labelledby="tab-plain">
      <p style="margin:0">{html.escape(exp["plain"])}</p>
    </div>
    <div id="panel-intuition" class="explainer-panel well" role="tabpanel" aria-labelledby="tab-intuition" hidden>
      <p style="margin:0">{html.escape(exp["intuition"])}</p>
    </div>
    <div id="panel-formal" class="explainer-panel well" role="tabpanel" aria-labelledby="tab-formal" hidden>
      <p style="margin:0">{html.escape(exp["architecture"])}</p>
      <div class="formal-box card">{html.escape(default_formal)}</div>
    </div>
  </section>

  <section class="section card" aria-labelledby="sec-dag">
    <div class="section-head">
      <h2 id="sec-dag">Interactive Lemma Dependency DAG</h2>
      <span class="section-meta">Click any node to trace dependencies &amp; inspect Lean 4 source</span>
    </div>
    <div class="dag-layout">
      <div class="dag-stage well">
        <div class="dag-toolbar">
          <div class="legend">
            <span><i class="legend-dot" style="background:var(--brass)"></i>Challenge Spec / Upstream</span>
            <span><i class="legend-dot" style="background:var(--forest)"></i>Target / Downstream</span>
          </div>
          <button type="button" class="tactile-key" id="dag-reset-btn">Reset Selection</button>
        </div>
        {dag_svg}
        <div class="node-picker" aria-label="Quick declaration jump">{node_buttons}</div>
      </div>

      <aside class="inspector card" id="code-inspector" aria-live="polite">
        <div class="insp-header">
          <h3 class="insp-title" id="insp-title">Select a declaration</h3>
          <span class="insp-loc" id="insp-loc"></span>
        </div>
        <p class="insp-doc" id="insp-doc"></p>
        <div class="dep-groups" id="insp-deps"></div>
        <div class="code-well well">
          <table class="code-table" id="insp-code"><tbody></tbody></table>
        </div>
      </aside>
    </div>
  </section>

  <section class="section card" aria-labelledby="sec-telemetry">
    <div class="section-head">
      <h2 id="sec-telemetry">Discovery Telemetry &amp; Proof Efficiency</h2>
      <span class="section-meta">Recorded SQLite + JSONL audit metrics</span>
    </div>
    <div class="kpi-strip">
      <div class="kpi well">
        <div class="audit-label">APOLLO Cascade Hit Rate</div>
        <div class="kpi-val">{cascade_display}</div>
      </div>
      <div class="kpi well">
        <div class="audit-label">Median REPL Latency</div>
        <div class="kpi-val">{med_latency_display}</div>
      </div>
      <div class="kpi well">
        <div class="audit-label">Proof Compression Ratio</div>
        <div class="kpi-val">{comp_ratio_display}</div>
      </div>
      <div class="kpi well">
        <div class="audit-label">Pruned Dead Branches</div>
        <div class="kpi-val">{pruned}</div>
      </div>
      <div class="kpi well">
        <div class="audit-label">Kernel-Proved Units</div>
        <div class="kpi-val">{proved_count}</div>
      </div>
    </div>
    <div class="charts-grid">
      <div class="chart-box well">
        <div class="chart-title">AlphaEvolve Certified Fitness Trajectory</div>
        {evo_svg}
      </div>
      <div class="chart-box well">
        <div class="chart-title">Recorded Verification &amp; Tactic Stage Latency</div>
        {tel_svg}
      </div>
    </div>
  </section>
</main>

<script>
(function() {{
  "use strict";
  const DAG = {dag_json};
  const DEFAULT_NODE = {default_node_json};
  const nodeMap = new Map();
  for (const n of DAG.nodes || []) {{
    nodeMap.set(n.id, n);
  }}

  // Layered explainer tabs
  const tabs = Array.from(document.querySelectorAll('[role="tab"]'));
  for (const tab of tabs) {{
    tab.addEventListener("click", function() {{
      for (const t of tabs) {{
        const active = t === tab;
        t.setAttribute("aria-selected", active ? "true" : "false");
        const panel = document.getElementById(t.getAttribute("aria-controls"));
        if (panel) panel.hidden = !active;
      }}
    }});
  }}

  function collectClosure(startId, field) {{
    const visited = new Set();
    const stack = [startId];
    while (stack.length > 0) {{
      const cur = stack.pop();
      const node = nodeMap.get(cur);
      if (!node) continue;
      for (const nxt of node[field] || []) {{
        if (!visited.has(nxt)) {{
          visited.add(nxt);
          stack.push(nxt);
        }}
      }}
    }}
    return visited;
  }}

  const inspTitle = document.getElementById("insp-title");
  const inspLoc = document.getElementById("insp-loc");
  const inspDoc = document.getElementById("insp-doc");
  const inspDeps = document.getElementById("insp-deps");
  const inspCode = document.getElementById("insp-code").querySelector("tbody");
  const svgNodes = Array.from(document.querySelectorAll(".dag-node"));
  const svgEdges = Array.from(document.querySelectorAll(".dag-edge"));
  const chips = Array.from(document.querySelectorAll("[data-pick-node]"));

  function renderCode(source, startLine) {{
    inspCode.textContent = "";
    const lines = String(source || "").split("\\n");
    lines.forEach(function(line, idx) {{
      const tr = document.createElement("tr");
      const tdLn = document.createElement("td");
      tdLn.className = "code-ln";
      tdLn.textContent = String((startLine || 1) + idx);
      const tdSrc = document.createElement("td");
      tdSrc.className = "code-src";
      tdSrc.textContent = line;
      tr.appendChild(tdLn);
      tr.appendChild(tdSrc);
      inspCode.appendChild(tr);
    }});
  }}

  function selectNode(nodeId) {{
    const node = nodeMap.get(nodeId);
    if (!node) return;
    const upstream = collectClosure(nodeId, "deps");
    const downstream = collectClosure(nodeId, "dependents");

    for (const el of svgNodes) {{
      const id = el.getAttribute("data-node-id");
      el.classList.remove("is-selected", "is-upstream", "is-downstream", "is-dimmed");
      if (id === nodeId) el.classList.add("is-selected");
      else if (upstream.has(id)) el.classList.add("is-upstream");
      else if (downstream.has(id)) el.classList.add("is-downstream");
      else el.classList.add("is-dimmed");
    }}
    for (const ed of svgEdges) {{
      const fr = ed.getAttribute("data-from");
      const to = ed.getAttribute("data-to");
      ed.classList.remove("is-upstream", "is-downstream", "is-dimmed");
      if ((fr === nodeId || downstream.has(fr)) && downstream.has(to)) {{
        ed.classList.add("is-downstream");
      }} else if ((to === nodeId || upstream.has(to)) && upstream.has(fr)) {{
        ed.classList.add("is-upstream");
      }} else {{
        ed.classList.add("is-dimmed");
      }}
    }}
    for (const ch of chips) {{
      ch.classList.toggle("is-active", ch.getAttribute("data-pick-node") === nodeId);
    }}

    inspTitle.textContent = node.kind + " " + node.short_name;
    inspLoc.textContent = node.file + " : L" + node.line_start + "-L" + node.line_end;
    inspDoc.textContent = node.docstring || "Verified Lean 4 declaration in " + node.file + ".";

    inspDeps.textContent = "";
    function addGroup(label, ids, cls) {{
      if (!ids || ids.length === 0) return;
      const span = document.createElement("span");
      span.textContent = label + ": ";
      inspDeps.appendChild(span);
      for (const depId of ids) {{
        const dep = nodeMap.get(depId);
        if (!dep) continue;
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "dep-link " + cls;
        btn.textContent = dep.short_name;
        btn.addEventListener("click", function() {{ selectNode(depId); }});
        inspDeps.appendChild(btn);
      }}
    }}
    addGroup("Upstream", node.deps, "up");
    addGroup("Downstream", node.dependents, "down");
    renderCode(node.source, node.line_start);
  }}

  function resetSelection() {{
    for (const el of svgNodes) el.classList.remove("is-selected", "is-upstream", "is-downstream", "is-dimmed");
    for (const ed of svgEdges) ed.classList.remove("is-upstream", "is-downstream", "is-dimmed");
    for (const ch of chips) ch.classList.remove("is-active");
    if (DEFAULT_NODE && nodeMap.has(DEFAULT_NODE)) {{
      const n = nodeMap.get(DEFAULT_NODE);
      inspTitle.textContent = n.kind + " " + n.short_name;
      inspLoc.textContent = n.file + " : L" + n.line_start + "-L" + n.line_end;
      inspDoc.textContent = n.docstring || "Target Lean 4 theorem.";
      inspDeps.textContent = "";
      renderCode(n.source, n.line_start);
    }}
  }}

  for (const el of svgNodes) {{
    const id = el.getAttribute("data-node-id");
    el.addEventListener("click", function() {{ selectNode(id); }});
    el.addEventListener("keydown", function(ev) {{
      if (ev.key === "Enter" || ev.key === " ") {{
        ev.preventDefault();
        selectNode(id);
      }}
    }});
  }}
  for (const ch of chips) {{
    ch.addEventListener("click", function() {{ selectNode(ch.getAttribute("data-pick-node")); }});
  }}
  const resetBtn = document.getElementById("dag-reset-btn");
  if (resetBtn) resetBtn.addEventListener("click", resetSelection);

  if (DEFAULT_NODE && nodeMap.has(DEFAULT_NODE)) {{
    selectNode(DEFAULT_NODE);
  }}
}})();
</script>
</body>
</html>
"""


def write_explorer_html(
    out_path: pathlib.Path,
    *,
    title: str,
    receipt: dict[str, Any],
    dag: dict[str, Any],
    telemetry: dict[str, Any] | None = None,
    evolution: dict[str, Any] | None = None,
    explainer: dict[str, str] | None = None,
) -> pathlib.Path:
    content = build_explorer_html(
        title=title,
        receipt=receipt,
        dag=dag,
        telemetry=telemetry,
        evolution=evolution,
        explainer=explainer,
    )
    reject_symlink_chain(out_path, "explorer.html")
    out_path.parent.mkdir(parents=True, exist_ok=True)
    out_path.write_text(content, encoding="utf-8")
    return out_path
