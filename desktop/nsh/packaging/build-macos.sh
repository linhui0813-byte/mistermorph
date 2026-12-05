#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
profile=debug
for arg in "$@"; do
  case "$arg" in
    --debug) profile=debug ;;
    --release) profile=release ;;
    -h|--help) echo 'Build MorphHui.app offline under desktop/nsh/target/rehearsal [--debug (default) | --release]'; exit 0 ;;
    *) echo "Unsupported rehearsal option: $arg (use --help)" >&2; exit 2 ;;
  esac
done
export PATH="$HOME/.cargo/bin:$HOME/.local/bin:$PATH" CARGO_NET_OFFLINE=true RUSTUP_AUTO_INSTALL=0
export CARGO_TARGET_DIR="$root/target" CARGO_INCREMENTAL=0 CARGO_PROFILE_DEV_DEBUG=0
out="$root/target/rehearsal/bin"
mkdir -p "$out"
python3 packaging/build-macos-backend.py "$out/morphhui-backend"
flags=(--locked --offline)
if [[ $profile == release ]]; then flags+=(--release); fi
MISTERMORPH_DESKTOP_VERSION="$(git describe --tags --abbrev=0 | sed 's/^v//')" cargo build "${flags[@]}"
cp "$CARGO_TARGET_DIR/$profile/MrMorph" "$out/MorphHui"
exec "$root/packaging/package-macos-rehearsal.sh"
