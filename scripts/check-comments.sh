#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/.."

mapfile -t sources < <(git ls-files --cached --others --exclude-standard -- '*.go' '*.ts' '*.tsx' '*.css' | while read -r path; do [[ -f "$path" ]] && echo "$path"; done)

if found="$(grep -nE '(^|[^:"'"'"'`/])//|(^|[[:space:]{(])/\*' "${sources[@]}" | grep -vE '//go:|/// <reference')"; then
  echo "$found" >&2
  echo "source comments are not allowed" >&2
  exit 1
fi

echo "no comments in ${#sources[@]} source files"
