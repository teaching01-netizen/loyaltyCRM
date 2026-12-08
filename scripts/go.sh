#!/usr/bin/env bash
# Go with its module and build caches in a temp folder.
#
# The default GOPATH is outside the sandbox this project runs in, so every go
# command needs these. Keeping them in $TMPDIR also keeps the project tree
# clean: a module cache inside the repo is 40 MB of other people's source.
#
# Usage: ./scripts/go.sh build ./...   |   ./scripts/go.sh test ./...
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cache="${TMPDIR:-/tmp}/checkin-go"

export GOPATH="$cache/gopath"
export GOMODCACHE="$cache/gopath/pkg/mod"
export GOCACHE="$cache/build"
export GOSUMDB=off
export GOFLAGS="-mod=mod -buildvcs=false"

cd "$root"
exec go "$@"
