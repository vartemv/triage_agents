#!/usr/bin/env python3
"""Polls the Dapr statestore (not the auditlog/latencylog streams) for
per-incident agent completion, used by run_scenario.sh to time recovery
after a kill and to know when a batch has finished. Reads via the same
`docker compose exec redis redis-cli -n 0 HGET <id> data` pattern already
proven to work (see scripts/record_fixtures.sh) - the report store is a
plain Redis hash keyed by incident ID with one "data" field holding a JSON
blob of {agent_name: report}, so it's simpler and more reliable to poll
than reconstructing "what's new" out of a stream.
"""
import json
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent.parent
INCIDENT_IDS = [f"inc-{i:02d}" for i in range(1, 26)]


def agent_keys(incident_id: str) -> set:
    try:
        raw = subprocess.run(
            ["docker", "compose", "exec", "redis", "redis-cli", "-n", "0", "HGET", incident_id, "data"],
            cwd=ROOT, capture_output=True, text=True, timeout=10,
        ).stdout.strip()
    except subprocess.TimeoutExpired:
        return set()
    if not raw or raw == "(nil)":
        return set()
    try:
        return set(json.loads(raw).keys())
    except json.JSONDecodeError:
        return set()


def snapshot(out_path: str):
    data = {iid: sorted(agent_keys(iid)) for iid in INCIDENT_IDS}
    Path(out_path).write_text(json.dumps(data))


def wait_recovery(snapshot_path: str, timeout: float, poll_interval: float = 2.0):
    before = json.loads(Path(snapshot_path).read_text())
    start = time.time()
    while time.time() - start < timeout:
        for iid in INCIDENT_IDS:
            had = set(before.get(iid, []))
            if "evidence-agent" in had:
                continue
            now = agent_keys(iid)
            if "evidence-agent" in now:
                print(f"{time.time() - start:.1f}")
                return 0
        time.sleep(poll_interval)
    print("timeout")
    return 1


def wait_completion(timeout: float, poll_interval: float = 5.0):
    start = time.time()
    while time.time() - start < timeout:
        done = sum(1 for iid in INCIDENT_IDS if "critic-agent" in agent_keys(iid))
        if done >= len(INCIDENT_IDS):
            print(f"{done}/{len(INCIDENT_IDS)} complete after {time.time() - start:.1f}s")
            return 0
        time.sleep(poll_interval)
    done = sum(1 for iid in INCIDENT_IDS if "critic-agent" in agent_keys(iid))
    print(f"timeout: {done}/{len(INCIDENT_IDS)} complete")
    return 1


def main():
    cmd = sys.argv[1]
    if cmd == "snapshot":
        snapshot(sys.argv[2])
        return 0
    if cmd == "wait-recovery":
        return wait_recovery(sys.argv[2], float(sys.argv[3]))
    if cmd == "wait-completion":
        return wait_completion(float(sys.argv[2]))
    print(f"unknown command: {cmd}", file=sys.stderr)
    return 2


if __name__ == "__main__":
    sys.exit(main())
