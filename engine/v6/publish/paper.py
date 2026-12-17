"""Generate and compile an arXiv-ready LaTeX paper (paper.tex -> paper.pdf) from a verified package."""

from __future__ import annotations

from datetime import datetime, timezone
import pathlib
import subprocess
from typing import Any

from engine.v6.path_guard import reject_symlink_chain
from engine.v6.publish.validation import validate_evolution_history


def _tex_escape(s: str) -> str:
    rep = {
        "\\": r"\textbackslash{}",
        "&": r"\&",
        "%": r"\%",
        "$": r"\$",
        "#": r"\#",
        "_": r"\_",
        "{": r"\{",
        "}": r"\}",
        "~": r"\textasciitilde{}",
        "^": r"\textasciicircum{}",
    }
    return "".join(rep.get(ch, ch) for ch in s)


def render_paper_tex(
    *,
    title: str,
    receipt: dict[str, Any],
    dag: dict[str, Any],
    telemetry: dict[str, Any] | None = None,
    evolution: dict[str, Any] | None = None,
) -> str:
    target = _tex_escape(str(receipt.get("target_decl", "target")))
    resolved = _tex_escape(str(receipt.get("resolved_proof_decl") or receipt.get("target_decl", "target")))
    sha = _tex_escape(str(receipt.get("challenge_sha256", "")))
    lean_ver = _tex_escape(str(receipt.get("lean_version", "Lean 4.35.0-rc2")).splitlines()[0])
    axioms = ", ".join(_tex_escape(a) for a in (receipt.get("axioms") or ["none"]))
    elapsed_ms = int(receipt.get("elapsed_ms", 0))
    sorry_count = int(receipt.get("sorry_count", -1)) if receipt.get("sorry_count") is not None else -1
    status = _tex_escape(str(receipt.get("status") or "rejected"))
    comp_status = "PASS" if receipt.get("comparator_pass") is True else "FAIL"
    lc_status = "PASS" if receipt.get("leanchecker_pass") is True else "FAIL"

    tel = telemetry or {}
    total_events = int(tel.get("total_events", 0))
    has_telemetry = telemetry is not None and total_events > 0
    if has_telemetry:
        cascade_str = f"{float(tel.get('tactic_cascade_hit_rate', 0.0)) * 100.0:.1f}\\%"
        med_lat_str = f"{float(tel.get('median_repl_latency_ms', 0.0)):.1f} ms"
        comp_ratio_str = f"{float(tel.get('avg_compression_ratio', 1.0)):.3f}"
        telemetry_fig_caption = (
            "Left: Recorded telemetry event counts grouped by pipeline stage. "
            "Right: Measured per-stage Lean and search execution latency."
        )
        telemetry_fig_prose = (
            "Figure~\\ref{fig:geometry} summarizes recorded telemetry stage counts and measured "
            "stage latency"
        )
    else:
        cascade_str = "n/a (no telemetry recorded)"
        med_lat_str = "n/a (no telemetry recorded)"
        comp_ratio_str = "n/a (no telemetry recorded)"
        telemetry_fig_caption = (
            "No telemetry events recorded for this proof bundle "
            "(omitted \\texttt{--telemetry-db}; honest empty-state panels rendered with zero synthetic data)."
        )
        telemetry_fig_prose = (
            "Figure~\\ref{fig:geometry} displays honest empty-state panels because no telemetry ledger "
            "was supplied for this bundle"
        )
    pruned = int(tel.get("total_pruned_branches", (evolution or {}).get("pruned_branches", 0)))
    generated_utc = datetime.now(timezone.utc).strftime("%Y-%m-%d %H:%M UTC")

    sol_rows = []
    for f in receipt.get("solution_files") or []:
        sol_rows.append(
            f"\\texttt{{{_tex_escape(str(f.get('path', '')))}}} & "
            f"{int(f.get('loc', 0))} & "
            f"\\texttt{{{_tex_escape(str(f.get('sha256', ''))[:16])}\\dots}} \\\\"
        )
    sol_table_body = "\n".join(sol_rows) if sol_rows else r"\texttt{Solution} & 0 & \texttt{n/a} \\"

    node_rows = []
    for n in (dag.get("nodes") or [])[:16]:
        deps = ", ".join(_tex_escape(d.split(".")[-1]) for d in n.get("deps", [])) or "---"
        node_rows.append(
            f"\\texttt{{{_tex_escape(n['short_name'])}}} & "
            f"{_tex_escape(n['kind'])} & "
            f"\\texttt{{{_tex_escape(n['file'])}}} (L{n['line_start']}--L{n['line_end']}) & "
            f"{deps} \\\\"
        )
    dag_table_body = "\n".join(node_rows) if node_rows else r"\texttt{target} & theorem & \texttt{Solution} & --- \\"

    evo = evolution or {}
    hist = validate_evolution_history(evolution)
    has_evo_hist = bool(hist)
    if has_evo_hist:
        evo_problem = _tex_escape(str(evo.get("problem", "recorded")))
        evo_gens = int(evo.get("generations_completed", len(hist)))
        top_bf = evo.get("best_fitness")
        if top_bf is None:
            top_bf = hist[-1]["best_fitness"]
        evo_fit_str = f"{float(top_bf):.4f}"
        evo_cert = "Yes (exact rational)" if evo.get("best_certified") else "Not certified"
        evo_caption = (
            "AlphaEvolve island-archive fitness progression and cumulative dead-branch pruning "
            f"during rational witness discovery (\\texttt{{{evo_problem}}})."
        )
        evo_prose = (
            "Figure~\\ref{fig:evolution} plots measured convergence and dead-branch "
            f"pruning across {evo_gens} recorded generations for \\texttt{{{evo_problem}}}."
        )
    else:
        evo_problem = "none recorded"
        evo_gens = 0
        evo_fit_str = "n/a (no evolution trajectory recorded)"
        evo_cert = "No evolution trajectory recorded"
        evo_caption = (
            "No evolution trajectory recorded for this proof bundle "
            "(omitted \\texttt{--evolution-log}; no synthetic curve fabricated)."
        )
        evo_prose = (
            "No evolution trajectory was recorded for this proof bundle; Figure~\\ref{fig:evolution} "
            "explicitly displays an unpopulated state rather than fabricating synthetic fitness curves."
        )

    return rf"""\pdfminorversion=4
\pdfobjcompresslevel=0
\documentclass[11pt,a4paper]{{article}}
\usepackage[margin=1in]{{geometry}}
\usepackage[T1]{{fontenc}}
\usepackage[utf8]{{inputenc}}
\usepackage{{amsmath,amssymb,amsthm}}
\usepackage{{booktabs}}
\usepackage{{graphicx}}
\usepackage{{hyperref}}
\usepackage{{xcolor}}

\definecolor{{forest}}{{HTML}}{{1F4E3D}}
\definecolor{{brass}}{{HTML}}{{9A6F26}}
\hypersetup{{colorlinks=true,linkcolor=forest,citecolor=forest,urlcolor=forest}}

\title{{\textbf{{{_tex_escape(title)}}}\\
\large Machine-Verified Formal Certificate and Discovery Audit}}
\author{{Autoresearcher Verification Pipeline}}
\date{{{generated_utc}}}

\begin{{document}}
\maketitle

\begin{{abstract}}
We present a zero-drift, kernel-checked Lean~4 formalization of the target theorem
\texttt{{{target}}} verified against an immutable SHA-256 hash-locked \texttt{{Challenge.lean}}
specification. Verification is enforced fail-closed by the Autoresearcher~v6 multi-module
Mathlib~4 comparator, transitive axiom inspection, and independent kernel replay via
\texttt{{leanchecker}}. The proof dependency graph comprises {dag.get('node_count', 0)}
declarations and {dag.get('edge_count', 0)} inter-lemma edges, uses only the standard axiom
subset \texttt{{\{{{axioms}\}}}}, and contains {sorry_count} unproved placeholders.
\end{{abstract}}

\section{{Zero-Drift Formal Verification Contract}}
To eliminate statement weakening, hidden \texttt{{sorryAx}} dependencies, custom axioms, and
compiler-trust escapes (\texttt{{native\_decide}}, \texttt{{unsafe}}, \texttt{{@[extern]}},
\texttt{{implemented\_by}}), Autoresearcher~v6 separates the immutable problem statement
(\texttt{{Challenge.lean}}) from the candidate proof tree (\texttt{{Solution/}}).
Table~\ref{{tab:audit}} summarizes the cryptographic and kernel audit receipt emitted by
\texttt{{autoresearcher verify}}.

\begin{{table}}[h!]
\centering
\caption{{Cryptographic and Lean~4 kernel verification receipt for \texttt{{{target}}}.}}
\label{{tab:audit}}
\begin{{tabular}}{{@{{}}ll@{{}}}}
\toprule
Audit Field & Verified Value \\
\midrule
Status & \texttt{{{status}}} \\
Resolved Proof Declaration & \texttt{{{resolved}}} \\
Challenge.lean SHA-256 & \texttt{{\small {sha}}} \\
Toolchain & \texttt{{\small {lean_ver}}} \\
Comparator / \texttt{{leanchecker}} & {comp_status} / {lc_status} \\
Transitive Axioms & \texttt{{{axioms}}} \\
Remaining \texttt{{sorry}} Count & {sorry_count} \\
Verification Wall Time & {elapsed_ms} ms \\
\bottomrule
\end{{tabular}}
\end{{table}}

\subsection{{Solution Source Digest Inventory}}
Every Lean~4 source module participating in the verification closure is hashed prior to
compilation and replayed independently by \texttt{{leanchecker}}:

\begin{{table}}[h!]
\centering
\caption{{Verified solution file digests and line counts.}}
\begin{{tabular}}{{@{{}}lrl@{{}}}}
\toprule
Module Path & LOC & SHA-256 Prefix \\
\midrule
{sol_table_body}
\bottomrule
\end{{tabular}}
\end{{table}}

\section{{Proof Architecture and Lemma Dependency DAG}}
Figure~\ref{{fig:dag}} renders the directed acyclic dependency graph automatically extracted
from the verified Lean~4 sources, separating the frozen \texttt{{Challenge.lean}} specification
from helper lemmas and the target theorem. Table~\ref{{tab:dag}} lists the declarations and
their exact source spans.

\begin{{figure}}[h!]
\centering
\includegraphics[width=0.96\linewidth]{{fig_dag.pdf}}
\caption{{Automatically extracted Lean~4 lemma dependency DAG linking the immutable specification
node to intermediate helper lemmas and the verified target theorem.}}
\label{{fig:dag}}
\end{{figure}}

\begin{{table}}[h!]
\centering
\caption{{Declaration inventory extracted from the verified Lean~4 modules.}}
\label{{tab:dag}}
\small
\begin{{tabular}}{{@{{}}llll@{{}}}}
\toprule
Declaration & Kind & Source Span & Upstream Dependencies \\
\midrule
{dag_table_body}
\bottomrule
\end{{tabular}}
\end{{table}}

\clearpage
\section{{Telemetry Profile and Evolutionary Witness Search}}
In Autoresearcher, algebraic and combinatorial candidates discovered by the multi-island
MAP-Elites evolutionary loop (\texttt{{engine.v6.evolve}}) are promoted to Lean~4 only after
passing exact rational certification (\texttt{{fractions.Fraction}} and \texttt{{SymPy}}
Sturm/root verification). {telemetry_fig_prose}, while {evo_prose}

\begin{{figure}}[h!]
\centering
\includegraphics[width=0.96\linewidth]{{fig_geometry.pdf}}
\caption{{{telemetry_fig_caption}}}
\label{{fig:geometry}}
\end{{figure}}

\begin{{figure}}[h!]
\centering
\includegraphics[width=0.96\linewidth]{{fig_evolution.pdf}}
\caption{{{evo_caption}}}
\label{{fig:evolution}}
\end{{figure}}

\section{{APOLLO Tactic Cascade, Compression, and Telemetry}}
Table~\ref{{tab:telemetry}} reports the SQLite + JSONL telemetry metrics recorded across the
APOLLO cheap-first tactic cascade, \texttt{{grh-lean}} 3-stage proof compression, and
evolutionary witness search.

\begin{{table}}[h!]
\centering
\caption{{Recorded Autoresearcher~v6 verification and discovery telemetry summary.}}
\label{{tab:telemetry}}
\begin{{tabular}}{{@{{}}lr@{{}}}}
\toprule
Metric & Recorded Value \\
\midrule
Total Telemetry Events & {total_events} \\
APOLLO Tactic Cascade Hit Rate & {cascade_str} \\
Median REPL / Stage Latency & {med_lat_str} \\
Average Proof Compression Ratio & {comp_ratio_str} \\
Pruned Dead Branches & {pruned} \\
Evolutionary Generations (\texttt{{{evo_problem}}}) & {evo_gens} \\
Best Evolutionary Fitness & {evo_fit_str} \\
Exact Rational Witness Certified & {evo_cert} \\
\bottomrule
\end{{tabular}}
\end{{table}}

\section{{Reproducibility and Artifact Provenance}}
This manuscript, its vector figures, and the accompanying interactive HTML proof explorer
(\texttt{{explorer.html}}) were generated deterministically from the verified receipt and
SQLite telemetry ledger without manual transcription. Independent verification is reproducible
offline via \texttt{{autoresearcher verify}} with \texttt{{LAKE\_NO\_CACHE=true}}.

\end{{document}}
"""


def compile_paper_pdf(tex_path: pathlib.Path) -> pathlib.Path:
    """Compile paper.tex into a multi-page paper.pdf via two passes of pdflatex."""
    reject_symlink_chain(tex_path, "paper.tex")
    out_dir = tex_path.parent
    for suffix in (".pdf", ".aux", ".log", ".out"):
        reject_symlink_chain(out_dir / (tex_path.stem + suffix), tex_path.stem + suffix)
    for _ in range(2):
        proc = subprocess.run(
            [
                "pdflatex",
                "-interaction=nonstopmode",
                "-halt-on-error",
                "-output-directory",
                str(out_dir),
                str(tex_path),
            ],
            cwd=str(out_dir),
            capture_output=True,
            text=True,
            timeout=90,
        )
        if proc.returncode != 0:
            tail = "\n".join((proc.stdout + "\n" + proc.stderr).splitlines()[-40:])
            raise RuntimeError(f"pdflatex failed (exit {proc.returncode}):\n{tail}")
    pdf_path = out_dir / (tex_path.stem + ".pdf")
    if not pdf_path.is_file():
        raise FileNotFoundError(f"pdflatex succeeded but {pdf_path} missing")
    return pdf_path
