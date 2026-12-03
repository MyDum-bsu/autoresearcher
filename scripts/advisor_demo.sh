#!/usr/bin/env bash
# Live, local replay (requires the existing Mathlib cache and Python test deps).
advisor_demo() (
    set -euo pipefail
    export TMPDIR="$HOME/.local/state/autoresearcher/tmp"
    export TMP="$TMPDIR" TEMP="$TMPDIR" PYTHONDONTWRITEBYTECODE=1
    mkdir -p -- "$TMPDIR"
    scratch=$(mktemp -d "$TMPDIR/advisor-demo.XXXXXXXX")
    trap 'rm -rf -- "$scratch"' EXIT
    cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
    if [[ -x .venv/bin/python ]]; then py=$PWD/.venv/bin/python; else py=python3; fi

    echo '[1/4] Graveyard: replay registered witnesses; T1–T7: exact falsifiers'
    "$py" -B -m domains.ogu_aro.graveyard_witnesses.replay
    # Live slice of make verify-falsifiers: run the battery itself in both modes.
    "$py" -B -m verification.falsifiers.battery_t1_t7 | tee "$scratch/normal"
    "$py" -B -O -m verification.falsifiers.battery_t1_t7 >"$scratch/optimized"
    cmp "$scratch/normal" "$scratch/optimized"
    grep -Fxq 'FALSIFICATION BATTERY T1-T7: 7/7 OK' "$scratch/normal"

    echo '[2/4] Lean: build the envelope, scalar P6 and inventory; audit named theorems'
    source scripts/verify_lean_axioms.sh
    verify_lean_axioms

    echo '[3/4] Rational oracle checks, including the refuted dense lower bound'
    PYTEST_DISABLE_PLUGIN_AUTOLOAD=1 "$py" -B -m pytest -q -p no:cacheprovider \
        --basetemp="$scratch/pytest" \
        domains/ogu_aro/tests/test_zonotope_envelope.py::test_mixed_normal_and_hard_domain \
        domains/ogu_aro/tests/test_p6_support_frontier.py::test_raw_terminal_buffer

    pdf=papers/paper_s1_envelope_and_support/main.pdf
    echo "[4/4] PDF: $pdf"
    if [[ ! -f $pdf || $(head -c 5 -- "$pdf") != '%PDF-' ]]; then
        echo 'Missing paper or invalid PDF header' >&2; exit 1
    fi
    printf '%s\n' 'PASS / Локальная проверка пройдена.' \
        'Lean: теоремы в заданных моделях. Python: точные конечные проверки, включая 156 < 2046/13.' \
        'Демонстрация не заменяет независимую рецензию.'
)

# One GNU timeout for the process group (including Lake and test children),
# not a fresh two-minute budget at each step. Allow 2 s for forced termination.
if [[ ${BASH_SOURCE[0]} == "$0" ]]; then
    exec timeout --kill-after=2s 115s bash -c 'source "$1"; advisor_demo' _ "$0"
fi
