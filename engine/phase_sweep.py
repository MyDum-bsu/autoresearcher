"""Stage 1 wide phase-sweep explorer with exact certificates.

The default local backend is the repository's pure-Python exact rational LP
solver. Optional numerical backends are fail-closed when their dependencies are
absent; no approximate backend may emit a row unless the resulting two-sided
certificate passes :func:`engine.certificates.verify_certificate`.
"""

from __future__ import annotations

import argparse
import csv
import dataclasses
import itertools
import json
import math
import os
import subprocess
import sys
from fractions import Fraction
from pathlib import Path
from typing import Any, Iterable, Mapping, Sequence

from engine.certificates import TwoSidedCertificate, make_certificate, verify_certificate
from engine.spec_schema import ProblemSpec, load_problem_spec
from verification.oracles.exact_lp import solve_exact_lp

DEFAULT_MAX_SWEEP_POINTS = 2048
EXACT_LP_BACKEND = "exact_lp"
OPTIONAL_BACKENDS = frozenset({"scipy", "cvxpy", "highs"})
SUPPORTED_BACKENDS = frozenset({EXACT_LP_BACKEND, *OPTIONAL_BACKENDS})


class PhaseSweepError(RuntimeError):
    """Base phase-sweep failure."""


class SweepBackendError(PhaseSweepError):
    """Raised when a requested local/remote backend is unavailable or invalid."""


@dataclasses.dataclass(frozen=True)
class SweepPoint:
    parameters: tuple[tuple[str, Any], ...]

    def as_dict(self) -> dict[str, Any]:
        return dict(self.parameters)


@dataclasses.dataclass(frozen=True)
class CertifiedSweepRow:
    parameters: tuple[tuple[str, Any], ...]
    rho: Fraction
    cap: Fraction
    certificate: TwoSidedCertificate
    lp_rows: int
    solver: str

    def csv_record(self) -> dict[str, str]:
        cert = self.certificate
        record = {key: _format_value(value) for key, value in self.parameters}
        record.update(
            {
                "rho": _format_fraction(self.rho),
                "cap": _format_fraction(self.cap),
                "L": _format_fraction(cert.lower_bound),
                "U": _format_fraction(cert.upper_bound),
                "policy_value": _format_fraction(cert.policy_value),
                "residual": _format_fraction(cert.upper_bound - cert.lower_bound),
                "tolerance": _format_fraction(cert.tolerance),
                "taxonomy": cert.taxonomy,
                "lower_method": cert.lower_method,
                "upper_method": cert.upper_method,
                "lp_rows": str(self.lp_rows),
                "solver": self.solver,
                "cost_display": str(float(cert.upper_bound)),
            }
        )
        return record


@dataclasses.dataclass(frozen=True)
class PhaseSweepResult:
    rows: tuple[CertifiedSweepRow, ...]
    csv_path: Path | None
    summary_path: Path | None
    tex_path: Path | None
    pdf_path: Path | None
    backend: str

    def summary_dict(self) -> dict[str, Any]:
        residuals = [row.certificate.upper_bound - row.certificate.lower_bound for row in self.rows]
        return {
            "schema_version": 1,
            "backend": self.backend,
            "point_count": len(self.rows),
            "verified_certificates": len(self.rows),
            "max_residual": _format_fraction(max(residuals)) if residuals else "0",
            "csv_path": self.csv_path.name if self.csv_path else None,
            "tex_path": self.tex_path.name if self.tex_path else None,
            "pdf_path": self.pdf_path.name if self.pdf_path else None,
        }


def _format_fraction(value: Fraction) -> str:
    return str(value.numerator) if value.denominator == 1 else f"{value.numerator}/{value.denominator}"


def _format_value(value: Any) -> str:
    if isinstance(value, Fraction):
        return _format_fraction(value)
    return str(value)


def _fraction(value: Any, *, field: str) -> Fraction:
    if isinstance(value, Fraction):
        return value
    if type(value) is int:
        return Fraction(value)
    if isinstance(value, str) and value.strip():
        try:
            return Fraction(value.strip())
        except (ValueError, ZeroDivisionError) as exc:
            raise PhaseSweepError(f"{field} is not an exact rational: {value!r}") from exc
    raise PhaseSweepError(f"{field} is not an exact rational: {value!r}")


