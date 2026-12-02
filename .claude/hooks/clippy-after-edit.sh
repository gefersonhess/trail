#!/bin/sh
set -u
file=$(jq -r '.tool_input.file_path // empty')
case "$file" in
  *.rs | */Cargo.toml) ;;
  *) exit 0 ;;
esac

cd "${CLAUDE_PROJECT_DIR:-.}" || exit 0
if ! out=$(cargo clippy --workspace --all-targets --quiet -- -D warnings 2>&1); then
  printf 'cargo clippy failed after editing %s. Fix these before moving on:\n%s\n' "$file" "$out" | head -n 80 >&2
  exit 2
fi
