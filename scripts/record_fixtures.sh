#!/usr/bin/env bash
# Pulls real LLM-generated reports out of the Dapr state store (Redis) and
# converts them into llm-mock fixtures, so experiments against the mock can
# replay real recorded answers instead of generic canned ones.
set -euo pipefail

OUT="${1:-fixtures.json}"

echo "{}" > "$OUT"

for f in data/bundles/incidents/inc-*.json; do
  id=$(basename "$f" .json)
  raw=$(docker compose exec -T redis redis-cli -n 0 HGET "$id" data || true)
  if [ -z "$raw" ]; then
    echo "skip $id: no record in redis"
    continue
  fi

  entries=$(echo "$raw" | jq -c --arg id "$id" '
    to_entries | map({ (($id + ":" + .key)): .value.summary }) | add // {}
  ')

  if [ "$entries" = "null" ] || [ -z "$entries" ]; then
    echo "skip $id: could not parse record"
    continue
  fi

  merged=$(jq -s '.[0] * .[1]' "$OUT" <(echo "$entries"))
  echo "$merged" > "$OUT"
  echo "recorded $id"
done

echo "wrote $(jq 'length' "$OUT") fixture entries to $OUT"
