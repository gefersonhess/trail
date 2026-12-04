#!/bin/sh
set -u
input=$(cat)
if [ "$(printf '%s' "$input" | jq -r '.stop_hook_active')" = "true" ]; then
  exit 0
fi

cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0
if [ -z "$(git status --porcelain -- '*.go' go.mod go.sum .golangci.yml scripts)" ]; then
  exit 0
fi

if ! out=$(scripts/check 2>&1); then
  printf 'scripts/check failed. The work is not done until it passes:\n%s\n' "$out" | tail -n 80 >&2
  exit 2
fi
