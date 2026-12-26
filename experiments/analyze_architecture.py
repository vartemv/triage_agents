#!/usr/bin/env python3
"""Builds the Architecture-experiment table from raw `redis-cli XRANGE` dumps.

Reads results/<architecture>/architecture/{latency,tokens}/<run>.txt and
data/bundles/incidents/*.json (for expected_label ground truth), and reports,
per architecture, the mean across the 3 runs (+-stddev) of:
  - mean / p95 end-to-end latency per incident
  - LLM calls per incident, tokens per incident
  - estimated cost per incident
Incidents missing from a run are reported, not invented.
"""
import json
import statistics
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent
RESULTS_DIR = ROOT / "results"
BUNDLES_DIR = ROOT / "data" / "bundles" / "incidents"
RUNS = ["1", "2", "3"]

# Architecture folder name on disk -> display label.
ARCHITECTURES = {
    "single": "single-agent",
    "orchestration": "orchestration",
    "choreography": "choreography",
}

# Pricing is an external assumption (there is no real invoice for a
# self-hosted model), not a measured quantity - stated explicitly so the
# report doesn't imply it was observed.
USD_PER_1K_TOKENS = 0.002


def load_expected_labels():
    labels = {}
    for f in sorted(BUNDLES_DIR.glob("inc-*.json")):
        data = json.loads(f.read_text())
        labels[data["incident"]["incident_id"]] = data["expected_label"]
    return labels


def parse_xrange_dump(path: Path):
    """Yields the `data` payload dict of each stream entry in a dump file."""
    lines = path.read_text().splitlines()
    # Each entry is 3 lines: entry-id, literal "data", JSON envelope.
    for i in range(3, len(lines) + 1, 3):
        envelope = json.loads(lines[i - 1])
        yield envelope["data"]


def parse_timestamp(ts: str) -> datetime:
    return datetime.fromisoformat(ts.replace("Z", "+00:00"))


def analyze_run(arch_dir: str, run: str, expected_labels: dict):
    latency_file = RESULTS_DIR / arch_dir / "architecture" / "latency" / f"{run}.txt"
    tokens_file = RESULTS_DIR / arch_dir / "architecture" / "tokens" / f"{run}.txt"

    by_incident = {}
    for event in parse_xrange_dump(latency_file):
        by_incident.setdefault(event["incident_id"], []).append(event)

    latencies_ms = []
    incomplete = []
    for incident_id, events in by_incident.items():
        events.sort(key=lambda e: parse_timestamp(e["timestamp"]))
        if len(events) != 2:
            incomplete.append((incident_id, len(events)))
            continue
        queued, completed = events
        latency_ms = (
            parse_timestamp(completed["timestamp"]) - parse_timestamp(queued["timestamp"])
        ).total_seconds() * 1000
        latencies_ms.append(latency_ms)

    # The decision is captured per LLM call in telemetrylog (tokens file), not
    # in latencylog - only the call that actually produced a verdict (critic-
    # agent, or single-agent's lone call) carries a non-empty "decision" key.
    calls_by_incident = {}
    tokens_by_incident = {}
    decisions = {}
    for event in parse_xrange_dump(tokens_file):
        iid = event["incident_id"]
        calls_by_incident[iid] = calls_by_incident.get(iid, 0) + 1
        tokens_by_incident[iid] = tokens_by_incident.get(iid, 0) + event["total_tokens"]
        decision = event.get("decision") or ""
        if decision:
            decisions[iid] = decision

    completed_ids = [iid for iid, events in by_incident.items() if len(events) == 2]
    calls = [calls_by_incident[iid] for iid in completed_ids if iid in calls_by_incident]
    tokens = [tokens_by_incident[iid] for iid in completed_ids if iid in tokens_by_incident]

    if decisions:
        correct = sum(
            1 for iid, d in decisions.items() if d.lower() == expected_labels.get(iid, "").lower()
        )
        correct_share = correct / len(decisions)
    else:
        correct_share = None

    return {
        "run": run,
        "num_incidents_total": 25,
        "num_incidents_completed": len(completed_ids),
        "incomplete": incomplete,
        "mean_latency_ms": statistics.mean(latencies_ms) if latencies_ms else None,
        "p95_latency_ms": (
            statistics.quantiles(latencies_ms, n=20)[18] if len(latencies_ms) >= 2 else (latencies_ms[0] if latencies_ms else None)
        ),
        "mean_calls_per_incident": statistics.mean(calls) if calls else None,
        "mean_tokens_per_incident": statistics.mean(tokens) if tokens else None,
        "mean_cost_per_incident": (
            statistics.mean(tokens) / 1000 * USD_PER_1K_TOKENS if tokens else None
        ),
        "correct_decision_share": correct_share,
        "num_decisions_captured": len(decisions),
    }


