#!/usr/bin/env bash
# Build the shared Console without generating files in its working tree. nsh's module
# registry is private to this build, populated only from Cargo's verified local archive.
set -euo pipefail
repo=$(cd "$(dirname "$0")/../../.." && pwd)
out=${1:?bundle output directory required}
stage=$(mktemp -d "${TMPDIR:-/tmp}/morphhui-console.XXXXXX")
stage=$(cd "$stage" && pwd -P)
trap 'rm -rf "$stage"' EXIT
src=$repo/web/console-nsh
app=$stage/web/console-nsh
mkdir -p "$app/scripts" "$stage/assets"
for input in App.tsx host.js nsh.json nsh.lock theme.json tsconfig.json assets components lib pages; do
  cp -R "$src/$input" "$app/"
done
cp "$src/scripts/generate.mjs" "$app/scripts/"
cp -R "$repo/assets/config" "$stage/assets/"
"${NODE:-node}" "$app/scripts/generate.mjs"
export CARGO_HOME=${CARGO_HOME:-$HOME/.cargo} RUSTUP_HOME=${RUSTUP_HOME:-$HOME/.rustup}
export HOME=$stage/home CARGO_NET_OFFLINE=true RUSTUP_AUTO_INSTALL=0
unset CARGO_TARGET_DIR CARGO CARGO_MANIFEST_DIR CARGO_MANIFEST_PATH OUT_DIR CARGO_MAKEFLAGS
module=$HOME/.nsh/nshms/nsh-extra/0.8.0
mkdir -p "$module"
archive=("$CARGO_HOME"/registry/cache/index.crates.io-*/nsh-extra-0.8.0.crate)
expected=$("${NODE:-node}" -p 'JSON.parse(require("fs").readFileSync(process.argv[1])).packages.find(p => p.name === "nsh-extra" && p.version === "0.8.0").checksum' "$app/nsh.lock")
[[ -f ${archive[0]} && "sha256-$(shasum -a 256 "${archive[0]}" | cut -d' ' -f1)" == "$expected" ]] || { echo 'Missing locked nsh-extra crate in local Cargo cache' >&2; exit 1; }
tar -xzf "${archive[0]}" -C "$module" --strip-components 1
# Lock the staged app identity too; the capability list (including native Speech) is unchanged.
"${NODE:-node}" -e 'const fs=require("fs"), f=process.argv[1], app=JSON.parse(fs.readFileSync(f)); app.name="MorphHui Work"; app.id="io.github.linhui0813byte.morphhui.work"; fs.writeFileSync(f,JSON.stringify(app));' "$app/nsh.json"
# nsh generates a workspace for all supported hosts even though this command only
# needs its declaration probe. Resolve just that probe against the shell lockfile;
# do not fetch dependencies for unrelated platforms during a Mac rehearsal.
export MORPHHUI_CARGO=$(command -v cargo) MORPHHUI_SHELL_LOCK=$repo/desktop/nsh/Cargo.lock
mkdir -p "$stage/bin"
cp "$repo/desktop/nsh/packaging/describe-cargo.sh" "$stage/bin/cargo"
export PATH=$stage/bin:$PATH
export CARGO=$stage/bin/cargo
(cd "$app" && "${NSH:-nsh}" build --release -o "$out" .)
