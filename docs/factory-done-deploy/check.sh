#!/bin/sh
set -eu
cd "$(dirname "$0")"
case ${TMPDIR:?} in /*) ;; *) exit 2 ;; esac
sh check-portable.sh
home=$(mktemp -d "$TMPDIR/rollout.XXXXXXXX")
trap 'rm -rf "$home"' EXIT
env -i HOME="$home" PATH="$PATH" TMPDIR="$home" XDG_CACHE_HOME="$home/cache" \
    XDG_CONFIG_HOME="$home/config" XDG_DATA_HOME="$home/data" XDG_STATE_HOME="$home/state" \
    PYTHONDONTWRITEBYTECODE=1 CLANG_MODULE_CACHE_PATH="$home/clang" npm_config_cache="$home/npm" \
    REF="${1:-$TMPDIR/factory/reference}" /bin/sh -eu <<'CHECK'
mkdir -p "$HOME/plugin/scripts" "$HOME/plugin/canvas"
cp "$REF/scripts/canvas.py" "$REF/scripts/board.py" "$REF/scripts/run_gate.py" rollout.py "$HOME/plugin/scripts/"
cp "$REF/canvas/index.html" "$HOME/plugin/canvas/"
(cd "$HOME/plugin" && git apply --check -) < integration.patch
(cd "$HOME/plugin" && git apply -) < integration.patch
python3 test_rollout.py -v
python3 test_canvas.py
node test_canvas.js "$HOME/plugin/canvas/index.html"
CHECK
