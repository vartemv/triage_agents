#!/usr/bin/env python3
"""Turns one run's llm-mock /admin/stats dump into a row of the Idempotency
experiment summary: how many real LLM calls resulted from publishing (or
scheduling) every incident DUPLICATE_PUBLISH_COUNT times in a row, with
idempotency protections on ("with") or off ("without").

calls_by_key is keyed "<incidentID>:<role>" (see cmd/llm_mock/main.go), so a
key's count is exactly how many times that one agent was actually asked to
analyze that one incident - any count > 1 is a duplicate LLM call.
"""
import csv
import json
import sys
from pathlib import Path


def main():
    stats_path, arch, mode, duplicate_count, run, summary_csv = sys.argv[1:7]

    stats = json.loads(Path(stats_path).read_text())
    calls_by_key = stats.get("calls_by_key", {})

    total_calls = sum(calls_by_key.values())
    unique_keys = len(calls_by_key)
    duplicated = {k: v for k, v in calls_by_key.items() if v > 1}
    duplicate_keys = len(duplicated)
    duplicate_call_excess = sum(v - 1 for v in duplicated.values())
    max_calls_per_key = max(calls_by_key.values(), default=0)

    header = [
        "architecture", "idempotency", "duplicate_publish_count", "run",
        "total_llm_calls", "unique_incident_role_keys", "duplicated_keys",
        "duplicate_call_excess", "max_calls_per_key",
    ]
    row = [
        arch, mode, duplicate_count, run,
        total_calls, unique_keys, duplicate_keys,
        duplicate_call_excess, max_calls_per_key,
    ]

    summary_path = Path(summary_csv)
    is_new = not summary_path.exists()
    with summary_path.open("a", newline="") as f:
        writer = csv.writer(f)
        if is_new:
            writer.writerow(header)
        writer.writerow(row)

    print(
        f"[{arch}/{mode}/run{run}] total_calls={total_calls} unique_keys={unique_keys} "
        f"duplicated_keys={duplicate_keys} duplicate_call_excess={duplicate_call_excess} "
        f"max_calls_per_key={max_calls_per_key}"
    )
    if duplicated:
        print(f"[{arch}/{mode}/run{run}] duplicated keys: {duplicated}")


if __name__ == "__main__":
    main()
