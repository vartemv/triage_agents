#!/usr/bin/env bash
# Drives the full Failures experiment matrix: 2 architectures x 2 scenarios x
# 3 runs = 12 repetitions of run_scenario.sh. Each repetition tears the stack
# down and brings it back up clean, so this takes a while - expect roughly
# (warmup + downtime + batch-completion wait) x 12.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

for arch in orchestration choreography; do
  for scenario in A B; do
    for run in 1 2 3; do
      ./experiments/failures/run_scenario.sh "$arch" "$scenario" "$run"
    done
  done
done

echo "all runs done, summary at results/failures_summary.csv"
column -s, -t results/failures_summary.csv
