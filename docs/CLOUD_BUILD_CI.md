# Google Cloud Build CI Setup

`MyDum-bsu/autoresearcher` runs continuous integration on **Google Cloud Build** via the root [`cloudbuild.yaml`](../cloudbuild.yaml) configuration instead of GitHub Actions.

## Pipeline Overview

- **Worker tier:** Default Cloud Build worker pool (`options.machineType` intentionally omitted to stay on Google Cloud Build's Always Free tier) with `options.logging: CLOUD_LOGGING_ONLY` and `timeout: "2700s"`.
- **Step 1 (`python-verify`, `python:3.12-slim-bookworm`):** Installs `git`, `make`, `pyyaml`, `sympy`, `pypdf`, `pytest`, `numpy`, and `scipy`, then runs:
  - `make verify-public-hygiene` (`-B` and `-B -O`),
  - read-only `git archive HEAD` execution of `make verify-m0 verify-counterexamples`,
  - `make verify-corpus verify-transfer verify-falsifiers verify-lean verify-literature verify-discovery verify-remote verify-run02 verify-learn`,
  - `verification/gates/verify_guides.py --no-style` (and `--self-test`, `-B` and `-B -O`),
  - pure-Python `pytest` across `engine` and `domains` (`-B` and `-B -O`, deferring only `test_ogu_live_controls_and_lean_receipt` to `lean-verify`).
- **Step 2 (`lean-verify`, `python:3.12-slim-bookworm`):** Installs `elan` with the exact pinned toolchain from [`verification/lean/lean-toolchain`](../verification/lean/lean-toolchain), hydrates Mathlib oleans (`lake exe cache get || true`), builds `AroProofs.Inventory`, `BridgeFormalV2.Model`, and `BridgeFormalV2.Goals` with `LEAN_NUM_THREADS=1`, and runs:
  - `LEAN_NUM_THREADS=1 make verify-lean verify-lean-compile verify-atlas verify-claim`,
  - `engine/tests/test_v4_plugins.py -k test_ogu_live_controls_and_lean_receipt` (`scripts/verify_lean_axioms.sh` 55/55 OPR-02 check) under `-B` and `-B -O`.

## Attaching a GitHub Trigger

After connecting the Google Cloud Build GitHub App to `MyDum-bsu/autoresearcher` in your GCP project (`<GCP_PROJECT_ID>`), create push and pull-request triggers pointing at `cloudbuild.yaml`:

```sh
# Push trigger on main
gcloud builds triggers create github \
  --project="<GCP_PROJECT_ID>" \
  --name="autoresearcher-main-ci" \
  --repo-owner="MyDum-bsu" \
  --repo-name="autoresearcher" \
  --branch-pattern="^main$" \
  --build-config="cloudbuild.yaml"

# Pull-request trigger targeting main (requires owner comment/approval for external PRs)
gcloud builds triggers create github \
  --project="<GCP_PROJECT_ID>" \
  --name="autoresearcher-pr-ci" \
  --repo-owner="MyDum-bsu" \
  --repo-name="autoresearcher" \
  --pull-request-pattern="^main$" \
  --comment-control="COMMENTS_ENABLED" \
  --build-config="cloudbuild.yaml"
```

## Manual One-Off Build

To run the pipeline manually from a clean Git checkout:

```sh
gcloud builds submit \
  --project="<GCP_PROJECT_ID>" \
  --config="cloudbuild.yaml" \
  .
```
