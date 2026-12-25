#!/bin/sh
#
# Usage:
#   ./build.sh            build bin/transproxy
#   ./build.sh fmt        rewrite Go sources with gofmt -s and goimports
#   ./build.sh fmt-check  fail if any Go source is not gofmt -s / goimports clean

set -e

VERSION=0.5.1

GO_FILES=$(find . -name '*.go' -not -path './vendor/*' -not -path './bin/*')

require_goimports() {
    if ! command -v goimports >/dev/null 2>&1; then
        echo "goimports not found; install with: go install golang.org/x/tools/cmd/goimports@latest" >&2
        exit 1
    fi
}

case "${1:-build}" in
    build)
        go build -v -o bin/transproxy cmd/transproxy/main.go
        # tar cvzf go-transproxy-$VERSION.tar.gz bin README.md LICENSE
        ;;
    fmt)
        require_goimports
        gofmt -s -w $GO_FILES
        goimports -w $GO_FILES
        ;;
    fmt-check)
        require_goimports
        unformatted=$( (gofmt -s -l $GO_FILES; goimports -l $GO_FILES) | sort -u)
        if [ -n "$unformatted" ]; then
            echo "The following files are not formatted (run ./build.sh fmt):" >&2
            echo "$unformatted" >&2
            exit 1
        fi
        ;;
    *)
        echo "unknown command: $1 (expected build, fmt or fmt-check)" >&2
        exit 2
        ;;
esac
