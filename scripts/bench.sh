#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
USER_ID="${USER_ID:-42}"
LIMIT="${LIMIT:-100}"
REQUESTS="${REQUESTS:-2000}"
CONCURRENCY="${CONCURRENCY:-25}"
OUT_DIR="${OUT_DIR:-results}"

mkdir -p "$OUT_DIR"

target="${BASE_URL}/feed/${USER_ID}?limit=${LIMIT}"
stamp="$(date +%Y%m%d-%H%M%S)"
out="${OUT_DIR}/ab-${stamp}-n${REQUESTS}-c${CONCURRENCY}.txt"

echo "target=${target}"
echo "requests=${REQUESTS} concurrency=${CONCURRENCY}"
ab -n "$REQUESTS" -c "$CONCURRENCY" "$target" | tee "$out"
echo "wrote ${out}"
