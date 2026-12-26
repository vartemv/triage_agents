#!/usr/bin/env python3
"""Runs the full Load experiment: sweeps the number of concurrent incidents
(published/scheduled as one open-loop burst) across both architectures,
measures throughput and latency percentiles from the existing
IncidentQueuedEvent/IncidentCompletedEvent pairs already on latencylog, and
plots throughput and p99 latency vs. concurrency.

Load generation is LOAD_INCIDENT_COUNT (see
cmd/patterns/choreography/publisher.go and cmd/patterns/orchestration/main.go):
it cycles through the 25 real fixtures under a dedicated "inc-load-NNNN" ID
namespace, so batch size is decoupled from the fixed 25-incident dataset and
never collides with the other experiments' incident IDs.

Each incident gets exactly two latencylog entries in publish order: queued
first, completed last - so per-incident latency and completion are read off
that pair directly, without relying on the completed event's optional
"decision" field (which is omitted from the JSON entirely when empty).

Usage:
  python3 experiments/load/run_load_experiment.py \
      [--concurrencies 1,5,10,25,50,100,200,500] [--runs 3] \
      [--latency-ms 10000] [--jitter-ms 500] [--architectures orchestration,choreography]
"""
import argparse
import csv
import json
import os
import subprocess
import sys
import time
from datetime import datetime
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
RESULTS_DIR = ROOT / "results"
SUMMARY_CSV = RESULTS_DIR / "load_summary.csv"
ALL_ARCHITECTURES = ["orchestration", "choreography"]

CSV_HEADER = [
    "architecture", "concurrency", "run", "completed", "target",
    "throughput_per_sec", "mean_latency_ms", "p50_latency_ms",
    "p95_latency_ms", "p99_latency_ms",
]


def sh(cmd, **kwargs):
    return subprocess.run(cmd, cwd=ROOT, **kwargs)


def wait_for_llm_mock(timeout=30):
    for _ in range(timeout):
        try:
            r = subprocess.run(["curl", "-sf", "http://localhost:8080/admin/stats"],
                                capture_output=True, timeout=3)
            if r.returncode == 0:
                return True
        except subprocess.TimeoutExpired:
            pass
        time.sleep(1)
    return False


def configure_llm_mock(latency_ms, jitter_ms):
    sh(["curl", "-sf", "-X", "POST", "http://localhost:8080/admin/config",
        "-H", "Content-Type: application/json",
        "-d", json.dumps({"latency_ms": latency_ms, "jitter_ms": jitter_ms})], check=True)
    sh(["curl", "-sf", "-X", "POST", "http://localhost:8080/admin/reset"], check=True)


def dump_latencylog():
    r = sh(["docker", "compose", "exec", "redis", "redis-cli", "-n", "0", "XRANGE", "latencylog", "-", "+"],
           capture_output=True, text=True)
    return r.stdout.splitlines()


def parse_latencylog(lines):
    """Groups of 3 lines per stream entry: id, field-name ('data'), JSON value
    (a CloudEvents envelope - the actual event is nested under "data")."""
    events = []
    for i in range(3, len(lines) + 1, 3):
        try:
            events.append(json.loads(lines[i - 1])["data"])
        except (json.JSONDecodeError, IndexError, KeyError):
            continue
    return events


def events_by_incident(events):
    by_id = {}
    for e in events:
        iid = e.get("incident_id", "")
        if not iid.startswith("inc-load-"):
            continue
        ts = datetime.fromisoformat(e["timestamp"])
        by_id.setdefault(iid, []).append(ts)
    for ts_list in by_id.values():
        ts_list.sort()
    return by_id


def wait_for_completion(target_count, timeout, poll_interval=3.0):
    start = time.time()
    while time.time() - start < timeout:
        by_id = events_by_incident(parse_latencylog(dump_latencylog()))
        completed = sum(1 for ts_list in by_id.values() if len(ts_list) >= 2)
        if completed >= target_count:
            return True, time.time() - start
        time.sleep(poll_interval)
    return False, time.time() - start


def pct(sorted_vals, p):
    n = len(sorted_vals)
    idx = min(n - 1, int(round(p / 100 * (n - 1))))
    return sorted_vals[idx]


def compute_metrics(events, target_count):
    by_id = events_by_incident(events)

    latencies_ms, queued_ts_all, completed_ts_all = [], [], []
    for ts_list in by_id.values():
        if len(ts_list) < 2:
            continue
        q_ts, c_ts = ts_list[0], ts_list[-1]
        latencies_ms.append((c_ts - q_ts).total_seconds() * 1000)
        queued_ts_all.append(q_ts)
        completed_ts_all.append(c_ts)

    if not latencies_ms:
        return None

    latencies_ms.sort()
    wall_seconds = (max(completed_ts_all) - min(queued_ts_all)).total_seconds()
    throughput = len(latencies_ms) / wall_seconds if wall_seconds > 0 else 0.0

    return {
        "completed": len(latencies_ms),
        "target": target_count,
        "throughput_per_sec": throughput,
        "mean_latency_ms": sum(latencies_ms) / len(latencies_ms),
        "p50_latency_ms": pct(latencies_ms, 50),
        "p95_latency_ms": pct(latencies_ms, 95),
        "p99_latency_ms": pct(latencies_ms, 99),
    }


