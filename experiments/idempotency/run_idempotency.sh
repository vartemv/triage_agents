#!/usr/bin/env bash
# Runs one repetition of the Idempotency experiment: brings up a clean stack
# with every incident's triggering event published/scheduled twice in a row
# (DUPLICATE_PUBLISH_COUNT=2 - see cmd/patterns/choreography/publisher.go and
# cmd/patterns/orchestration/main.go), with idempotency protections either on
# or off (DISABLE_IDEMPOTENCY - see cmd/agents/server.go), and measures how
# many real LLM calls resulted via llm-mock's /admin/stats calls_by_key.
#
# No kill/restart and no timeout tuning: duplicates come purely from
# publishing/scheduling the same incident twice, so both copies are genuinely
# independent, concurrent deliveries rather than a cancel-and-retry of one.
#
# Usage: run_idempotency.sh <orchestration|choreography> <with|without> <run_number>
set -euo pipefail

ARCH="${1:?usage: run_idempotency.sh <orchestration|choreography> <with|without> <run_number>}"
MODE="${2:?usage: run_idempotency.sh <orchestration|choreography> <with|without> <run_number>}"
RUN="${3:?usage: run_idempotency.sh <orchestration|choreography> <with|without> <run_number>}"

case "$ARCH" in
  orchestration|choreography) ;;
  *) echo "architecture must be 'orchestration' or 'choreography'" >&2; exit 1 ;;
esac

case "$MODE" in
  with)    DISABLE_IDEMPOTENCY=false ;;
  without) DISABLE_IDEMPOTENCY=true ;;
  *) echo "mode must be 'with' or 'without'" >&2; exit 1 ;;
esac

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"

DUPLICATE_PUBLISH_COUNT="${DUPLICATE_PUBLISH_COUNT:-2}"
MOCK_LATENCY_MS="${MOCK_LATENCY_MS:-8000}"
MAX_WAIT_SECS="${MAX_WAIT_SECS:-600}"

OUT_DIR="$ROOT/results/${ARCH}/idempotency/${MODE}/run_${RUN}"
mkdir -p "$OUT_DIR"
SUMMARY_CSV="$ROOT/results/idempotency_summary.csv"

echo "[$ARCH/$MODE/run$RUN] resetting environment"
docker compose --profile "$ARCH" down --remove-orphans >/dev/null 2>&1 || true

echo "[$ARCH/$MODE/run$RUN] starting stack (DISABLE_IDEMPOTENCY=$DISABLE_IDEMPOTENCY, DUPLICATE_PUBLISH_COUNT=$DUPLICATE_PUBLISH_COUNT)"
DISABLE_IDEMPOTENCY="$DISABLE_IDEMPOTENCY" DUPLICATE_PUBLISH_COUNT="$DUPLICATE_PUBLISH_COUNT" \
  docker compose --profile "$ARCH" up -d --build

echo "[$ARCH/$MODE/run$RUN] waiting for llm-mock"
for _ in $(seq 1 30); do
  if curl -sf http://localhost:8080/admin/stats >/dev/null 2>&1; then
    break
  fi
  sleep 1
done

echo "[$ARCH/$MODE/run$RUN] configuring llm-mock latency=${MOCK_LATENCY_MS}ms"
curl -sf -X POST http://localhost:8080/admin/config \
  -H "Content-Type: application/json" \
  -d "{\"latency_ms\": ${MOCK_LATENCY_MS}}" >/dev/null
curl -sf -X POST http://localhost:8080/admin/reset >/dev/null

echo "[$ARCH/$MODE/run$RUN] waiting for the batch to finish (or timeout)"
python3 "$ROOT/experiments/failures/poll_statestore.py" wait-completion "$MAX_WAIT_SECS"

echo "[$ARCH/$MODE/run$RUN] capturing llm-mock stats"
curl -sf http://localhost:8080/admin/stats > "$OUT_DIR/llm_stats.json"

echo "[$ARCH/$MODE/run$RUN] analyzing duplicate call counts"
python3 "$ROOT/experiments/idempotency/analyze_idempotency.py" \
  "$OUT_DIR/llm_stats.json" "$ARCH" "$MODE" "$DUPLICATE_PUBLISH_COUNT" "$RUN" "$SUMMARY_CSV"

echo "[$ARCH/$MODE/run$RUN] tearing down"
docker compose --profile "$ARCH" down --remove-orphans >/dev/null 2>&1 || true

echo "[$ARCH/$MODE/run$RUN] done, results in $OUT_DIR"
