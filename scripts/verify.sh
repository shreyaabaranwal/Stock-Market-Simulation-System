#!/usr/bin/env bash
set -uo pipefail

cd "$(dirname "$0")/.."

logs="$(mktemp -d)"
trap 'rm -rf "$logs"' EXIT
declare -A running

start() {
  local name="$1"
  shift
  "$@" > "$logs/$name" 2>&1 &
  running[$name]=$!
}

start format make --no-print-directory format-check
start lint make --no-print-directory lint
start vet make --no-print-directory vet
start test make --no-print-directory test
start build make --no-print-directory build
start migrations ./scripts/check-migrations.sh
start structure ./scripts/check-structure.sh
start comments ./scripts/check-comments.sh

failed=0
for name in "${!running[@]}"; do
  if wait "${running[$name]}"; then
    echo "PASS $name"
  else
    failed=1
    echo "FAIL $name"
  fi
  grep -v 'no test files' "$logs/$name" | sed 's/^/    /'
done
exit "$failed"
