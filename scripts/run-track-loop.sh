#!/usr/bin/env bash
# Spawn one or all five Autoresearcher v6 frontier discovery tracks.
# Usage:
#   ./scripts/run-track-loop.sh track1 [--infinite | --max-waves N] [--dry-run]
#   ./scripts/run-track-loop.sh all    [--infinite | --max-waves N] [--dry-run]
set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$REPO_ROOT"

export LAKE_NO_CACHE=true
export PATH="$HOME/.elan/bin:$HOME/.local/bin:/usr/local/go/bin:$PATH"

TRACK="${1:-track1}"
shift || true

STATE_DIR="${AR_V6_STATE_DIR:-$REPO_ROOT/state/loops}"
mkdir -p "$STATE_DIR"

needs_build=0
if [ ! -x "$REPO_ROOT/bin/ar-v6" ]; then
  needs_build=1
elif [ -n "$(find "$REPO_ROOT/cmd/ar-v6" "$REPO_ROOT/internal/v6" "$REPO_ROOT/go.mod" -type f -newer "$REPO_ROOT/bin/ar-v6" 2>/dev/null | head -n 1)" ]; then
  needs_build=1
fi
if [ "$needs_build" -eq 1 ]; then
  mkdir -p "$REPO_ROOT/bin"
  GOPROXY=off GOTOOLCHAIN=local go build -o "$REPO_ROOT/bin/ar-v6" ./cmd/ar-v6
fi

run_single_track() {
  local tid="$1"
  shift
  local db="$STATE_DIR/${tid}_telemetry.db"
  local stop_file="$STATE_DIR/${tid}.stop"
  local out_dir="$REPO_ROOT/out/loops/${tid}"
  mkdir -p "$out_dir"
  echo "[ar-v6] Starting track=$tid db=$db stop_file=$stop_file"
  "$REPO_ROOT/bin/ar-v6" loop \
    --track "$tid" \
    --telemetry-db "$db" \
    --stop-file "$stop_file" \
    --out-dir "$out_dir" \
    "$@"
}

if [ "$TRACK" = "all" ]; then
  pids=()
  for tid in track1 track2 track3 track4 track5; do
    run_single_track "$tid" "$@" >"$STATE_DIR/${tid}.log" 2>&1 &
    pids+=("$!")
  done
  echo "[ar-v6] Spawned 3 parallel track workers: ${pids[*]}"
  echo "[ar-v6] Touch $STATE_DIR/<track>.stop for clean graceful pause."
  status=0
  for pid in "${pids[@]}"; do
    wait "$pid" || status=$?
  done
  exit "$status"
else
  run_single_track "$TRACK" "$@"
fi
