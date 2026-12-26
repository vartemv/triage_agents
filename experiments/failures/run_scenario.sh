#!/usr/bin/env bash
# Runs one repetition of the Failures experiment: brings up a clean stack,
# lets incidents start flowing, kills either the agent app (scenario A) or
# just its Dapr sidecar (scenario B) mid-batch, restarts it after a fixed
# downtime, and records how long recovery took plus whether the run
# completed cleanly.
#
# Usage: run_scenario.sh <orchestration|choreography> <A|B> <run_number>
set -euo pipefail

ARCH="${1:?usage: run_scenario.sh <orchestration|choreography> <A|B> <run_number>}"
SCENARIO="${2:?usage: run_scenario.sh <orchestration|choreography> <A|B> <run_number>}"
RUN="${3:?usage: run_scenario.sh <orchestration|choreography> <A|B> <run_number>}"

case "$ARCH" in
  orchestration|choreography) ;;
  *) echo "architecture must be 'orchestration' or 'choreography'" >&2; exit 1 ;;
esac

case "$SCENARIO" in
  A) TARGET="evidence-agent" ;;              # app container; sidecar stays up
  B) TARGET="evidence-agent-dapr" ;;         # sidecar only; app stays up
  *) echo "scenario must be 'A' or 'B'" >&2; exit 1 ;;
esac

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

WARMUP_SECS="${WARMUP_SECS:-15}"     # time after 'up' before the kill, so calls are mid-flight
DOWNTIME_SECS="${DOWNTIME_SECS:-15}" # how long the target stays down
MOCK_LATENCY_MS="${MOCK_LATENCY_MS:-20000}"
MAX_WAIT_SECS="${MAX_WAIT_SECS:-600}"      # overall completion timeout

OUT_DIR="$ROOT/results/${ARCH}/failures/scenario_${SCENARIO}/run_${RUN}"
mkdir -p "$OUT_DIR"
SUMMARY_CSV="$ROOT/results/failures_summary.csv"
if [ ! -f "$SUMMARY_CSV" ]; then
  echo "architecture,scenario,run,recovery_seconds,completed_incidents,total_incidents,duplicate_output_events" > "$SUMMARY_CSV"
fi

redis_cli() {
  docker compose exec redis redis-cli -n 0 "$@"
}

SNAPSHOT_FILE="$OUT_DIR/.pre_kill_snapshot.json"

echo "[$ARCH/$SCENARIO/run$RUN] resetting environment"
docker compose --profile "$ARCH" down --remove-orphans >/dev/null 2>&1 || true

echo "[$ARCH/$SCENARIO/run$RUN] starting stack"
docker compose --profile "$ARCH" up -d --build

echo "[$ARCH/$SCENARIO/run$RUN] waiting for llm-mock"
for _ in $(seq 1 30); do
  if curl -sf http://localhost:8080/admin/stats >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

echo "[$ARCH/$SCENARIO/run$RUN] configuring llm-mock latency=${MOCK_LATENCY_MS}ms"
curl -sf -X POST http://localhost:8080/admin/config \
  -H "Content-Type: application/json" \
  -d "{\"latency_ms\": ${MOCK_LATENCY_MS}}" >/dev/null
curl -sf -X POST http://localhost:8080/admin/reset >/dev/null

echo "[$ARCH/$SCENARIO/run$RUN] warming up ${WARMUP_SECS}s so calls are mid-flight"
sleep "$WARMUP_SECS"

python3 "$ROOT/experiments/failures/poll_statestore.py" snapshot "$SNAPSHOT_FILE"

echo "[$ARCH/$SCENARIO/run$RUN] killing $TARGET"
docker compose kill "$TARGET"

echo "[$ARCH/$SCENARIO/run$RUN] staying down ${DOWNTIME_SECS}s"
sleep "$DOWNTIME_SECS"

echo "[$ARCH/$SCENARIO/run$RUN] restarting $TARGET"
docker compose start "$TARGET"

if [ "$SCENARIO" = "A" ]; then
  # evidence-agent-dapr uses network_mode: "service:evidence-agent", i.e. it
  # shares the app container's network namespace. Killing evidence-agent
  # tears that namespace down; starting it again gives it a brand new one,
  # but the still-running sidecar is statically bound to the old, dead one
  # and never reattaches on its own. It has to be restarted too.
  echo "[$ARCH/$SCENARIO/run$RUN] restarting evidence-agent-dapr to rejoin the new network namespace"
  docker compose restart evidence-agent-dapr
fi

echo "[$ARCH/$SCENARIO/run$RUN] polling statestore for first post-kill evidence-agent report"
POST_RESTART_SECONDS="$(python3 "$ROOT/experiments/failures/poll_statestore.py" wait-recovery "$SNAPSHOT_FILE" "$MAX_WAIT_SECS")"
if [ "$POST_RESTART_SECONDS" = "timeout" ]; then
  RECOVERY_SECONDS="timeout"
  echo "[$ARCH/$SCENARIO/run$RUN] WARNING: no evidence-agent report seen within ${MAX_WAIT_SECS}s"
else
  # total kill-to-recovery time = fixed downtime + time after restart until
  # the first new report lands, so this matches "wall-clock from kill" even
  # though the poll itself only starts timing at restart.
  RECOVERY_SECONDS="$(echo "$DOWNTIME_SECS + $POST_RESTART_SECONDS" | bc)"
  echo "[$ARCH/$SCENARIO/run$RUN] recovered ${POST_RESTART_SECONDS}s after restart (${RECOVERY_SECONDS}s total from kill)"
fi

echo "[$ARCH/$SCENARIO/run$RUN] waiting for the batch to finish (or timeout)"
python3 "$ROOT/experiments/failures/poll_statestore.py" wait-completion "$MAX_WAIT_SECS"

echo "[$ARCH/$SCENARIO/run$RUN] capturing raw dumps"
redis_cli XRANGE auditlog - + > "$OUT_DIR/auditlog.txt" 2>/dev/null || true
redis_cli XRANGE latencylog - + > "$OUT_DIR/latencylog.txt" 2>/dev/null || true
redis_cli XRANGE telemetrylog - + > "$OUT_DIR/telemetrylog.txt" 2>/dev/null || true
rm -f "$SNAPSHOT_FILE"

echo "[$ARCH/$SCENARIO/run$RUN] analyzing completeness/consistency"
python3 "$ROOT/experiments/failures/analyze_run.py" "$OUT_DIR" "$ARCH" "$SCENARIO" "$RUN" "$RECOVERY_SECONDS" "$SUMMARY_CSV"

echo "[$ARCH/$SCENARIO/run$RUN] tearing down"
docker compose --profile "$ARCH" down --remove-orphans >/dev/null 2>&1 || true

echo "[$ARCH/$SCENARIO/run$RUN] done, results in $OUT_DIR"
