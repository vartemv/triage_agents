#!/usr/bin/env bash
# Drives the full Idempotency experiment matrix: 2 architectures x 2 modes
# (with/without idempotency protections) x 3 runs = 12 repetitions of
# run_idempotency.sh, each with every incident duplicated via
# DUPLICATE_PUBLISH_COUNT.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

for arch in orchestration choreography; do
  for mode in with without; do
    for run in 1 2 3; do
      ./experiments/idempotency/run_idempotency.sh "$arch" "$mode" "$run"
    done
  done
done

echo "all runs done, summary at results/idempotency_summary.csv"
column -s, -t results/idempotency_summary.csv
