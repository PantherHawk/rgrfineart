#!/bin/sh
# Build the spike into site/. Needs gleam, npm, and python3 with Pillow.
set -e
cd "$(dirname "$0")"
gleam build
npx -y esbuild@0.28.2 src/main.mjs --bundle --minify --format=esm --outfile=site/app.js
tmp=$(mktemp -d)
(cd "$tmp" && npm pack -q openseadragon@6.0.2 >/dev/null && tar xzf ./*.tgz)
cp "$tmp/package/build/openseadragon/openseadragon.min.js" site/
[ -d site/t ] || python3 -I tools/tiles.py site
