# Darkfactory stage profiles

[profiles.json](profiles.json) is a portable policy fragment, not an installed
fleet configuration. Its [schema](profiles.schema.json) describes eight named
`check_profile` choices. The recipes use Darkfactory's native `checks` array:
pinned image digest, relative `cwd`, bounded `timeoutMs`, and literal `argv`.

| Profile | Work admitted | Evidence to inspect after L1 |
|---|---|---|
| `lit-cartography` | Map a question to primary sources | Page, digest, nearest result and unverified gap |
| `phase-sweep` | Explore a nonempty grid locally or plan a Colab sweep | Raw rows, cost, residuals and regime boundaries |
| `falsify-gate` | Replay the Graveyard, then challenge competing hypotheses | Parity receipt, smallest witness, immutable parent |
| `proof-gate` | Admit general surviving claims to the frozen kernel | Kernel axiom inventory, signed controls and semantic comparison |
| `adversarial-referee` | Review a candidate independently | Two role reports and a page-by-page visual audit |
| `dossier-synthesis` | Assemble the six deliverables | Compiled paper, complete anchors, exports and spawn specs |
| `ar-v3-math` | Check the domain pack and existing mathematics | Domain contract and regression gates |
| `ar-v3-cleanup` | Check preservation across a public cleanup | Math regressions and exact-snapshot public hygiene |

**Operator binding.** Review and pin the fragment **outside** the candidate;
copy the selected `branch`, `l1Profile`, `allowTestDeletion` and `checks` into
the trusted policy's `profiles` under that exact name. Bind `skills` to the
[worker instructions](../.agents/skills/) and supply the named rubric files
to the independent reviewer. Do not load policy authority from a submission.
Darkfactory runs each recipe against the same read-only candidate, with no
network. Unknown profile, image mismatch, empty evidence or nonzero exit:
stop. The pinned Python image checks proof sources, **not the Lean kernel**.
For `proof-gate` the Formalist must also obtain `required_kernel_receipt`
from the offline Lean environment with hydrated dependencies on the same SHA.
Absent G3 evidence blocks review; L1 alone is never scientific acceptance.
Locally `make verify-public-hygiene` scans the staged Git index. Darkfactory
exports an exact SHA without `.git`; `check_snapshot_hygiene` applies the
same blob judge to the exported tree instead.

**Cost boundary.** All L1 recipes spend zero. Outside L1, cloud is disabled
unless the operator reserves both the spec allowance and remaining aggregate
EUR 3/day across jobs. CU are not EUR; unknown rate, reservation or balance
means local-only, never an implicit live retry.

**Reviewer index:** [Formalist](review-rubrics/formalist.md) checks meaning and
the kernel; [SIAM Editor](review-rubrics/siam-editor.md) checks claim class,
bounds and novelty; [Falsify-First](review-rubrics/falsify-first.md) checks
witnesses and parity; [Public hygiene](review-rubrics/public-hygiene.md)
checks release boundaries. Run `pytest -q domains` from the repository root
to check the pack without a board, credentials or omitted third-party PDFs.

Validate every shipped problem specification and its corpus pins without a
service:

```sh
python3 -B -m domains.ogu_aro
```

The command reports the validated IDs and number of checked anchors. Anchor
metadata is evidence identity: digest pins and declared physical page numbers.
The pinned public A4 PDF is present in the snapshot, so the adapter counts its
real pages; for an omitted third-party PDF it uses the pinned omission receipt.
Neither check means a reviewer has scientifically read those pages; the
reviewed-page claims remain a separate literature/review responsibility.

The operator's `python-node` image must be preprovisioned with Make/Git,
pytest, PyYAML, pypdf and SymPy. L1 checks must not fetch packages, sources or
other external inputs.
