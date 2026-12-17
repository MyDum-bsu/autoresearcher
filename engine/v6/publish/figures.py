"""Publication-grade vector PDF figure generator for Autoresearcher manuscripts.

Generates:
  - fig_dag.pdf:       Clean layered Lemma Dependency DAG parsed from Lean 4 sources
  - fig_evolution.pdf: Evolutionary fitness / bound convergence & dead-branch pruning curve
  - fig_geometry.pdf:  Recorded telemetry stage counts & measured Lean/search stage latencies
                       (renders honest empty-state panels when telemetry is absent; zero synthetic data)
"""

from __future__ import annotations

import pathlib
from typing import Any

from engine.v6.path_guard import reject_symlink_chain
from engine.v6.publish.validation import validate_evolution_history

import matplotlib

matplotlib.use("Agg")
import matplotlib.patches as mpatches
import matplotlib.pyplot as plt
import numpy as np

# Archival academic ink palette (matching Explorer t2-desk theme).
INK = "#1C1917"
MUTED = "#57534E"
FOREST = "#1F4E3D"
BRASS = "#9A6F26"
TERRACOTTA = "#B44C34"
PAPER = "#FCFBF7"
WELL = "#EFEAE0"
RULE = "#D6CFC2"

plt.rcParams.update(
    {
        "font.family": "serif",
        "font.serif": ["DejaVu Serif", "Times New Roman", "Georgia"],
        "axes.edgecolor": RULE,
        "axes.linewidth": 0.9,
        "axes.labelcolor": INK,
        "xtick.color": MUTED,
        "ytick.color": MUTED,
        "text.color": INK,
        "pdf.fonttype": 42,
    }
)


def render_fig_dag(dag: dict[str, Any], out_pdf: pathlib.Path) -> None:
    nodes = dag.get("nodes", [])
    edges = dag.get("edges", [])
    fig, ax = plt.subplots(figsize=(8.6, 4.2), facecolor="white")
    ax.set_facecolor("white")

    by_layer: dict[int, list[dict[str, Any]]] = {}
    for n in nodes:
        by_layer.setdefault(int(n.get("layer", 0)), []).append(n)
    layers = sorted(by_layer.keys())
    n_layers = max(1, len(layers))

    coords: dict[str, tuple[float, float]] = {}
    for lx_idx, layer in enumerate(layers):
        group = by_layer[layer]
        x = (lx_idx + 0.5) / n_layers
        m = len(group)
        for j, n in enumerate(group):
            y = 1.0 - (j + 0.5) / max(1, m)
            coords[n["id"]] = (x, y)

    # Draw smooth curved arrows first.
    for e in edges:
        src = coords.get(e["from"])
        dst = coords.get(e["to"])
        if not src or not dst:
            continue
        col = BRASS if e.get("relation") == "spec_lock" else "#6E7F77"
        ls = "--" if e.get("relation") == "spec_lock" else "-"
        arrow = mpatches.FancyArrowPatch(
            src,
            dst,
            connectionstyle="arc3,rad=0.08",
            arrowstyle="-|>,head_length=6,head_width=3.5",
            linewidth=1.25,
            linestyle=ls,
            color=col,
            shrinkA=32,
            shrinkB=32,
            zorder=1,
        )
        ax.add_patch(arrow)

    # Draw node boxes.
    for n in nodes:
        x, y = coords[n["id"]]
        if n.get("is_target"):
            fc, ec, tc = FOREST, FOREST, "white"
        elif n.get("is_challenge"):
            fc, ec, tc = "#FBF3E2", BRASS, INK
        else:
            fc, ec, tc = PAPER, FOREST, INK

        label = n["short_name"]
        if len(label) > 22:
            label = label[:20] + ".."
        tag = "SPEC" if n.get("is_challenge") else ("TARGET" if n.get("is_target") else n["kind"].upper()[:3])
        box = mpatches.FancyBboxPatch(
            (x - 0.105, y - 0.095),
            0.21,
            0.19,
            boxstyle="round,pad=0.015,rounding_size=0.025",
            facecolor=fc,
            edgecolor=ec,
            linewidth=1.5 if (n.get("is_target") or n.get("is_challenge")) else 1.1,
            zorder=3,
        )
        ax.add_patch(box)
        ax.text(
            x,
            y + 0.032,
            tag,
            ha="center",
            va="center",
            fontsize=6.5,
            fontweight="bold",
            color="#E8DFC8" if n.get("is_target") else BRASS,
            zorder=4,
        )
        ax.text(
            x,
            y - 0.025,
            label,
            ha="center",
            va="center",
            fontsize=7.6,
            family="monospace",
            color=tc,
            zorder=4,
        )

    ax.set_xlim(-0.02, 1.02)
    ax.set_ylim(-0.04, 1.06)
    ax.axis("off")
    ax.set_title(
        f"Verified Lean 4 Lemma Dependency DAG ({len(nodes)} declarations, {len(edges)} edges)",
        fontsize=11,
        pad=10,
        color=INK,
        fontweight="bold",
    )
    reject_symlink_chain(out_pdf, out_pdf.name)
    out_pdf.parent.mkdir(parents=True, exist_ok=True)
    fig.savefig(out_pdf, bbox_inches="tight", dpi=200)
    plt.close(fig)


