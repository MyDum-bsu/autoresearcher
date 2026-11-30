"""Two histories, one erased observation, two opposing terminal rows."""

import json
import sys
from fractions import Fraction as F
from pathlib import Path

ROOT = Path(__file__).resolve().parents[4]
if str(ROOT) not in sys.path:
    sys.path.insert(0, str(ROOT))

from verification.oracles.exact_lp import solve_exact_lp  # noqa: E402


def check():
    # y[0]=theta, y[1]=0; h[1]=theta. No control before the merge.
    targets = (F(-1), F(1))
    observations = [(theta, 0) for theta in targets]
    if len(set(observations)) != 2 or len({y[-1] for y in observations}) != 1:
        raise ArithmeticError("not an indistinguishable pair")
    # A common u in [-1,1] must satisfy both signs of theta-u <= eta
    # in absolute value. For each target the entire terminal row is replayed.
    rows, rhs = [[1, 0], [-1, 0]], [1, 1]
    for theta in targets:
        rows.extend(([1, -1], [-1, -1]))
        rhs.extend((theta, -theta))
    lp = solve_exact_lp([0, 1], A_ub=rows, b_ub=rhs, free_vars=[0])
    if lp.status != "optimal" or lp.x is None:
        raise ArithmeticError("merged epigraph LP failed")
    u, eta = lp.x
    lower = (max(targets) - min(targets)) / 2
    upper = max(abs(theta-u) for theta in targets)
    history = max(abs(theta-y[0]) for theta, y in zip(targets, observations))
    if not (abs(u) <= 1 and lp.objective == eta == lower == upper == 1 and history == 0):
        raise ArithmeticError("persistent-sign separation not reproduced")
    return {"theta": ["-1", "1"], "last_observation": "0", "common_action": str(u),
            "current_only": [str(lower), str(upper)], "history": ["0", str(history)],
            "gap": str(lower-history), "bits_for_zero_loss": 1}


if __name__ == "__main__":
    print(json.dumps(check(), sort_keys=True))
