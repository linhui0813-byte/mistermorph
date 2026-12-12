#!/usr/bin/env bash
# Package the committed tree without changing the shared desktop/web manifest.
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
fs.writeFileSync(path, JSON.stringify(app, null, 2) + '\n');
JS
MORPH_ANDROID_LABEL='Morph Hui' "$app/scripts/build-android.sh" "$@"
