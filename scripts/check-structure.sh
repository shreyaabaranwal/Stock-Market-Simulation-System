#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

failures=0

fail() {
  echo "FAIL: $1" >&2
  failures=$((failures + 1))
}

directories=(
  backend/cmd/{api,worker,migrate}
  backend/internal/{config,database,apperr,httpx,middleware,auth,users,market}
  backend/internal/{simulation,matching,orders,portfolio,watchlist,analytics,websocket,events}
  backend/{migrations,tests}
  frontend/src/{app,components,features,hooks,services,stores,types,utils,styles}
  infrastructure/docker
)

files=(
  SPEC.md README.md Makefile .gitignore .env.example
  docs/{PROGRESS,DECISIONS,API}.md
)

ignored=(
  .env .env.local backend/.env frontend/node_modules/x frontend/dist/x
  backend/bin/api backend/coverage.out data.sqlite dump.rdb
)

tracked=(
  .env.example backend/cmd/api/main.go backend/internal/config/config.go
  backend/migrations/0001_schema.sql backend/internal/auth/auth_test.go
  frontend/src/app/App.tsx frontend/package.json
)

for path in "${directories[@]}"; do
  [[ -d "$path" ]] || fail "missing directory $path"
done

for path in "${files[@]}"; do
  [[ -s "$path" ]] || fail "missing or empty file $path"
done

for path in "${ignored[@]}"; do
  git check-ignore --quiet --no-index "$path" || fail "$path must be ignored"
done

for path in "${tracked[@]}"; do
  if git check-ignore --quiet --no-index "$path"; then
    fail "$path must not be ignored"
  fi
done

for name in POSTGRES_PASSWORD JWT_SECRET; do
  grep -qx "$name=" .env.example || fail "$name must be present and blank in .env.example"
done

if ((failures > 0)); then
  echo "$failures check(s) failed" >&2
  exit 1
fi

echo "structure ok: ${#directories[@]} directories, ${#files[@]} files, $((${#ignored[@]} + ${#tracked[@]})) ignore rules"