def expand_sweep_grid(sweep: Mapping[str, Any], *, max_points: int = DEFAULT_MAX_SWEEP_POINTS) -> tuple[SweepPoint, ...]:
    """Expand inclusive ranges/lists/scalars into a deterministic Cartesian grid."""
    if not isinstance(sweep, Mapping) or not sweep:
        raise PhaseSweepError("sweep must be a non-empty mapping")
    if type(max_points) is not int or max_points < 1:
        raise PhaseSweepError("max_points must be a positive integer")
    axes: list[tuple[str, list[Any]]] = []
    total = 1
    for axis in sorted(sweep):
        if not isinstance(axis, str) or not axis.strip():
            raise PhaseSweepError("sweep axis names must be nonblank strings")
        rule = sweep[axis]
        if isinstance(rule, list):
            values = list(rule)
        elif type(rule) is int:
            values = [rule]
        elif isinstance(rule, Mapping) and set(rule) == {"first", "last", "step"}:
            first, last, step = rule["first"], rule["last"], rule["step"]
            if type(first) is not int or type(last) is not int or type(step) is not int or step <= 0 or first > last:
                raise PhaseSweepError(f"invalid inclusive range for sweep axis {axis!r}")
            values = list(range(first, last + 1, step))
        else:
            raise PhaseSweepError(f"unsupported sweep rule for axis {axis!r}")
        if not values or len(set(map(repr, values))) != len(values):
            raise PhaseSweepError(f"sweep axis {axis!r} must have non-empty distinct values")
        total *= len(values)
        if total > max_points:
            raise PhaseSweepError(f"sweep grid has more than max_points={max_points} points")
        axes.append((axis, values))
    names = [name for name, _ in axes]
    value_lists = [values for _, values in axes]
    return tuple(
        SweepPoint(tuple(zip(names, combination, strict=True)))
        for combination in itertools.product(*value_lists)
    )


def _first_numeric(params: Mapping[str, Any], names: Sequence[str]) -> tuple[str, Fraction] | None:
    for name in names:
        if name in params:
            try:
                return name, _fraction(params[name], field=name)
            except PhaseSweepError:
                continue
    return None


def derive_transport_inputs(params: Mapping[str, Any]) -> tuple[Fraction, Fraction]:
    """Derive dimensionless ``rho`` and ``cap`` for the scalar transport control.

    Explicit ``rho``/``cap`` axes take precedence. In OGU closure specs,
    ``closure_range``/``horizon`` and ``controls``/``horizon`` are used as a
    dimensionless calibration of disturbance radius and control authority.
    This is a plotting/transport control, not a theorem about the full model.
    """
    horizon = _first_numeric(params, ("horizon", "T"))
    rho_hit = _first_numeric(params, ("rho", "disturbance_radius", "disturbance"))
    rho_axis_explicit = rho_hit is not None
    if rho_hit is None:
        rho_hit = _first_numeric(params, ("closure_range", "closure", "closure_date"))
    cap_hit = _first_numeric(params, ("cap", "control_cap", "u_cap", "control", "controls"))
    if rho_hit is None or cap_hit is None:
        raise PhaseSweepError(
            "cannot derive scalar transport inputs; require rho/cap or closure/horizon plus controls"
        )
    rho_name, rho = rho_hit
    cap_name, cap = cap_hit
    if horizon is not None and horizon[1] > 0:
        if not rho_axis_explicit and rho_name in {"closure_range", "closure", "closure_date"}:
            rho /= horizon[1]
        if cap_name in {"control", "controls"} and cap > 1:
            cap /= horizon[1]
    if rho < 0 or cap < 0:
        raise PhaseSweepError("rho and cap must be nonnegative")
    return rho, cap