def fmt(x, digits=1, suffix=""):
    return f"{x:.{digits}f}{suffix}" if x is not None else "N/A"


def mean_std(values):
    values = [v for v in values if v is not None]
    if not values:
        return None, None
    if len(values) == 1:
        return values[0], 0.0
    return statistics.mean(values), statistics.stdev(values)


def summarize(arch_dir: str, expected_labels: dict):
    run_results = [analyze_run(arch_dir, run, expected_labels) for run in RUNS]

    mean_lat, std_lat = mean_std([r["mean_latency_ms"] for r in run_results])
    p95_lat, std_p95 = mean_std([r["p95_latency_ms"] for r in run_results])
    mean_calls, std_calls = mean_std([r["mean_calls_per_incident"] for r in run_results])
    mean_tokens, std_tokens = mean_std([r["mean_tokens_per_incident"] for r in run_results])
    mean_cost, std_cost = mean_std([r["mean_cost_per_incident"] for r in run_results])
    decision_runs = [r["correct_decision_share"] for r in run_results if r["correct_decision_share"] is not None]
    total_decisions = sum(r["num_decisions_captured"] for r in run_results)
    mean_correct, std_correct = mean_std(decision_runs) if total_decisions else (None, None)

    return run_results, {
        "mean_lat": (mean_lat, std_lat),
        "p95_lat": (p95_lat, std_p95),
        "calls": (mean_calls, std_calls),
        "tokens": (mean_tokens, std_tokens),
        "cost": (mean_cost, std_cost),
        "correct_pct": (mean_correct * 100 if mean_correct is not None else None,
                         std_correct * 100 if std_correct is not None else None),
        "total_decisions": total_decisions,
    }


def main():
    expected_labels = load_expected_labels()

    lines = []
    lines.append("# Architecture experiment results\n")
    lines.append(f"Cost assumes ${USD_PER_1K_TOKENS}/1K tokens.\n")
    lines.append("Mean +/- stddev across 3 runs.\n")

    header = "| architecture | mean latency (ms) | p95 latency (ms) | LLM calls/incident | tokens/incident | est. cost/incident | correct decisions |"
    sep = "|---|---|---|---|---|---|---|"
    lines.append(header)
    lines.append(sep)

    for arch_dir, label in ARCHITECTURES.items():
        run_results, agg = summarize(arch_dir, expected_labels)

        def cell(key, digits=1, prefix="", suffix=""):
            mean, std = agg[key]
            if mean is None:
                return "N/A"
            return f"{prefix}{fmt(mean, digits)}{suffix} (+/- {fmt(std, digits)}{suffix})"

        num_runs_with_decisions = sum(1 for r in run_results if r["correct_decision_share"] is not None)
        correct_cell = (
            f"{fmt(agg['correct_pct'][0], 1, '%')} (+/- {fmt(agg['correct_pct'][1], 1, '%')}) "
            f"[{agg['total_decisions']} decisions over {num_runs_with_decisions} runs x 25 incidents]"
            if agg["total_decisions"]
            else "N/A (re-run to capture `decision`)"
        )

        lines.append(
            f"| {label} | {cell('mean_lat')} | {cell('p95_lat')} | {cell('calls', 2)} | "
            f"{cell('tokens', 0)} | {cell('cost', 5, '$')} | {correct_cell} |"
        )

    output = "\n".join(lines)
    print(output)

    out_path = ROOT / "results" / "architecture_results.md"
    out_path.write_text(output)
    print(f"\n(written to {out_path.relative_to(ROOT)})", flush=True)


if __name__ == "__main__":
    main()
