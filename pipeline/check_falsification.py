"""Require identical witness and battery evidence with and without Python assertions."""

import json
import subprocess
import sys
from pathlib import Path

_BATTERY_CODE = (
    "import json; from domains.ogu_aro import OguAroDomainAdapter as A; "
    "print(json.dumps(A().run_falsifier_battery(), sort_keys=True))"
)


def main():
    root = Path(__file__).resolve().parents[1]
    commands = (
        (
            "domains.ogu_aro.graveyard_witnesses.replay",
            ["-m", "domains.ogu_aro.graveyard_witnesses.replay"],
        ),
        ("domains.ogu_aro.run_falsifier_battery", ["-c", _BATTERY_CODE]),
    )
    for label, invocation in commands:
        normal, optimized = (
            subprocess.check_output([sys.executable, "-B", *flags, *invocation], cwd=root)
            for flags in ([], ["-O"])
        )
        if not normal.strip() or normal != optimized:
            sys.exit(f"missing_or_different_evidence: {label}")
        if invocation[0] == "-c":
            cases = json.loads(normal)
            if [case["case_id"] for case in cases] != [f"T{i}" for i in range(1, 8)] or not all(
                case["passed"] is True for case in cases
            ):
                sys.exit("incomplete_battery")
        print(f"{label}: -B and -B -O byte-identical")


if __name__ == "__main__":
    main()