def run_one(arch, concurrency, run_idx, args):
    tag = f"[{arch}/C={concurrency}/run{run_idx}]"

    print(f"{tag} resetting environment")
    sh(["docker", "compose", "--profile", arch, "down", "--remove-orphans"], capture_output=True)

    print(f"{tag} starting stack (LOAD_INCIDENT_COUNT={concurrency})")
    env = {**os.environ, "LOAD_INCIDENT_COUNT": str(concurrency)}
    up = sh(["docker", "compose", "--profile", arch, "up", "-d", "--build"],
            env=env, capture_output=True, text=True)
    if up.returncode != 0:
        print(f"{tag} FAILED to start stack:\n{up.stderr}", file=sys.stderr)
        sh(["docker", "compose", "--profile", arch, "down", "--remove-orphans"], capture_output=True)
        return None

    if not wait_for_llm_mock():
        print(f"{tag} llm-mock never became ready", file=sys.stderr)
        sh(["docker", "compose", "--profile", arch, "down", "--remove-orphans"], capture_output=True)
        return None

    print(f"{tag} configuring llm-mock latency={args.latency_ms}ms jitter={args.jitter_ms}ms")
    configure_llm_mock(args.latency_ms, args.jitter_ms)

    timeout = max(args.base_timeout, concurrency * args.timeout_per_incident)
    print(f"{tag} waiting for {concurrency} incidents to complete (timeout={timeout:.0f}s)")
    ok, elapsed = wait_for_completion(concurrency, timeout)
    if not ok:
        print(f"{tag} WARNING: timed out after {elapsed:.0f}s", file=sys.stderr)
    else:
        print(f"{tag} completed after {elapsed:.0f}s")

    events = parse_latencylog(dump_latencylog())
    metrics = compute_metrics(events, concurrency)

    print(f"{tag} tearing down")
    sh(["docker", "compose", "--profile", arch, "down", "--remove-orphans"], capture_output=True)

    if metrics is None:
        print(f"{tag} no usable data", file=sys.stderr)
        return None

    metrics.update({"architecture": arch, "concurrency": concurrency, "run": run_idx})
    print(f"{tag} completed={metrics['completed']}/{concurrency} "
          f"throughput={metrics['throughput_per_sec']:.2f}/s "
          f"p50={metrics['p50_latency_ms']:.0f}ms p95={metrics['p95_latency_ms']:.0f}ms "
          f"p99={metrics['p99_latency_ms']:.0f}ms")
    return metrics


def append_csv(row):
    is_new = not SUMMARY_CSV.exists()
    with SUMMARY_CSV.open("a", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=CSV_HEADER)
        if is_new:
            writer.writeheader()
        writer.writerow({k: row.get(k) for k in CSV_HEADER})


def plot_results(architectures):
    import pandas as pd
    import matplotlib.pyplot as plt

    df = pd.read_csv(SUMMARY_CSV)
    agg = df.groupby(["architecture", "concurrency"], as_index=False).agg(
        throughput_per_sec=("throughput_per_sec", "mean"),
        p99_latency_ms=("p99_latency_ms", "mean"),
    )

    # Validated categorical palette (slots 1-2), see dataviz skill references/palette.md.
    colors = {"orchestration": "#257de0", "choreography": "#f47230"}
    ink, secondary_ink = "#191919", "#666666"
    grid, axis = "#e7e7e7", "#c2c2c2"

    for metric, ylabel, fname in [
        ("throughput_per_sec", "Throughput (incidents/sec)", "load_throughput.png"),
        ("p99_latency_ms", "p99 latency (ms)", "load_p99_latency.png"),
    ]:
        fig, ax = plt.subplots(figsize=(7, 4.5), facecolor="#ffffff")
        ax.set_facecolor("#ffffff")
        plotted = False
        for arch in architectures:
            sub = agg[agg["architecture"] == arch].sort_values("concurrency")
            if sub.empty:
                continue
            ax.plot(sub["concurrency"], sub[metric], marker="o", markersize=8,
                    linewidth=2, color=colors.get(arch, "#666666"), label=arch)
            plotted = True
        if not plotted:
            plt.close(fig)
            continue
        ax.set_xscale("log")
        ax.set_xlabel("Concurrent incidents", color=ink)
        ax.set_ylabel(ylabel, color=ink)
        ax.set_title(f"{ylabel} vs. concurrent incidents", color=ink)
        ax.grid(True, color=grid, linewidth=0.8)
        ax.spines["top"].set_visible(False)
        ax.spines["right"].set_visible(False)
        ax.spines["left"].set_color(axis)
        ax.spines["bottom"].set_color(axis)
        ax.tick_params(colors=secondary_ink)
        legend = ax.legend(frameon=False)
        for text in legend.get_texts():
            text.set_color(ink)
        fig.tight_layout()
        out_path = RESULTS_DIR / fname
        fig.savefig(out_path, dpi=150)
        plt.close(fig)
        print(f"wrote {out_path}")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--concurrencies", default="1,5,10,25,50,100,200,500")
    parser.add_argument("--runs", type=int, default=3)
    parser.add_argument("--latency-ms", type=int, default=10000)
    parser.add_argument("--jitter-ms", type=int, default=500)
    parser.add_argument("--base-timeout", type=float, default=120.0,
                         help="minimum completion-wait timeout per run, seconds")
    parser.add_argument("--timeout-per-incident", type=float, default=3.0,
                         help="additional completion-wait timeout per incident, seconds")
    parser.add_argument("--architectures", default=",".join(ALL_ARCHITECTURES))
    parser.add_argument("--only-plot", action="store_true")
    args = parser.parse_args()

    architectures = args.architectures.split(",")
    if not args.only_plot:
        concurrencies = [int(c) for c in args.concurrencies.split(",")]


        RESULTS_DIR.mkdir(exist_ok=True)

        for arch in architectures:
            for concurrency in concurrencies:
                for run_idx in range(1, args.runs + 1):
                    metrics = run_one(arch, concurrency, run_idx, args)
                    if metrics:
                        append_csv(metrics)

        print(f"all runs done, summary at {SUMMARY_CSV}")
    plot_results(architectures)


if __name__ == "__main__":
    main()
