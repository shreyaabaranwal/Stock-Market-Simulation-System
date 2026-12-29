#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

if [[ -e .env ]]; then
  echo ".env already exists, leaving it unchanged"
  exit 0
fi

postgres_password="$(openssl rand -hex 24)"
jwt_secret="$(openssl rand -hex 32)"

umask 077
temporary="$(mktemp .env.XXXXXX)"
trap 'rm -f "$temporary"' EXIT

while IFS= read -r line; do
  case "$line" in
    POSTGRES_PASSWORD=) echo "POSTGRES_PASSWORD=$postgres_password" ;;
    JWT_SECRET=) echo "JWT_SECRET=$jwt_secret" ;;
    *) echo "$line" ;;
  esac
done < .env.example > "$temporary"

mv "$temporary" .env
echo "created .env with random secrets"
