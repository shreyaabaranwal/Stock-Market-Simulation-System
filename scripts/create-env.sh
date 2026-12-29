#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

random_value() {
  case "$1" in
    POSTGRES_PASSWORD) openssl rand -hex 24 ;;
    JWT_SECRET) openssl rand -hex 32 ;;
  esac
}

umask 077
touch .env
if [[ -s .env && -n "$(tail -c 1 .env)" ]]; then
  echo >> .env
fi

added=()
while IFS='=' read -r name value; do
  if [[ -z "$name" ]] || grep -q "^$name=" .env; then
    continue
  fi
  echo "$name=${value:-$(random_value "$name")}" >> .env
  added+=("$name")
done < .env.example

if ((${#added[@]} == 0)); then
  echo ".env is complete, nothing changed"
else
  echo "added to .env: ${added[*]}"
fi
