#!/usr/bin/env python3
"""Computes completeness/consistency for one Failures-experiment run and
appends a row to the shared summary CSV. Invoked by run_scenario.sh right
after it captures the raw XRANGE dumps for that run.
"""
import csv
import json
import sys
from pathlib import Path

TOTAL_INCIDENTS = 25


def parse_xrange_dump(path: Path):
    if not path.exists():
        return
    lines = path.read_text().splitlines()
    for i in range(3, len(lines) + 1, 3):
        try:
            yield json.loads(lines[i - 1])["data"]
        except (json.JSONDecodeError, IndexError):
            continue


def main():
    out_dir = Path(sys.argv[1])
    arch, scenario, run, recovery_seconds, summary_csv = sys.argv[2:7]

    audit_events = list(parse_xrange_dump(out_dir / "auditlog.txt"))
    latency_events = list(parse_xrange_dump(out_dir / "latencylog.txt"))

    # latencylog pairs are (queued, completed) per incident; count incidents
    # that have 2 entries (both bookends landed).
    by_incident = {}
    for e in latency_events:
        by_incident.setdefault(e["incident_id"], 0)
        by_incident[e["incident_id"]] += 1
    completed_ids = {iid for iid, n in by_incident.items() if n >= 2}

    output_counts = {}
    for e in audit_events:
        if "report" not in e:
            continue  # AuditInputEvent, not AuditOutputEvent
        key = (e["incident_id"], e["agent_name"])
        output_counts[key] = output_counts.get(key, 0) + 1
    duplicates = {k: v for k, v in output_counts.items() if v > 1}

    print(f"completed incidents: {len(completed_ids)}/{TOTAL_INCIDENTS}")
    print(f"duplicate AuditOutputEvent (incident, agent) pairs: {len(duplicates)}")
    if duplicates:
        for (iid, agent), count in duplicates.items():
            print(f"  {iid} / {agent}: {count} output events")

    with open(summary_csv, "a", newline="") as f:
        csv.writer(f).writerow([
            arch, scenario, run, recovery_seconds,
            len(completed_ids), TOTAL_INCIDENTS, len(duplicates),
        ])


if __name__ == "__main__":
    main()
