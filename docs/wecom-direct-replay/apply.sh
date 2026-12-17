#!/usr/bin/env bash
# Apply only to the verified public fixture, after FT271. No index or commits.
set -euo pipefail
patch=$PWD/docs/wecom-direct-replay.patch
cd "${1:?expected the path printed by fixture.sh}"

check_source() {
    if [[ $(gofmt "$1" | git hash-object --stdin) != "$2" ]]; then
        echo "Unexpected split-store fixture in $1. Stop for source review." >&2
        exit 1
    fi
}

check_source internal/wecom/state.go 09b1556882b18ae3f0d58774dbb54b65c7537887
check_source internal/wecom/confirmed_chat.go 12a34d1f8556213f784a005f5d628b2b6bfe4c71
git apply --check "$patch"
git apply "$patch"
