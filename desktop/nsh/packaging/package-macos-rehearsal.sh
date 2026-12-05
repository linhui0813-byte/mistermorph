#!/usr/bin/env bash
# Local rehearsal only. Never sign with a real identity, install, notarize or publish.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
out="$root/target/rehearsal"
bin="$out/bin"
version=$(git -C "$root" describe --tags --abbrev=0 | sed 's/^v//')
[[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo 'Expected a numeric upstream version' >&2; exit 1; }
build=${MORPHHUI_REHEARSAL_BUILD:-1}
[[ $build =~ ^[1-9][0-9]{0,3}$ ]] || { echo 'Expected a positive numeric build number below 10000' >&2; exit 1; }
for binary in MorphHui morphhui-backend; do
  [[ -x "$bin/$binary" && -f "$bin/$binary" && ! -L "$bin/$binary" ]] || { echo "Missing rehearsal $binary" >&2; exit 1; }
done
stage=$(mktemp -d "$out/package.XXXXXX")
trap 'rm -rf "$stage"' EXIT
app="$stage/MorphHui.app"
mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
cp -R "$root/packaging/icons/macos" "$stage/MorphHui.iconset"
iconutil -c icns "$stage/MorphHui.iconset" -o "$app/Contents/Resources/MorphHui.icns"
cp "$bin/MorphHui" "$bin/morphhui-backend" "$app/Contents/MacOS/"
cat > "$app/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
<key>CFBundleIdentifier</key><string>io.github.linhui0813byte.morphhui</string>
<key>CFBundleName</key><string>MorphHui</string>
<key>CFBundleDisplayName</key><string>MorphHui</string>
<key>CFBundleExecutable</key><string>MorphHui</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>$version</string>
<key>CFBundleVersion</key><string>$build</string>
<key>CFBundleIconFile</key><string>MorphHui.icns</string>
<key>NSHighResolutionCapable</key><true/>
<key>NSMicrophoneUsageDescription</key><string>MorphHui records voice input when you use the microphone.</string>
<key>NSSpeechRecognitionUsageDescription</key><string>MorphHui can recognize speech you choose to record.</string>
</dict></plist>
EOF
plutil -lint "$app/Contents/Info.plist"
codesign --force --timestamp=none --sign - "$app/Contents/MacOS/morphhui-backend"
codesign --force --timestamp=none --sign - "$app"
codesign --verify --deep --strict "$app"
# Replace only this worktree's rehearsal output after verification succeeds.
rm -rf "$out/MorphHui.app"
mv "$app" "$out/MorphHui.app"
printf 'Built %s\n' "$out/MorphHui.app"
