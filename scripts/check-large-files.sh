#!/usr/bin/env bash
#
# Fail when a file is larger than the allowed size, or when a Go source file
# has more lines than the allowed maximum.
#
# Usage:
#   scripts/check-large-files.sh            # check every file tracked by git
#   scripts/check-large-files.sh FILE...    # check only the given files
#
# Limits can be overridden with environment variables:
#   MAX_FILE_KB   maximum size of any file, in KiB    (default: 500)
#   MAX_GO_LINES  maximum line count of a *.go file    (default: 800)

set -euo pipefail

MAX_FILE_KB="${MAX_FILE_KB:-500}"
MAX_GO_LINES="${MAX_GO_LINES:-800}"
max_bytes=$((MAX_FILE_KB * 1024))

files=()
if [ "$#" -gt 0 ]; then
  files=("$@")
else
  if ! toplevel=$(git rev-parse --show-toplevel); then
    echo "error: not inside a git repository; pass the files to check as arguments." >&2
    exit 2
  fi
  cd "$toplevel"
  while IFS= read -r -d '' f; do
    files+=("$f")
  done < <(git ls-files -z)
fi

failures=0
checked=0
for f in "${files[@]}"; do
  # Deleted or renamed paths can still be listed by git; nothing to check.
  [ -f "$f" ] || continue

  case "$f" in
    vendor/*) continue ;;
  esac
  checked=$((checked + 1))

  bytes=$(wc -c < "$f")
  if [ "$bytes" -gt "$max_bytes" ]; then
    echo "error: $f is $((bytes / 1024)) KiB (limit ${MAX_FILE_KB} KiB)." >&2
    echo "       Keep build artifacts and large binaries out of git, or track them with Git LFS." >&2
    failures=$((failures + 1))
  fi

  case "$f" in
    *.go)
      lines=$(wc -l < "$f")
      if [ "$lines" -gt "$MAX_GO_LINES" ]; then
        echo "error: $f has $lines lines (limit ${MAX_GO_LINES})." >&2
        echo "       Split it into smaller, focused files." >&2
        failures=$((failures + 1))
      fi
      ;;
  esac
done

if [ "$failures" -gt 0 ]; then
  echo "$failures file(s) exceed the size limits." >&2
  exit 1
fi

echo "All $checked checked file(s) are within the size limits (${MAX_FILE_KB} KiB, ${MAX_GO_LINES} lines per Go file)."
