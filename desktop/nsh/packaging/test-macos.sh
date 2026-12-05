#!/usr/bin/env bash
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
export PATH="$HOME/.cargo/bin:$HOME/.local/bin:$PATH" CARGO_NET_OFFLINE=true RUSTUP_AUTO_INSTALL=0
export CARGO_TARGET_DIR="$root/target" CARGO_INCREMENTAL=0 CARGO_PROFILE_DEV_DEBUG=0
stage=$(mktemp -d "${TMPDIR:-/tmp}/morphhui-tests.XXXXXX")
stage=$(cd "$stage" && pwd -P)
trap 'rm -rf "$stage"' EXIT
export MISTERMORPH_DESKTOP_VERSION="$(git describe --tags --abbrev=0 | sed 's/^v//')"
cargo test --locked --offline --no-run --message-format=json-render-diagnostics > "$stage/products"
python3 - "$stage/products" <<'PY' > "$stage/tests"
import sys,json
for line in open(sys.argv[1]):
    msg=json.loads(line)
    if msg.get('executable') and msg.get('profile', {}).get('test'):
        print(msg['executable'])
PY
mkdir -p "$stage/home" "$stage/tmp"
policy='(version 1)(allow default)(deny network-outbound (remote ip "*:*"))(allow network-outbound (remote ip "localhost:*"))'
while IFS= read -r test; do
  env -i HOME="$stage/home" TMPDIR="$stage/tmp" PATH="$PATH" /usr/bin/sandbox-exec -p "$policy" "$test" --test-threads=1
done < "$stage/tests"
