"""Replay the trusted witness registry, without giving historical checkers a writable corpus."""

import argparse
import hashlib
import json
import os
import shutil
import subprocess
import sys
import tempfile
from pathlib import Path

from domains.ogu_aro import OguAroDomainAdapter
from verification.falsifiers import battery_t1_t7


def replay(check, root, scratch, *, use_fixture_tmp=False):
    root = Path(root).resolve()
    scratch = Path(scratch)
    adapter = OguAroDomainAdapter(root)
    if "module" in check:
        cases = {
            f.__name__: f
            for f in (
                battery_t1_t7.run_t2,
                battery_t1_t7.run_t3,
                battery_t1_t7.run_t4,
                battery_t1_t7.run_t5,
            )
        }
        if check["module"] != battery_t1_t7.__name__ or check["function"] not in cases:
            raise ValueError("unknown_battery_checker")
        case = cases[check["function"]]()
        if not case.passed or case.observed_verdict != "not_exact":
            raise ValueError(f"witness_not_reproduced: {case.case_id}")
        return case.to_dict()

    checks_root = root / "research/counterexamples"
    try:
        script = adapter._input(check["script"]).resolve(strict=True)
    except (OSError, ValueError) as error:
        raise ValueError("invalid_witness_checker") from error
    if script != root / check["script"] or not script.is_relative_to(root):
        raise ValueError("invalid_witness_checker")
    rel = script.relative_to(checks_root)
    if len(rel.parts) != 3 or rel.parts[1] != "checks" or rel.suffix != ".py":
        raise ValueError("invalid_witness_checker")
    args = []
    for arg in check["args"]:
        try:
            resolved_arg = adapter._input(arg).resolve(strict=True)
        except (OSError, ValueError) as error:
            raise ValueError("invalid_witness_input") from error
        if resolved_arg != root / arg or not resolved_arg.is_relative_to(root):
            raise ValueError("invalid_witness_input")
        args.append(resolved_arg)
    if any(p.parent != script.parent or p.suffix != ".json" for p in args):
        raise ValueError("invalid_witness_input")
    if any(p.is_symlink() for p in script.parent.rglob("*")):
        raise ValueError("unsafe_witness_fixture_symlink")
    # One historical checker also materializes results.json next to its inputs.
    dst = scratch / script.parent.relative_to(root)
    shutil.copytree(script.parent, dst, dirs_exist_ok=True)
    mode = ["-O"] if sys.flags.optimize else []
    python = sys.executable
    if not Path(python).is_absolute():
        python = str(Path(python).absolute())
    output = subprocess.check_output(
        [python, "-B", *mode, dst / script.name, *(dst / p.name for p in args)],
        cwd=scratch,
        env={
            "PYTHONPATH": str(root),
            "PYTHONHASHSEED": "0",
            "PATH": os.defpath,
            "LC_ALL": "C.UTF-8",
            # Direct callers retain the historical hermetic environment. The
            # CLI owns a private directory and can route nested temporary IO there.
            **({"TMPDIR": str(scratch.resolve())} if use_fixture_tmp else {}),
        },
        timeout=180,
    )
    return json.loads(output)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("witness", nargs="?", help="Exact registry ID; default: replay all.")
    args = parser.parse_args()
    adapter = OguAroDomainAdapter()
    witnesses = adapter.list_graveyard_witnesses()
    selected = [w for w in witnesses if args.witness is None or w["id"] == args.witness]
    if not selected:
        parser.error("unknown_witness")
    with tempfile.TemporaryDirectory() as scratch:
        for witness in selected:
            results = [replay(c, adapter.root, Path(scratch), use_fixture_tmp=True)
                       for c in witness["checks"]]
            if not results or not all(isinstance(r, dict) and r for r in results):
                raise ValueError(f"empty_witness_result: {witness['id']}")
            evidence = json.dumps(results, sort_keys=True).encode()
            print(witness["id"], hashlib.sha256(evidence).hexdigest())


if __name__ == "__main__":
    main()
