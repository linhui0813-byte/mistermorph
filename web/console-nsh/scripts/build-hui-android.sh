#!/usr/bin/env bash
# Package the committed tree without changing the shared desktop/web manifest.
# VERSION is the upstream base. MORPH_HUI_VERSION_CODE is an independent install counter.
# Use the same signing options as build-android.sh; output paths must be absolute.
set -euo pipefail
root=$(cd "$(dirname "$0")/../../.." && pwd)
tree=$(mktemp -d)
trap 'rm -rf "$tree"' EXIT
git -C "$root" archive HEAD web/console-nsh assets | tar -xf - -C "$tree"
app="$tree/web/console-nsh"
node --input-type=module - "$app/nsh.json" <<'JS'
import fs from 'node:fs';
const path = process.argv[2];
const app = JSON.parse(fs.readFileSync(path, 'utf8'));
if (app.id !== 'com.mistermorph.console') throw new Error('unexpected base app ID');
app.id = 'com.mistermorph.console.hui';
const version = (process.env.VERSION || '').replace(/^v/, '');
const code = process.env.MORPH_HUI_VERSION_CODE || '';
if (process.env.VERSION || code) {
  if (!/^(?:0|[1-9]\d{0,8})(?:\.(?:0|[1-9]\d{0,8})){2}$/.test(version))
    throw new Error('Set VERSION to the upstream base X.Y.Z');
  if (!/^[1-9]\d{0,9}$/.test(code) || Number(code) > 2100000000)
    throw new Error('Set MORPH_HUI_VERSION_CODE to a new positive Android build number');
  app.version = version;
  app.build = Number(code);
}
fs.writeFileSync(path, JSON.stringify(app, null, 2) + '\n');
JS
# Use this private manifest; the regular VERSION override would derive a different code.
unset VERSION
MORPH_ANDROID_LABEL='Morph Hui' "$app/scripts/build-android.sh" "$@"