def render_fig_evolution(
    evolution: dict[str, Any] | None,
    telemetry: dict[str, Any] | None,
    out_pdf: pathlib.Path,
) -> None:
    fig, (ax1, ax2) = plt.subplots(1, 2, figsize=(8.8, 3.4), facecolor="white")
    fig.subplots_adjust(wspace=0.34)

    hist = validate_evolution_history(evolution)
    if hist:
        gens = [int(h["generation"]) if "generation" in h else i for i, h in enumerate(hist)]
        fits = [float(h["best_fitness"]) for h in hist]
        pruned = [int(h.get("pruned_branches", 0)) for h in hist]

        ax1.plot(gens, fits, marker="o", linewidth=2.0, color=FOREST, label="Best certified fitness")
        ax1.fill_between(gens, min(fits) - abs(min(fits)) * 0.02 - 0.5, fits, color=FOREST, alpha=0.08)
        ax1.set_title("AlphaEvolve Convergence", fontsize=10, fontweight="bold", pad=8)
        ax1.set_xlabel("Generation", fontsize=9)
        ax1.set_ylabel("Fitness score", fontsize=9)
        ax1.grid(True, linestyle=":", color=RULE, alpha=0.9)
        ax1.spines["top"].set_visible(False)
        ax1.spines["right"].set_visible(False)
        ax1.legend(frameon=False, fontsize=8, loc="lower right")

        ax2.bar(gens, pruned, width=0.52, color=BRASS, alpha=0.85, edgecolor=INK, linewidth=0.6)
        ax2.set_title("Cumulative Pruned Dead Branches", fontsize=10, fontweight="bold", pad=8)
        ax2.set_xlabel("Generation", fontsize=9)
        ax2.set_ylabel("Pruned branches", fontsize=9)
        ax2.grid(True, axis="y", linestyle=":", color=RULE, alpha=0.9)
        ax2.spines["top"].set_visible(False)
        ax2.spines["right"].set_visible(False)
    else:
        for ax, title_txt in (
            (ax1, "AlphaEvolve Convergence"),
            (ax2, "Cumulative Pruned Dead Branches"),
        ):
            ax.set_facecolor(WELL)
            ax.text(
                0.5,
                0.52,
                "No evolution trajectory recorded\nfor this proof bundle",
                ha="center",
                va="center",
                fontsize=9.2,
                color=MUTED,
                transform=ax.transAxes,
            )
            ax.set_title(title_txt, fontsize=10, fontweight="bold", pad=8)
            ax.set_xticks([])
            ax.set_yticks([])
            for sp_name in ("top", "right", "bottom", "left"):
                ax.spines[sp_name].set_color(RULE)
    if telemetry and int(telemetry.get("total_events", 0)) > 0:
        hr = float(telemetry.get("tactic_cascade_hit_rate", 0.0)) * 100.0
        comp = float(telemetry.get("avg_compression_ratio", 1.0))
        fig.suptitle(
            f"Discovery & Verification Efficiency  |  APOLLO Cascade Hit: {hr:.1f}%  |  Compression Ratio: {comp:.3f}",
            fontsize=9.5,
            y=1.03,
            color=MUTED,
        )

    reject_symlink_chain(out_pdf, out_pdf.name)
    out_pdf.parent.mkdir(parents=True, exist_ok=True)
    fig.savefig(out_pdf, bbox_inches="tight", dpi=200)
    plt.close(fig)


def _render_empty_panel(ax: Any, title_txt: str, message: str) -> None:
    ax.set_facecolor(WELL)
    ax.text(
        0.5,
        0.52,
        message,
        ha="center",
        va="center",
        fontsize=9.2,
        color=MUTED,
        transform=ax.transAxes,
    )
    ax.set_title(title_txt, fontsize=9.8, fontweight="bold", pad=8)
    ax.set_xticks([])
    ax.set_yticks([])
    for sp_name in ("top", "right", "bottom", "left"):
        ax.spines[sp_name].set_color(RULE)


