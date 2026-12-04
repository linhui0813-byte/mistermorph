#!/bin/bash
# Local standalone channel. No ad hoc fallback, no trust changes or upstream update manifest.
set -euo pipefail
cd "$(dirname "$0")/.."
version=$(git describe --tags --abbrev=0 | sed 's/^v//'); build=${1:?numeric build number required}
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ && $build =~ ^[1-9][0-9]{0,3}$ ]] || exit 2
id=io.github.linhui0813byte.morphhui.work
# Public certificate fingerprint; rotation is a separate reviewed migration, not a new build key.
leaf=A2435782D43972F737F98684B57A916BEEF7B058
kc="$HOME/Library/Keychains/login.keychain-db"
req="designated => identifier \"$id\" and certificate leaf = H\"$leaf\""
out=$PWD/target/work; dest="$out/$build/MorphHui Work.app"
mkdir -p "${dest%/*}"; [[ ! -e "$dest" && ! -L "$dest" ]] || { echo "build already exists" >&2; exit 1; }
stage=$(mktemp -d "$out/package.XXXXXX"); trap 'rm -rf "$stage"' EXIT
app="$stage/MorphHui Work.app"; c="$app/Contents"; mkdir -p "$c/MacOS" "$c/Resources/licenses"
cp "$out/bin/MorphHui" "$out/bin/morphhui-backend" "$c/MacOS/"
cp -R packaging/icons/macos "$stage/MorphHui.iconset"; iconutil -c icns "$stage/MorphHui.iconset" -o "$c/Resources/MorphHui.icns"
git -C ../.. ls-files | grep -E '(^|/|[.-])(LICENSE|NOTICE\.md)$' | while IFS= read -r path; do mkdir -p "$c/Resources/licenses/$(dirname "$path")"; cp "../../$path" "$c/Resources/licenses/$path"; done
python3 - "$c/Info.plist" "$id" "$version" "$build" <<'PY'
import sys,plistlib
p,i,v,b=sys.argv[1:]; d=dict(CFBundleIdentifier=i,CFBundleName='MorphHui Work',CFBundleDisplayName='MorphHui Work',CFBundleExecutable='MorphHui',CFBundlePackageType='APPL',CFBundleShortVersionString=v,CFBundleVersion=b,CFBundleIconFile='MorphHui.icns',NSHighResolutionCapable=True,NSMicrophoneUsageDescription='MorphHui records audio when you use the microphone.',NSSpeechRecognitionUsageDescription='MorphHui can recognize speech you choose to record.');open(p,'wb').write(plistlib.dumps(d))
PY
args=(--force --sign "$leaf" --keychain "$kc" --options runtime --timestamp=none)
codesign "${args[@]}" --identifier "$id.backend" --requirements "=designated => identifier \"$id.backend\" and certificate leaf = H\"$leaf\"" "$c/MacOS/morphhui-backend"
codesign "${args[@]}" --requirements "=$req" "$app"
codesign --verify --deep --strict -R="identifier \"$id\" and certificate leaf = H\"$leaf\"" "$app"
mv "$app" "$dest"; printf '%s\n' "$dest"
