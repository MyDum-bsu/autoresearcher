import argparse
import json
from fractions import Fraction

parser = argparse.ArgumentParser()
parser.add_argument("--mode", required=True)
parser.add_argument("--challenge-nonce", required=True)
args = parser.parse_args()
seed = int(args.challenge_nonce, 16)
points = []
witnesses = []
for i in range(10):
    x = Fraction(seed + i, 3)
    lhs = (x + 1) ** 2
    rhs = x**2 + 2*x + 1
    if args.mode == "self-test-refute":
        rhs += 1
    residual = lhs - rhs
    points.append(dict(id=str(i), lhs_num=lhs.numerator, lhs_den=lhs.denominator,
                       rhs_num=rhs.numerator, rhs_den=rhs.denominator,
                       residual_num=residual.numerator, residual_den=residual.denominator))
    if residual:
        witnesses.append(dict(x=str(x), gap=str(residual)))
print(json.dumps(dict(challenge_nonce=args.challenge_nonce, survived=not witnesses,
                      counterexamples_found=len(witnesses), witnesses=witnesses,
                      exact_arithmetic=True, checked_points=len(points), sample_points=points),
                 sort_keys=__debug__, indent=1 if __debug__ else None))