def render_fig_geometry(
    evolution: dict[str, Any] | None,
    telemetry: dict[str, Any] | None,
    out_pdf: pathlib.Path,
) -> None:
    """Render recorded telemetry and search profile figures without synthetic curves (SEC-12)."""
    fig, (ax1, ax2) = plt.subplots(1, 2, figsize=(8.8, 3.4), facecolor="white")
    fig.subplots_adjust(wspace=0.35)

    events = (telemetry or {}).get("events") or []
    hist = validate_evolution_history(evolution)

    # Left panel: recorded per-stage event counts from telemetry, or archive niche growth from evolution,
    # or an honest empty-state panel (NEVER a hardcoded synthetic curve).
    if events:
        stage_counts: dict[str, int] = {}
        for ev in events:
            st = str(ev.get("stage") or "unknown")[:22]
            stage_counts[st] = stage_counts.get(st, 0) + 1
        stages = list(stage_counts.keys())
        counts = [stage_counts[s] for s in stages]
        y_pos = np.arange(len(stages))
        ax1.barh(y_pos, counts, color=BRASS, alpha=0.85, height=0.52)
        ax1.set_yticks(y_pos)
        ax1.set_yticklabels(stages, fontsize=8)
        ax1.invert_yaxis()
        ax1.set_xlabel("Recorded events", fontsize=9)
        ax1.set_title("Recorded Telemetry Events by Stage", fontsize=9.8, fontweight="bold", pad=8)
        ax1.grid(True, axis="x", linestyle=":", color=RULE)
        ax1.spines["top"].set_visible(False)
        ax1.spines["right"].set_visible(False)
    elif hist:
        gens = [int(h["generation"]) if "generation" in h else i for i, h in enumerate(hist)]
        niches = [int(h.get("archive_niches", 0)) for h in hist]
        ax1.plot(gens, niches, marker="s", linewidth=2.0, color=FOREST, label="Archive niches")
        ax1.set_title("Recorded MAP-Elites Archive Coverage", fontsize=9.8, fontweight="bold", pad=8)
        ax1.set_xlabel("Generation", fontsize=9)
        ax1.set_ylabel("Populated niches", fontsize=9)
        ax1.grid(True, linestyle=":", color=RULE)
        ax1.spines["top"].set_visible(False)
        ax1.spines["right"].set_visible(False)
        ax1.legend(frameon=False, fontsize=7.8, loc="lower right")
    else:
        _render_empty_panel(
            ax1,
            "Recorded Telemetry Events by Stage",
            "No telemetry events recorded\nfor this proof bundle",
        )

    # Right panel: measured stage latency from telemetry, or honest empty-state panel.
    if events:
        labels = [str(e.get("stage") or f"ev{i}")[:22] for i, e in enumerate(events[-6:])]
        lats = [float(e.get("repl_latency_ms", 0.0)) for e in events[-6:]]
        y_pos = np.arange(len(labels))
        ax2.barh(y_pos, lats, color=FOREST, alpha=0.82, height=0.52)
        ax2.set_yticks(y_pos)
        ax2.set_yticklabels(labels, fontsize=8)
        ax2.invert_yaxis()
        ax2.set_xlabel("Measured stage latency (ms)", fontsize=9)
        ax2.set_title("Measured Lean / Search Stage Latency", fontsize=9.8, fontweight="bold", pad=8)
        ax2.grid(True, axis="x", linestyle=":", color=RULE)
        ax2.spines["top"].set_visible(False)
        ax2.spines["right"].set_visible(False)
    else:
        _render_empty_panel(
            ax2,
            "Measured Lean / Search Stage Latency",
            "No stage latency telemetry recorded\nfor this proof bundle",
        )

    reject_symlink_chain(out_pdf, out_pdf.name)
    out_pdf.parent.mkdir(parents=True, exist_ok=True)
    fig.savefig(out_pdf, bbox_inches="tight", dpi=200)
    plt.close(fig)


def generate_all_figures(
    dag: dict[str, Any],
    evolution: dict[str, Any] | None,
    telemetry: dict[str, Any] | None,
    out_dir: pathlib.Path,
) -> dict[str, pathlib.Path]:
    paths = {
        "dag": out_dir / "fig_dag.pdf",
        "evolution": out_dir / "fig_evolution.pdf",
        "geometry": out_dir / "fig_geometry.pdf",
    }
    render_fig_dag(dag, paths["dag"])
    render_fig_evolution(evolution, telemetry, paths["evolution"])
    render_fig_geometry(evolution, telemetry, paths["geometry"])
    return paths
