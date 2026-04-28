#!/usr/bin/env bash
set -euo pipefail

BASE_URL="${BASE_URL:-http://127.0.0.1:8080}"
SECONDS="${SECONDS:-20}"
OUT_DIR="${OUT_DIR:-results}"
NAME="${NAME:-cpu}"

mkdir -p "$OUT_DIR"

out="${OUT_DIR}/${NAME}-$(date +%Y%m%d-%H%M%S).pprof"
curl -sS "${BASE_URL}/debug/pprof/profile?seconds=${SECONDS}" > "$out"
echo "wrote ${out}"
echo "inspect with: go tool pprof -top ${out}"
