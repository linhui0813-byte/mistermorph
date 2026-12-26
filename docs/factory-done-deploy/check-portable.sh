#!/bin/sh
set -eu
cd "$(dirname "$0")"
case ${TMPDIR:?} in /*) ;; *) exit 2 ;; esac
home=$(mktemp -d "$TMPDIR/recovery.XXXXXXXX")
trap 'rm -rf "$home"' EXIT
env -i HOME="$home" PATH="$PATH" TMPDIR="$home" XDG_CACHE_HOME="$home/cache" \
    XDG_CONFIG_HOME="$home/config" XDG_DATA_HOME="$home/data" XDG_STATE_HOME="$home/state" \
    PYTHONDONTWRITEBYTECODE=1 CLANG_MODULE_CACHE_PATH="$home/clang" npm_config_cache="$home/npm" \
    /bin/sh -eu <<'CHECK'
python3 test_recovery.py -v
node test_host.mjs
CHECK
