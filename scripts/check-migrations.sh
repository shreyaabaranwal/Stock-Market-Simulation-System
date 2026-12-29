#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

database="marketlab_verify_$$"

query() {
  docker compose exec -T postgres sh -c 'psql -U "$POSTGRES_USER" -d "$1" -v ON_ERROR_STOP=1 -Atqc "$2"' sh "$1" "$2"
}

fingerprint() {
  docker compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" "$1"' sh "$database" |
    grep -vE '^\\(un)?restrict ' | sha256sum
}

migrate() {
  (cd backend && ../scripts/with-env.sh env POSTGRES_DB="$database" go run ./cmd/migrate)
}

query postgres "CREATE DATABASE $database"
trap 'query postgres "DROP DATABASE $database WITH (FORCE)"' EXIT

migrate
first="$(fingerprint)"
migrate
second="$(fingerprint)"

if [[ "$first" != "$second" ]]; then
  echo "the second migration run changed the database" >&2
  exit 1
fi
echo "second migration run changed nothing"
