"""Offline regression tests for Stage 1 phase sweeps."""

import csv
import json
from fractions import Fraction
from pathlib import Path

import pytest

from engine.certificates import VALID_LOWER_METHODS, verify_certificate
from engine.phase_sweep import (
    PhaseSweepError,
    evaluate_transport_point,
    evaluate_transport_point_with_backend,
    expand_sweep_grid,
    delegate_phase_sweep_to_colab,
    render_pgfplots_tex,
    run_phase_sweep,
)


def test_exact_rational_sweep_certificate_is_two_sided_and_valid():
    row = evaluate_transport_point({"rho": 3, "cap": 1})
    assert row.rho == Fraction(3)
    assert row.cap == Fraction(1)
    assert row.certificate.lower_bound == Fraction(2)
    assert row.certificate.policy_value == Fraction(2)
    assert row.certificate.upper_bound == Fraction(2)
    assert verify_certificate(row.certificate).valid


def test_expand_grid_inclusive_range_deterministic():
    points = expand_sweep_grid({"rho": {"first": 1, "last": 2, "step": 1}, "cap": [0, 1]})
    assert len(points) == 4
    assert points[0].as_dict() == {"cap": 0, "rho": 1}  # sorted axes
    with pytest.raises(PhaseSweepError):
        expand_sweep_grid({"rho": [1, 2]}, max_points=1)


def test_csv_summary_and_self_contained_pgfplots_tex(tmp_path):
    result = run_phase_sweep({"rho": [1, 2], "cap": [0, 1]}, out_dir=tmp_path)
    assert result.csv_path and result.tex_path and result.summary_path
    rows = list(csv.DictReader(result.csv_path.open()))
    assert len(rows) == 4
    assert {"rho", "cap", "L", "U", "policy_value", "residual", "lp_rows"} <= set(rows[0])
    nonzero = [r for r in rows if r["rho"] == "2" and r["cap"] == "1"]
    assert nonzero and nonzero[0]["L"] == nonzero[0]["U"] == "1"
    tex = result.tex_path.read_text()
    assert "\\documentclass[tikz]{standalone}" in tex
    assert "\\usepackage{pgfplots}" in tex
    assert "matplotlib" not in tex
    assert "rho cap cost_display" in tex
    summary = json.loads(result.summary_path.read_text())
    assert summary["point_count"] == summary["verified_certificates"] == 4


def test_render_pgfplots_rejects_missing_or_nonnumeric_columns(tmp_path):
    bad = tmp_path / "bad.csv"
    bad.write_text("rho,cap,cost_display\nx,1,2\n", encoding="utf-8")
    with pytest.raises(PhaseSweepError):
        render_pgfplots_tex(bad, tmp_path / "bad.tex", "bad")


def test_colab_dry_run_delegation_uses_colab_runner_contract(monkeypatch, tmp_path):
    script = tmp_path / "sweep.py"
    script.write_text("print('ok')\n", encoding="utf-8")
    captured = {}

    def fake_execute(config, **kwargs):
        captured["config"] = config
        captured["kwargs"] = kwargs
        return {"mode": "dry_run", "max_cu": config.max_cu, "timeout": config.timeout_sec}

    monkeypatch.setattr("research.remote.colab_runner.execute_remote_run", fake_execute)
    report = delegate_phase_sweep_to_colab(
        script,
        out_dir=tmp_path / "remote",
        max_cu=0.25,
        timeout_sec=120,
        live=False,
    )
    cfg = captured["config"]
    assert report["mode"] == "dry_run"
    assert cfg.max_cu == 0.25
    assert cfg.timeout_sec == 120
    assert cfg.keep_session is False
    assert cfg.live is False
    assert "/content/phase_map.csv" in cfg.artifacts


def test_numerical_backend_certificate_uses_valid_certified_relaxation_method(monkeypatch):
    import sys
    import types

    scipy = types.ModuleType("scipy")
    optimize = types.ModuleType("scipy.optimize")

    def fake_linprog(c, A_ub=None, b_ub=None, bounds=None, **kwargs):
        if c != [0.0, 1.0]:
            raise AssertionError("unexpected LP cost vector")
        return types.SimpleNamespace(success=True, fun=2.0, message="ok")

    optimize.linprog = fake_linprog
    scipy.optimize = optimize
    monkeypatch.setitem(sys.modules, "scipy", scipy)
    monkeypatch.setitem(sys.modules, "scipy.optimize", optimize)

    for backend in ("scipy", "highs"):
        row = evaluate_transport_point_with_backend(
            {"rho": 3, "cap": 1},
            backend=backend,
            tolerance=Fraction(1, 1000000),
        )
        assert row.certificate.lower_method == "certified_relaxation"
        assert row.certificate.lower_method in VALID_LOWER_METHODS
        verdict = verify_certificate(row.certificate)
        assert verdict.valid, verdict.reasons
        assert row.certificate.upper_bound == Fraction(2)
        assert row.certificate.policy_value == Fraction(2)

    cvxpy = types.ModuleType("cvxpy")

    class Expr:
        def __ge__(self, other):
            return (">=", self, other)

        def __le__(self, other):
            return ("<=", self, other)

        def __add__(self, other):
            return self

    class Problem:
        def __init__(self, objective, constraints):
            self.status = cvxpy.OPTIMAL

        def solve(self):
            return 2.0

    cvxpy.Variable = Expr
    cvxpy.Minimize = lambda expr: expr
    cvxpy.Problem = Problem
    cvxpy.OPTIMAL = "optimal"
    cvxpy.OPTIMAL_INACCURATE = "optimal_inaccurate"
    monkeypatch.setitem(sys.modules, "cvxpy", cvxpy)
    row = evaluate_transport_point_with_backend(
        {"rho": 3, "cap": 1},
        backend="cvxpy",
        tolerance=Fraction(1, 1000000),
    )
    assert row.certificate.lower_method == "certified_relaxation"
    assert verify_certificate(row.certificate).valid
