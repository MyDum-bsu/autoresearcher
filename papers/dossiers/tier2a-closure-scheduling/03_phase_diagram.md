# Paper 2 measured regimes: scheduling work and retained memory

## Data, axes, and date conventions

The frozen sweep data are [phase_map.csv](papers/dossiers/tier2a-closure-scheduling/phase_map.csv) (SHA-256 `4320c01fe43f082dfba68374b5327f09bdf59c58e1f6827668ff01b0c0328111`) and [memory_tradeoff.csv](papers/dossiers/tier2a-closure-scheduling/memory_tradeoff.csv) (SHA-256 `68f11e7709aee17403cb77138eded88a93b01a820b61f47a92650952397be056`). The identical manuscript copies are [papers/tier2a-closure-scheduling/phase_map.csv](papers/tier2a-closure-scheduling/phase_map.csv) and [papers/tier2a-closure-scheduling/memory_tradeoff.csv](papers/tier2a-closure-scheduling/memory_tradeoff.csv). The vector rendering is [fig_phase_map.pdf](papers/dossiers/tier2a-closure-scheduling/fig_phase_map.pdf), generated from the static source [fig_phase_map.tex](papers/dossiers/tier2a-closure-scheduling/fig_phase_map.tex).

In the impulse-register sweep there are `T` eligible impulse slots indexed `0,...,T-1`. This is the convention in the scheduling CSV columns `chosen_dates`, `uniform_dates`, and `greedy_dates`. The three terminal lattice controls are separate LTI plants whose only interior eligible dates are `1,2`; they are not additional runs of the register search. Consequently their search, schedule, residual, and counter columns are intentionally blank: no branch-and-bound search was run on those controls.

Figure panel A plots the signed pair defect `V_i+V_j-V_empty-V_ij` on a horizontal zero-centered axis. Panel B plots horizon `T` against exact counts at pathwise budget `r=2`: the binomial number of complete schedules and the numbers of branch-and-bound prefixes for the additive (`decoupled`) and shared-peak (`shift_bottleneck`) registers. Panel C plots retained bits against excess terminal loss over the full-history disturbance floor `d`; its logarithmic axis has base 2 and uses rows with `dyadic_boundary=1`.

The original long table [domains/ogu_aro/program_a/phase.csv](domains/ogu_aro/program_a/phase.csv) remains the source for the full `dual_cover` column, including the exact prefix witnesses represented as binary strings and row-mixture weights. The frozen dossier CSV is the presentation table and intentionally omits that long column.

## Exact reproduction

From the repository root, regenerate both measured tables in a disposable directory and compare bytes:

```sh
out=$(mktemp -d)
python3 -B -m domains.ogu_aro.program_a.paper2_sweep "$out"
cmp "$out/phase_map.csv" papers/dossiers/tier2a-closure-scheduling/phase_map.csv
cmp "$out/memory_tradeoff.csv" papers/dossiers/tier2a-closure-scheduling/memory_tradeoff.csv
```

The figure source is static and does not read the CSV at compile time. Its coordinate lists were generated once from the frozen CSVs above; comments in [fig_phase_map.tex](papers/dossiers/tier2a-closure-scheduling/fig_phase_map.tex) record the exact row and column selections.

## Measured scheduling regimes

At `T=10,r=2`, the shared-peak register has the exact fixed and adaptive optimum `[9/100,9/100]`. The certified fixed baselines are worse: greedy costs `421/400` and uniform costs `17/16`. The search visits 19 prefixes and evaluates 10 distinct candidates, compared with 45 exhaustive size-two schedules. In the additive register the exact certificate visits one prefix and evaluates one candidate against the same 45 complete schedules.

The counters are exact structural counts, not elapsed time. In particular, for the shared-peak register at `T=10,r=1`, the search visits 19 prefixes although there are only 10 exhaustive size-one schedules; it saves zero policy evaluations in that case. A smaller prefix count at one budget is therefore not a general speedup or complexity claim.

## Measured memory thresholds

[memory_tradeoff.csv](papers/dossiers/tier2a-closure-scheduling/memory_tradeoff.csv) contains 40 rows for `a=1`, terminal disturbance radius `d=1/5`, horizons `T=1,3,5,10`, dyadic boundaries generated from bit counts `b=0,...,8`, and the additional tolerance `epsilon=1/20` for each horizon. Every row has matching lower and upper bounds after subtracting the unavoidable `d`, so the tabulated excess loss is exact for this family.

At `T=10` and `epsilon=1/20`, eight bits give excess loss `5/128`, while seven bits give `5/64`; hence seven bits cannot meet the tolerance and eight bits are minimal in this family. The bit count measures the retained finite alphabet size, not processor time.

## Checkers and implementations

- Exact scheduler, branch-cover replay, and adaptive sign-tree replay: [domains/ogu_aro/program_a/certified_scheduler.py](domains/ogu_aro/program_a/certified_scheduler.py)
- Matched memory packing/covering certificates: [domains/ogu_aro/program_a/memory_tradeoff.py](domains/ogu_aro/program_a/memory_tradeoff.py)
- Frozen CSV writer: [domains/ogu_aro/program_a/paper2_sweep.py](domains/ogu_aro/program_a/paper2_sweep.py)
- Supplementary sharpness controls: [domains/ogu_aro/program_a/sharpness.py](domains/ogu_aro/program_a/sharpness.py)
- Exact rational LP oracle used by the scheduler duals: [verification/oracles/exact_lp.py](verification/oracles/exact_lp.py)

These are deterministic local checkers. Their successful execution is not independent scientific review or human attestation.
