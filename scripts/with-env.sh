#!/usr/bin/env bash
set -euo pipefail

env_file="$(dirname "$0")/../.env"

if [[ ! -f "$env_file" ]]; then
  echo ".env is missing, run: make env" >&2
  exit 1
fi

set -a
source "$env_file"
set +a

exec "$@"
