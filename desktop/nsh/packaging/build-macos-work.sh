#!/bin/bash
set -eu
cd "$(dirname "$0")/.."
mkdir -p target/work/bin
export PATH="$HOME/.cargo/bin:$HOME/.local/bin:/opt/homebrew/bin:$PATH" CARGO_NET_OFFLINE=true RUSTUP_AUTO_INSTALL=0 CARGO_INCREMENTAL=0 CARGO_TARGET_DIR="$PWD/target" CARGO_BUILD_JOBS=6 CARGO_PROFILE_RELEASE_LTO=false CARGO_PROFILE_RELEASE_OPT_LEVEL=2
python3 packaging/build-macos-backend.py "$PWD/target/work/bin/morphhui-backend"
MISTERMORPH_DESKTOP_VERSION="$(git describe --tags --abbrev=0 | sed 's/^v//')-work" cargo build --locked --offline --release
cp "$CARGO_TARGET_DIR/release/MrMorph" "$PWD/target/work/bin/MorphHui"
exec packaging/package-macos-work.sh "${1:?numeric build number required}"
