---
name: phase-sweep-colab
description: Sweep a threshold locally, plan a capped Colab replay, and render the measured regimes as a vector figure.
---

# Measure a boundary, not just a best point

From repository root, calibrate on the scalar closure model: observe a
disturbance in `[-rho,rho]`, then choose `|u| <= cap` to minimize worst
absolute terminal error. The endpoint gives a lower bound; clipping the
observed value to the control interval gives a matching causal upper bound.
This is a plotting and transport control, not a new theorem.

```sh
set -eu
work=$(mktemp -d)
cat > "$work/sweep.py" <<'PY'
import csv
import sys
from fractions import Fraction as F
from pathlib import Path
from exact_lp import solve_exact_lp

with Path(sys.argv[1]).open("w", newline="") as f:
    rows = csv.writer(f)
    rows.writerow(("rho", "cap", "L", "U", "residual", "lp_rows", "cost_display"))
    for rho in (1, 2, 3):
        for cap in (0, 1, 2, 3):
            # Endpoint relaxation: minimize error with 0 <= u <= cap.
            lp = solve_exact_lp([0, 1], A_ub=[[1, 0], [-1, -1]], b_ub=[cap, -rho])
            upper = F(rho - min(rho, cap))
            if lp.status != "optimal" or lp.objective != upper:
                raise ValueError("endpoint/policy mismatch")
            rows.writerow((rho, cap, lp.objective, upper, upper-lp.objective, 2, float(upper)))
PY
PYTHONPATH=verification/oracles python3 -B "$work/sweep.py" "$work/phase.csv"
test "$(wc -l < "$work/phase.csv")" -eq 13
python3 -B research/remote/colab_runner.py "$work/sweep.py" --cpu --dry-run \
  --upload verification/oracles/exact_lp.py:/content/exact_lp.py \
  --timeout 120 --max-cu 0.25 --artifact /content/phase.csv \
  --out-dir "$work/remote" --report-out "$work/plan.json" -- /content/phase.csv
```

**Cloud checklist:** the scratch script must be outside the repo (standalone
upload mode). On Google Colab Pro+, use the *same* command with `--live` in
place of `--dry-run` only after explicit authorization and a reservation under
both the spec CU limit and remaining shared EUR 3/day. Never pass `--keep`.
Inspect the report for `exit_code == 0`, `stop_failed == false`, artifact hash
and an unconditional stop step (auto-teardown in `finally`). Compare
`cmp "$work/phase.csv" "$work/remote/phase.csv"`; a dry-run has no remote results.

**Vector figure (TikZ/PGFPlots):** retain exact CSV bounds and solver work
(`lp_rows` here); round only display fields. Render the control's two regimes:

```sh
(cd "$work" && cat > fig_phase_map.tex <<'TEX'
\documentclass[tikz]{standalone}
\usepackage{pgfplots}
\pgfplotsset{compat=1.18}
\begin{document}\begin{tikzpicture}
\begin{axis}[xlabel={Disturbance radius},ylabel={Control cap},colorbar,
colorbar style={ylabel={Certified cost}}]
\addplot[scatter,only marks,scatter src=explicit] table[
x=rho,y=cap,meta=cost_display,col sep=comma]{phase.csv};
\end{axis}\end{tikzpicture}\end{document}
TEX
pdflatex -no-shell-escape -halt-on-error fig_phase_map.tex)
```

**Failure modes:** stop on empty axes, missing rows, changed model SHA,
unpriced CU, failed teardown or absent artifacts. For a real spec replace the
control family with its registered grid and compare methods on identical
instances, reporting `[L, U]`, residual and solver cost for each.
