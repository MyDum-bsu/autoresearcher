"""Optional timed replay of the supply LPs. Write CSV to stdout, environment to stderr."""
import csv
import os
from pathlib import Path
import platform
from statistics import median
import sys

# Pin only this process. Do not change machine or solver settings globally.
for key in ("OMP_NUM_THREADS", "OPENBLAS_NUM_THREADS", "MKL_NUM_THREADS"):
    os.environ[key] = "1"
if hasattr(os, "sched_setaffinity"):
    os.sched_setaffinity(0, {min(os.sched_getaffinity(0))})

from check_experiments import SCALE_DIMS, check_scale
from program_b.scale_benchmark_d20_200 import benchmark
import numpy
import scipy
from scipy.optimize._highspy._core import HIGHS_VERSION_MAJOR, HIGHS_VERSION_MINOR, HIGHS_VERSION_PATCH


def main():
    print(platform.system(), platform.machine(), "Python", platform.python_version(),
          "NumPy", numpy.__version__, "SciPy", scipy.__version__,
          "HiGHS", f"{HIGHS_VERSION_MAJOR}.{HIGHS_VERSION_MINOR}.{HIGHS_VERSION_PATCH}",
          file=sys.stderr)
    if Path("/proc/cpuinfo").exists():
        print(next((s for s in Path("/proc/cpuinfo").read_text().splitlines()
                    if s.startswith("model name")), "Unspecified CPU"), file=sys.stderr)
    exact = check_scale()
    writer = csv.writer(sys.stdout, lineterminator="\n")
    writer.writerow(["d", "T", "policy", "nit", "solve_ms", "build_solve_ms", "value"])
    for d in SCALE_DIMS:
        for T in (10, 20, 30):
            benchmark(d, T)  # untimed warmup, same instance and four programs
            runs = [benchmark(d, T)["methods"] for _ in range(3)]
            for kind in ("static", "lag_adr", "adr", "lifted_adr"):
                value = exact[d, T, kind]
                records = [r[kind] for r in runs]
                if any(r["L"] != str(value) or r["U"] != str(value) or
                       r["lp"]["status"] != 0 for r in records):
                    raise ArithmeticError(f"Benchmark mismatch {d}, {T}, {kind}")
                times = [median(r["lp"][field] for r in records)*1000
                         for field in ("linprog_seconds", "build_and_solve_seconds")]
                writer.writerow([d, T, kind, median(r["lp"]["nit"] for r in records),
                                 *(f"{t:.3f}" for t in times), value])
            sys.stdout.flush()


if __name__ == "__main__":
    main()
