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
# GOSUMDB stays at its default: switching toolchains (go.mod pins a patched
# release) verifies the toolchain module against the checksum database and
# refuses to run with it disabled. Module integrity is still pinned by go.sum.
unset GOSUMDB
export GOFLAGS="-mod=mod -buildvcs=false"

cd "$root"
exec go "$@"
