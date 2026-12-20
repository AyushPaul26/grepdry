#!/usr/bin/env bash
# Rebuilds the minified TypeScript parser embedded in the grepdry binary.
# Usage: scripts/update-typescript.sh [typescript-version]
set -euo pipefail

ts_version="${1:-6}"
out="$(cd "$(dirname "$0")/.." && pwd)/internal/extract"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
cd "$work"

npm init -y >/dev/null
npm install --silent --ignore-scripts "typescript@$ts_version" esbuild@0.25
npx esbuild node_modules/typescript/lib/typescript.js \
  --minify --platform=node --format=cjs --legal-comments=none --outfile=typescript.cjs
gzip -9 -n -c typescript.cjs > "$out/typescript.cjs.gz"

{
  echo "grepdry embeds a minified copy of the TypeScript compiler, version $(node -p 'require("typescript/package.json").version')."
  echo "Its license and third-party notices follow."
  echo
  cat node_modules/typescript/LICENSE.txt
  echo
  cat node_modules/typescript/ThirdPartyNoticeText.txt
} > "$out/../../THIRD_PARTY_LICENSES"
