#!/usr/bin/env bash
set -euo pipefail
echo "MorphHui declaration harness: $*" >&2
# Only the private, generated workspace used by `nsh build` for the declarations.
if [[ $* == *' -p nsh-app-nsh-extra-describe'* ]]; then
  for arg in "$@"; do
    if [[ ( $arg == */.nsh/rust/Cargo.toml && $arg -ef .nsh/rust/Cargo.toml ) || $arg == "$HOME"/.nsh/builds/*/Cargo.toml ]]; then
      sed -i '' 's/^members = .*/members = ["hack", "describe"]/' "$arg"
      cp "$MORPHHUI_SHELL_LOCK" "${arg%/*}/Cargo.lock"
    fi
  done
fi
exec "$MORPHHUI_CARGO" "$@"
