#!/usr/bin/env bash
set -euo pipefail

# Smoke test: build the server, start it on a temp data dir, exercise the full
# API lifecycle, then clean up via trap.

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WORK_DIR="$(mktemp -d)"
BIN="$WORK_DIR/server"
PORT="${PORT:-18080}"
BASE="http://127.0.0.1:${PORT}"
PID=""

cleanup() {
  if [[ -n "$PID" ]] && kill -0 "$PID" 2>/dev/null; then
    kill "$PID" 2>/dev/null || true
    wait "$PID" 2>/dev/null || true
  fi
  rm -rf "$WORK_DIR"
}
trap cleanup EXIT

echo "==> building server"
CGO_ENABLED=1 go build -o "$BIN" "$ROOT_DIR/cmd/server"

echo "==> starting server on :${PORT}"
IPAM_DB_PATH="$WORK_DIR/ipam.db" \
IPAM_HTTP_ADDR=":${PORT}" \
  "$BIN" &
PID=$!

echo "==> waiting for healthz"
for i in $(seq 1 50); do
  if curl -sf "$BASE/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.2
  if [[ "$i" -eq 50 ]]; then
    echo "healthz never became ready" >&2
    exit 1
  fi
done

health="$(curl -sf "$BASE/healthz")"
echo "healthz -> $health"
[[ "$health" == *'"status":"ok"'* ]] || { echo "healthz unexpected: $health" >&2; exit 1; }

echo "==> create /24"
net_json="$(curl -sf -X POST "$BASE/api/v1/networks" \
  -H 'Content-Type: application/json' \
  -d '{"cidr":"10.10.0.0/24"}')"
echo "$net_json"
root_id="$(echo "$net_json" | sed -n 's/.*"id":\([0-9]*\).*/\1/p')"
[[ -n "$root_id" ]] || { echo "no root id" >&2; exit 1; }

echo "==> split /28"
split_json="$(curl -sf -X POST "$BASE/api/v1/networks/$root_id/split" \
  -H 'Content-Type: application/json' \
  -d '{"new_prefix":28}')"
echo "$split_json"
child_id="$(echo "$split_json" | sed -n 's/.*"children":\[{"id":\([0-9]*\).*/\1/p')"
[[ -n "$child_id" ]] || { echo "no child id" >&2; exit 1; }

echo "==> allocate first subnet"
curl -sf -X POST "$BASE/api/v1/networks/$child_id/allocate" \
  -H 'Content-Type: application/json' \
  -d '{"owner":"team-a","purpose":"web"}' >/dev/null
echo "allocated"

echo "==> release subnet"
curl -sf -X POST "$BASE/api/v1/networks/$child_id/release" \
  -H 'Content-Type: application/json' -d '{}' >/dev/null
echo "released"

echo "==> tree"
tree_json="$(curl -sf "$BASE/api/v1/networks/$root_id/tree")"
echo "$tree_json"
children_count="$(echo "$tree_json" | grep -o '"children"' | wc -l | tr -d ' ')"
[[ "$children_count" -ge 1 ]] || { echo "tree has no children" >&2; exit 1; }

echo "==> list"
list_json="$(curl -sf "$BASE/api/v1/networks")"
echo "$list_json"
[[ "$list_json" == *'"total"'* ]] || { echo "list missing total" >&2; exit 1; }

echo "==> summary"
summary_json="$(curl -sf "$BASE/api/v1/networks/summary")"
echo "$summary_json"
[[ "$summary_json" == *'"total"'* ]] || { echo "summary missing total" >&2; exit 1; }

echo "==> changes"
changes_json="$(curl -sf "$BASE/api/v1/networks/$root_id/changes")"
echo "$changes_json"
[[ "$changes_json" == *'"items"'* ]] || { echo "changes missing items" >&2; exit 1; }

echo "==> smoke test passed"