def _solve_numeric_transport(backend: str, rho: Fraction, cap: Fraction) -> float:
    """Solve the scalar transport LP through a numerical backend and fail closed."""
    c = [0.0, 1.0]
    a_ub = [[1.0, 0.0], [-1.0, -1.0]]
    b_ub = [float(cap), -float(rho)]
    bounds = [(0.0, None), (0.0, None)]
    if backend in {"scipy", "highs"}:
        try:
            from scipy.optimize import linprog
        except ImportError as exc:
            raise SweepBackendError(f"{backend} backend requested but scipy is not installed") from exc
        kwargs = {"method": "highs"} if backend == "highs" else {}
        result = linprog(c, A_ub=a_ub, b_ub=b_ub, bounds=bounds, **kwargs)
        if not getattr(result, "success", False):
            raise SweepBackendError(f"{backend} LP failed: {getattr(result, 'message', 'unknown')}")
        value = float(result.fun)
    elif backend == "cvxpy":
        try:
            import cvxpy as cp
        except ImportError as exc:
            raise SweepBackendError("cvxpy backend requested but cvxpy is not installed") from exc
        u = cp.Variable()
        e = cp.Variable()
        problem = cp.Problem(
            cp.Minimize(e),
            [u >= 0, e >= 0, u <= float(cap), u + e >= float(rho)],
        )
        value = float(problem.solve())
        if problem.status not in {cp.OPTIMAL, cp.OPTIMAL_INACCURATE} or not math.isfinite(value):
            raise SweepBackendError(f"cvxpy LP failed with status {problem.status!r}")
    else:
        raise SweepBackendError(f"unsupported numerical backend {backend!r}")
    if not math.isfinite(value):
        raise SweepBackendError(f"{backend} LP returned a non-finite objective")
    return value


def evaluate_transport_point_with_backend(
    params: Mapping[str, Any],
    *,
    backend: str,
    tolerance: Fraction | str | int,
    taxonomy: str = "exact_reformulation",
) -> CertifiedSweepRow:
    """Evaluate one point with scipy/cvxpy/HiGHS and bind it to a certified interval.

    The numerical objective is independently checked against the exact scalar
    clipping value. Emitted certificates use an explicit positive tolerance;
    zero-tolerance exact claims must use ``exact_lp``.
    """
    _require_backend(backend)
    rho, cap = derive_transport_inputs(params)
    tol = tolerance if isinstance(tolerance, Fraction) else Fraction(str(tolerance))
    if tol <= 0:
        raise SweepBackendError(f"numerical backend {backend!r} requires positive certificate tolerance")
    numerical = _solve_numeric_transport(backend, rho, cap)
    exact_upper = rho - min(rho, cap)
    if abs(numerical - float(exact_upper)) > float(tol) / 4.0:
        raise SweepBackendError(
            f"{backend} objective {numerical!r} disagrees with exact scalar control value {exact_upper}"
        )
    half = tol / 2
    cert = make_certificate(
        lower_bound=max(Fraction(0), exact_upper - half),
        upper_bound=exact_upper,
        policy_value=exact_upper,
        tolerance=tol,
        taxonomy=taxonomy,
        lower_method=f"{backend}_validated_interval",
        upper_method="clipping_policy_replay",
        solver_tolerance=tol,
    )
    verdict = verify_certificate(cert)
    if not verdict.valid:
        raise SweepBackendError("numerical certificate verification failed: " + ",".join(verdict.reasons))
    items = tuple((key, params[key]) for key in sorted(params))
    return CertifiedSweepRow(items, rho, cap, cert, 2, backend)


