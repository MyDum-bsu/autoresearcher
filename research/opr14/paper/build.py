"""Render the Markdown note and two vector figures locally.

With --check compare generated LaTeX and PDFs byte for byte. With --tex DIR also
preserve all generated LaTeX and the final log for inspection or reuse.
"""

import argparse
import csv
import json
import math
import os
import re
import shutil
import subprocess
import tempfile
from fractions import Fraction
from pathlib import Path

HERE = Path(__file__).resolve().parent
NOTE = HERE.parent / "OPR14_TECHNICAL_REPORT.md"
ENV = {**os.environ, "SOURCE_DATE_EPOCH": "1797033600", "FORCE_SOURCE_DATE": "1", "TZ": "UTC"}


def call(cmd, directory):
    p = subprocess.run(cmd, capture_output=True, env=ENV, cwd=directory, text=True)
    if p.returncode:
        raise RuntimeError(f"Failed {cmd}\n{p.stdout[-2200:]}\n{p.stderr[-1200:]}")
    return p.stdout


def phase_data() -> str:
    with (HERE / "phase.csv").open(encoding="utf8", newline="") as data:
        table = list(csv.DictReader(data))
    if [row["id"] for row in table] != list("EPWHA"):
        raise ValueError("Phase map is incomplete")
    return "".join(
        rf"\def\{key}{row['id']}{{{row[key]}}}" + "\n"
        for row in table
        for key in ("label", "condition", "method", "guarantee")
    )


def gap_data() -> str:
    source = HERE.parent / "receipts" / "relaxation.json"
    values = json.loads(source.read_text())["sharp_by_n"]
    pts = []
    for n in range(1, 33):
        value = Fraction(values[str(n)])
        if value != Fraction(n**n, n**n - (n - 1) ** n):
            raise ValueError(f"Gap receipt mismatch at n={n}")
        pts.append(f"{math.log2(n):.7f}/{float(value - 1):.7f}")
    return (
        "\\def\\gappoints{" + ",".join(pts) + "}\n"
        "\\def\\gapthree{" + pts[2].replace("/", ",") + "}\n"
        "\\def\\gaplimit{" + f"{1 / (math.e - 1):.7f}" + "}\n"
    )


def manuscript() -> str:
    body = call(
        [
            "pandoc",
            "--from=markdown+tex_math_dollars+raw_tex",
            "--to=latex",
            "--wrap=none",
            "--shift-heading-level-by=-1",
            NOTE.name,
        ],
        NOTE.parent,
    )
    body = body[body.index(r"\section{Abstract}") :]
    body = body.replace(r"\section{Abstract}", r"\subsection{Abstract}")
    body = body.replace(r"\begin{figure}", r"\begin{figure}[htbp]")
    body = re.sub(
        r"^\\pandocbounded.*(fig_phase_map|fig_gap)\.pdf.*$",
        lambda m: r"\includegraphics[width=\linewidth]{" + m[1] + ".pdf}",
        body,
        flags=re.MULTILINE,
    )
    if body.count(r"\includegraphics[width=\linewidth]") != 2:
        raise ValueError("Unexpected figure count")
    body = body.replace("P′", "P" + r"\ensuremath{^{\prime}}")
    body = body.replace(r"\def\LTcaptype{none}", "")
    for marker, lines in (
        (r"\textbf{Theorem H.}", 6),
        (r"\textbf{Lemma 1 (price formulation).}", 6),
        (r"\textbf{Table 1.", 14),
        (r"\textbf{Table 2.", 15),
        (r"\textbf{Table 3.", 14),
        (r"\section{10.", 22),
    ):
        body = body.replace(marker, rf"\Needspace{{{lines}\baselineskip}}" + "\n" + marker)
    body = re.sub(
        r"\\texttt\{[^{}]{15,}\}",
        lambda m: m[0].replace(".", r".\allowbreak{}").replace(r"\_", r"\_\allowbreak{}"),
        body,
    )
    # Allocate space to the long exact rational entries. Pandoc defaults to equal widths.
    layouts = [
        [0.256, 0.25, 0.494],
        [0.087, 0.10, 0.10, 0.216, 0.357, 0.14],
        [0.08, 0.12, 0.09, 0.15, 0.12, 0.20, 0.24],
        [0.285, 0.365, 0.350],
    ]
    tables = iter(layouts)

    def tab(match):
        widths = iter(next(tables))
        table = re.sub(r"\\real\{[0-9.]+\}", lambda _: rf"\real{{{next(widths)}}}", match[0])
        if next(widths, None) is not None:
            raise ValueError("Unexpected number of columns")
        table = table.replace(
            r"\begin{minipage}[b]{\linewidth}",
            r"\begin{minipage}[b]{\linewidth}\sffamily\bfseries\color{navy}",
        )
        return r"\small " + table

    body = re.sub(r"\\begin\{longtable\}.*?\\end\{longtable\}", tab, body, flags=re.DOTALL)
    if next(tables, None) is not None:
        raise ValueError("A table is missing")
    for marker in (r"\section{Appendix A.", r"\subsection{A.2.", r"\subsection{A.3."):
        body = body.replace(marker, r"\clearpage" + marker)
    body = body.replace(r"\section{Source ledger}", r"\clearpage\section{Source ledger}\small")
    body = re.sub(r"\\\\\s*\\texttt\{([a-f0-9]{64})\}", lambda m: r"\hashline{" + m[1] + "}", body)
    if body.count(r"\hashline{") != 12:
        raise ValueError("Unexpected source digest count")
    tex = (HERE / "template.tex").read_text().replace("% BODY", body.strip())
    return "\n".join(line.rstrip() for line in tex.splitlines()) + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--tex", type=Path)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory() as tmp:
        folder = Path(tmp)
        (folder / "phase-data.tex").write_text(phase_data())
        (folder / "gap-data.tex").write_text(gap_data())
        for fig in ("fig_phase_map.tex", "fig_gap.tex"):
            shutil.copyfile(HERE / fig, folder / fig)
        (folder / "main.tex").write_text(manuscript())
        for stem, passes in (("fig_phase_map", 1), ("fig_gap", 1), ("main", 3)):
            for _ in range(passes):
                call(
                    [
                        "pdflatex",
                        "-no-shell-escape",
                        "-halt-on-error",
                        "-interaction=nonstopmode",
                        stem + ".tex",
                    ],
                    folder,
                )
            log = (folder / (stem + ".log")).read_text(errors="replace")
            if args.tex:
                args.tex.mkdir(exist_ok=True, parents=True)
                for name in (
                    stem + ".log",
                    stem + ".tex",
                    "phase-data.tex",
                    "gap-data.tex",
                    stem + ".pdf",
                ):
                    shutil.copyfile(folder / name, args.tex / name)
            for issue in (
                "Overfull",
                "Missing character",
                "undefined references",
                "multiply defined",
            ):
                if issue in log:
                    lines = [line for line in log.splitlines() if issue in line]
                    raise ValueError(f"{stem} diagnostics\n" + "\n".join(lines[:12]))
        for name in (
            "phase-data.tex",
            "gap-data.tex",
            "fig_phase_map.pdf",
            "fig_gap.pdf",
            "main.tex",
            "main.pdf",
        ):
            if args.check:
                if (HERE / name).read_bytes() != (folder / name).read_bytes():
                    raise ValueError("Generated file changed " + name)
            else:
                shutil.copyfile(folder / name, HERE / name)
            print(name, (HERE / name).stat().st_size, "bytes")


if __name__ == "__main__":
    main()
