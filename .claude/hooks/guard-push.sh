#!/bin/sh
set -u
cmd=$(jq -r '.tool_input.command // empty')
printf '%s\n' "$cmd" | grep -Eq '(^|[;&|[:space:]])git[[:space:]]+([^;&|]*[[:space:]])?push([[:space:]]|$)' || exit 0

push=$(printf '%s\n' "$cmd" | grep -Eo 'git[[:space:]][^;&|]*push[^;&|]*' | head -n 1)
cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0
branch=$(git branch --show-current 2>/dev/null)

if printf '%s\n' "$push" | grep -Eq '(^|[[:space:]:])(main|master)([[:space:]]|$)' ||
  { [ "$branch" = "main" ] && ! printf '%s\n' "$push" | grep -Eq 'push[[:space:]]+[^-[:space:]]+[[:space:]]+[^-[:space:]]+'; }; then
  echo "Blocked: never push to main. Push a branch and open a pull request." >&2
  exit 2
fi
if printf '%s\n' "$push" | grep -Eq '(^|[[:space:]])(--force|-f)([[:space:]]|$)'; then
  echo "Blocked: use --force-with-lease, and only on your own branch." >&2
  exit 2
fi
