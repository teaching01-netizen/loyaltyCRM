#!/usr/bin/env bash
# Regenerate the release SBOMs into sbom/ (CycloneDX JSON): one command,
# pinned tool versions, no credentials. Run before publishing a release
# artifact; CI runs the same script and uploads sbom/ as an artifact.
#
#   ./scripts/sbom.sh
#
# Go: cyclonedx-gomod `app` against the api binary's module graph, with the
# standard library included so the toolchain version is part of the record.
# Web: cyclonedx-npm against web/package-lock.json (npm's own `npm sbom`
# currently fails on this lockfile with EINVALIDPURLTYPE, hence the tool).
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
out="$root/sbom"
mkdir -p "$out"

cd "$root"
./scripts/go.sh run github.com/CycloneDX/cyclonedx-gomod/cmd/cyclonedx-gomod@v1.12.0 \
  app -json -std -main ./cmd/api -output "$out/go.cdx.json" .

cd "$root/web"
npx -y @cyclonedx/cyclonedx-npm@7.0.1 --package-lock-only --output-file "$out/web.cdx.json" --ignore-npm-errors

echo "SBOMs written: $out/go.cdx.json $out/web.cdx.json"