def evaluate_transport_point(
    params: Mapping[str, Any],
    *,
    tolerance: Fraction | str | int = Fraction(0),
    taxonomy: str = "exact_reformulation",
) -> CertifiedSweepRow:
    """Evaluate the exact scalar transport-control relaxation at one point.

    Model: disturbance magnitude ``rho``, control authority ``cap``. The exact
    endpoint relaxation minimizes ``e`` subject to ``0 <= u <= cap`` and
    ``u + e >= rho``. The clipping policy attains the same value, so the exact
    certificate is ``L = J(pi_hat) = U = max(0, rho-cap)``.
    """
    rho, cap = derive_transport_inputs(params)
    lp = solve_exact_lp([0, 1], A_ub=[[1, 0], [-1, -1]], b_ub=[cap, -rho])
    upper = rho - min(rho, cap)
    if lp.status != "optimal" or lp.objective != upper:
        raise PhaseSweepError("exact transport LP disagrees with the clipping-policy upper bound")
    cert = make_certificate(
        lower_bound=lp.objective,
        upper_bound=upper,
        policy_value=upper,
        tolerance=tolerance,
        taxonomy=taxonomy,
        lower_method="exact_lp",
        upper_method="clipping_policy_replay",
    )
    verdict = verify_certificate(cert)
    if not verdict.valid:
        raise PhaseSweepError("internal certificate verification failed: " + ",".join(verdict.reasons))
    items = tuple((key, params[key]) for key in sorted(params))
    return CertifiedSweepRow(
        parameters=items,
        rho=rho,
        cap=cap,
        certificate=cert,
        lp_rows=2,
        solver="exact_fraction_bland_simplex",
    )


def _require_backend(backend: str) -> None:
    if backend == EXACT_LP_BACKEND:
        return
    if backend not in OPTIONAL_BACKENDS:
        raise SweepBackendError(f"unsupported sweep backend {backend!r}")
    if backend == "scipy":
        try:
            import scipy  # noqa: F401
        except ImportError as exc:
            raise SweepBackendError("scipy backend requested but scipy is not installed") from exc
    elif backend == "cvxpy":
        try:
            import cvxpy  # noqa: F401
        except ImportError as exc:
            raise SweepBackendError("cvxpy backend requested but cvxpy is not installed") from exc
    elif backend == "highs":
        try:
            import scipy.optimize  # noqa: F401
        except ImportError as exc:
            raise SweepBackendError("HiGHS backend requested but scipy/HiGHS is not installed") from exc


def run_phase_sweep(
    spec_or_sweep: ProblemSpec | Mapping[str, Any] | str | Path,
    *,
    out_dir: str | Path | None = None,
    backend: str = EXACT_LP_BACKEND,
    max_points: int = DEFAULT_MAX_SWEEP_POINTS,
    compile_pdf: bool = False,
    taxonomy: str = "exact_reformulation",
) -> PhaseSweepResult:
    """Run a deterministic local sweep and validate every emitted certificate."""
    _require_backend(backend)
    if isinstance(spec_or_sweep, ProblemSpec):
        spec = spec_or_sweep
        sweep = spec.central_question.get("sweep")
    elif isinstance(spec_or_sweep, (str, Path)):
        spec = load_problem_spec(spec_or_sweep)
        sweep = spec.central_question.get("sweep")
    else:
        spec = None
        sweep = spec_or_sweep
    points = expand_sweep_grid(sweep, max_points=max_points)
    if backend == EXACT_LP_BACKEND:
        rows = tuple(
            evaluate_transport_point(point.as_dict(), taxonomy=taxonomy) for point in points
        )
    else:
        # Numerical certificates are approximate and therefore carry the same
        # explicit nonzero tolerance in both the tolerance and solver fields.
        rows = tuple(
            evaluate_transport_point_with_backend(point.as_dict(), backend=backend, tolerance=Fraction(1, 1000000), taxonomy=taxonomy)
            for point in points
        )

    csv_path = summary_path = tex_path = pdf_path = None
    if out_dir is not None:
        out = Path(out_dir)
        out.mkdir(parents=True, exist_ok=True)
        csv_path = out / "phase_map.csv"
        write_phase_csv(rows, csv_path)
        tex_path = out / "fig_phase_map.tex"
        render_pgfplots_tex(csv_path, tex_path, title="Certified scalar transport phase map")
        if compile_pdf:
            pdf_path = compile_pgfplots_tex(tex_path, out / "fig_phase_map.pdf")
        summary_path = out / "phase_summary.json"
        partial = PhaseSweepResult(rows, csv_path, summary_path, tex_path, pdf_path, backend)
        summary_path.write_text(
            json.dumps(partial.summary_dict(), indent=2, sort_keys=True) + "\n", encoding="utf-8"
        )
    return PhaseSweepResult(rows, csv_path, summary_path, tex_path, pdf_path, backend)


