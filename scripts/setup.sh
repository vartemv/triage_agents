#!/usr/bin/env bash
set -euo pipefail

# Resolve repo root (assumes script is in repo root or scripts/)
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"

MALICIOUS_DIR="data/malicious"
REPUTATION_DIR="data/reputation"

CAPTURE_URL="https://mcfp.felk.cvut.cz/publicDatasets/CTU-Malware-Capture-Botnet-44/detailed-bidirectional-flow-labels/capture20110812.binetflow"
CAPTURE_FILE="${MALICIOUS_DIR}/capture20110812.binetflow"

BLOCKLIST_URL="https://feodotracker.abuse.ch/downloads/ipblocklist_aggressive.csv"
BLOCKLIST_FILE="${REPUTATION_DIR}/ipblocklist_aggressive.csv"

SLICER_BIN="data/slicer"

echo "==> Creating data directories..."
mkdir -p "$MALICIOUS_DIR" "$REPUTATION_DIR"

echo "==> Downloading CTU-13 capture..."
curl -fSL --retry 3 -o "$CAPTURE_FILE" "$CAPTURE_URL"

echo "==> Downloading Feodo Tracker IP blocklist..."
curl -fSL --retry 3 -o "$BLOCKLIST_FILE" "$BLOCKLIST_URL"

echo "==> Downloading Go module dependencies..."
go mod download

echo "==> Building slicer binary from data/slicer.go and data/merge.go..."
go build -o "$SLICER_BIN" data/slicer.go data/merge.go

echo "==> Running slicer against ${CAPTURE_FILE}..."
"./${SLICER_BIN}" "$CAPTURE_FILE"

echo "==> Done."