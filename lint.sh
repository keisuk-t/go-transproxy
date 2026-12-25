#!/bin/sh
# Dead code checks. Requires:
#   golangci-lint v2 (https://golangci-lint.run/welcome/install/)
#   deadcode: go install golang.org/x/tools/cmd/deadcode@latest
set -eu

cd "$(dirname "$0")"

# Per-package checks for unused declarations, parameters and assignments (see .golangci.yml).
golangci-lint run ./...

# Whole-program check: functions unreachable from main, including exported ones
# that golangci-lint's unused linter treats as used.
out=$(deadcode ./...)
if [ -n "$out" ]; then
	echo "$out"
	echo "deadcode: unreachable functions found" >&2
	exit 1
fi

echo "No dead code found."