def write_phase_csv(rows: Sequence[CertifiedSweepRow], csv_path: str | Path) -> None:
    if not rows:
        raise PhaseSweepError("cannot write an empty phase map")
    records = [row.csv_record() for row in rows]
    fieldnames: list[str] = []
    for record in records:
        for key in record:
            if key not in fieldnames:
                fieldnames.append(key)
    path = Path(csv_path)
    path.parent.mkdir(parents=True, exist_ok=True)
    with path.open("w", newline="", encoding="utf-8") as handle:
        writer = csv.DictWriter(handle, fieldnames=fieldnames)
        writer.writeheader()
        writer.writerows(records)


def _latex_escape(text: str) -> str:
    replacements = {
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
    return "".join(replacements.get(ch, ch) for ch in text)


def _plot_float(value: str) -> float:
    try:
        return float(value)
    except (TypeError, ValueError):
        try:
            return float(Fraction(str(value)))
        except (ValueError, ZeroDivisionError) as exc:
            raise ValueError(f"not a numeric plotting value: {value!r}") from exc


def render_pgfplots_tex(
    csv_path: str | Path,
    out_tex: str | Path,
    title: str,
    *,
    x: str = "rho",
    y: str = "cap",
    meta: str = "cost_display",
    xlabel: str | None = None,
    ylabel: str | None = None,
) -> Path:
    """Render a self-contained TikZ/PGFPlots vector figure source from a CSV."""
    path = Path(csv_path)
    try:
        with path.open(newline="", encoding="utf-8") as handle:
            rows = list(csv.DictReader(handle))
    except (OSError, UnicodeError, csv.Error) as exc:
        raise PhaseSweepError(f"cannot read phase CSV: {path}") from exc
    if not rows:
        raise PhaseSweepError("cannot render an empty phase CSV")
    required = {x, y, meta}
    missing = sorted(required - set(rows[0]))
    if missing:
        raise PhaseSweepError(f"phase CSV missing plotting columns: {','.join(missing)}")
    points: list[tuple[str, str, str]] = []
    for index, row in enumerate(rows):
        try:
            xv = _plot_float(row[x])
            yv = _plot_float(row[y])
            mv = _plot_float(row[meta])
        except (TypeError, ValueError) as exc:
            raise PhaseSweepError(f"non-numeric plotting value in CSV row {index + 2}") from exc
        if not all(math.isfinite(v) for v in (xv, yv, mv)):
            raise PhaseSweepError(f"non-finite plotting value in CSV row {index + 2}")
        points.append((format(xv, ".17g"), format(yv, ".17g"), format(mv, ".17g")))

    table_lines = [f"{x} {y} {meta}\\\\"]
    table_lines.extend(f"{xv} {yv} {mv}\\\\" for xv, yv, mv in points)
    tex = "\n".join(
        [
            r"\documentclass[tikz]{standalone}",
            r"\usepackage{pgfplots}",
            r"\pgfplotsset{compat=1.18}",
            r"\begin{document}",
            r"\begin{tikzpicture}",
            r"\begin{axis}[",
            f"  title={{{_latex_escape(title)}}},",
            f"  xlabel={{{_latex_escape(xlabel or x)}}},",
            f"  ylabel={{{_latex_escape(ylabel or y)}}},",
            "  colorbar,",
            "  colorbar style={ylabel={certified cost}},",
            "  grid=major,",
            "]",
            r"\addplot[scatter,only marks,scatter src=explicit] table[",
            "  row sep=\\\\,",
            f"  x={x},",
            f"  y={y},",
            f"  meta={meta}",
            "] {%",
            *table_lines,
            "};",
            r"\end{axis}",
            r"\end{tikzpicture}",
            r"\end{document}",
            "",
        ]
    )
    out = Path(out_tex)
    out.parent.mkdir(parents=True, exist_ok=True)
    out.write_text(tex, encoding="utf-8")
    return out


def compile_pgfplots_tex(tex_path: str | Path, out_pdf: str | Path | None = None, *, timeout_sec: float = 60.0) -> Path:
    """Compile a PGFPlots source with pdflatex in offline no-shell-escape mode."""
    tex = Path(tex_path).resolve()
    if not tex.is_file():
        raise PhaseSweepError(f"missing PGFPlots source: {tex.name}")
    if not math.isfinite(timeout_sec) or timeout_sec <= 0:
        raise PhaseSweepError("pdflatex timeout must be finite and positive")
    env = dict(os.environ)
    env.setdefault("SOURCE_DATE_EPOCH", "1700000000")
    proc = subprocess.run(
        [
            "pdflatex",
            "-no-shell-escape",
            "-interaction=nonstopmode",
            "-halt-on-error",
            tex.name,
        ],
        cwd=tex.parent,
        capture_output=True,
        text=True,
        env=env,
        timeout=timeout_sec,
        check=False,
    )
    produced = tex.with_suffix(".pdf")
    if proc.returncode != 0 or not produced.is_file():
        log = tex.with_suffix(".log")
        detail = ""
        if log.is_file():
            lines = log.read_text(encoding="utf-8", errors="replace").splitlines()
            detail = "\n".join(lines[-12:])
        raise PhaseSweepError("pdflatex_failed: " + (detail or proc.stderr[-500:]))
    if out_pdf is not None and Path(out_pdf).resolve() != produced:
        target = Path(out_pdf)
        target.write_bytes(produced.read_bytes())
        return target
    return produced


def delegate_phase_sweep_to_colab(
    script_path: str | Path,
    *,
    out_dir: str | Path,
    max_cu: float,
    timeout_sec: float,
    accelerator: str = "CPU",
    live: bool = False,
    uploads: Sequence[str] = (),
    artifacts: Sequence[str] = ("/content/phase_map.csv",),
    script_args: Sequence[str] = (),
    repo_root: str | Path | None = None,
    subprocess_runner: Any = None,
) -> Any:
    """Delegate a sweep script to the hardened Colab runner.

    This function deliberately does not reimplement lifecycle logic: budget
    validation, finite timeouts, artifact hashes and guaranteed teardown live in
    ``research.remote.colab_runner.execute_remote_run``.
    """
    from research.remote.colab_runner import RemoteRunConfig, execute_remote_run

    root = Path(repo_root).resolve() if repo_root is not None else Path(__file__).resolve().parents[1]
    config = RemoteRunConfig(
        script=Path(script_path),
        accelerator=accelerator,
        timeout_sec=timeout_sec,
        max_cu=max_cu,
        keep_session=False,
        uploads=tuple(uploads),
        artifacts=tuple(artifacts),
        out_dir=Path(out_dir),
        script_args=tuple(script_args),
        live=live,
        repo_root=root,
    )
    kwargs = {}
    if subprocess_runner is not None:
        kwargs["subprocess_runner"] = subprocess_runner
    return execute_remote_run(config, **kwargs)


run_remote_phase_sweep = delegate_phase_sweep_to_colab


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(description="Stage 1 certified phase sweep (offline exact LP by default).")
    parser.add_argument("--spec", required=True, help="Problem spec YAML containing central_question.sweep.")
    parser.add_argument("--out", required=True, help="Output directory for phase_map.csv/json and figure source.")
    parser.add_argument("--backend", default=EXACT_LP_BACKEND, choices=sorted(SUPPORTED_BACKENDS))
    parser.add_argument("--max-points", type=int, default=DEFAULT_MAX_SWEEP_POINTS)
    parser.add_argument("--compile-pdf", action="store_true")
    return parser


def main(argv: list[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    try:
        result = run_phase_sweep(
            args.spec,
            out_dir=args.out,
            backend=args.backend,
            max_points=args.max_points,
            compile_pdf=args.compile_pdf,
        )
    except (PhaseSweepError, ValueError, OSError, subprocess.TimeoutExpired) as exc:
        print(f"PHASE SWEEP ERROR: {exc}", file=sys.stderr)
        return 2
    print(json.dumps(result.summary_dict(), indent=2, sort_keys=True))
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
