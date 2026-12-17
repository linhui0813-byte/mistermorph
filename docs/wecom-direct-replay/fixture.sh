#!/usr/bin/env bash
# From the repository root, print the path of a fresh, uncorrected test export.
set -euo pipefail
export GIT_NO_LAZY_FETCH=1
base=5de10b8cc9ba7f2400fc398fdb06534bae95a1ea
split=a2a685957a63a9f89dd2bb2125c3db69970516cd
docs=$PWD/docs
root=$(mktemp -d "${TMPDIR:?set TMPDIR to an isolated absolute directory}/tmp.XXXXXXXXXX")
git archive "$base" | tar -x -C "$root"

python3 - "$root/internal/wecom" "$split" <<'PY'
from pathlib import Path
import subprocess
import sys

directory = Path(sys.argv[1])


def donor(file):
    return subprocess.check_output(
        ["git", "show", sys.argv[2] + ":internal/wecom/" + file], text=True)


def unique(text, marker):
    if text.count(marker) != 1:
        raise SystemExit("Unexpected source around " + marker)
    return text.index(marker)


def between(text, start, end):
    return text[unique(text, start):unique(text, end)]


def line(text, marker):
    start = unique(text, marker)
    return text[start:text.index("\n", start) + 1]


state = directory / "state.go"
original, fork = state.read_text(), donor(state.name)
field = line(original, "\tReceipts ")
original = original.replace(field, field + line(fork, "\tDirectReceipts "))
end = "func (state *installationState) enqueueText("
state.write_text(original.replace(
    between(original, "// Keep the original bot-scoped", end),
    between(fork, "func (state *installationState) pruneReceipts(", end)))

chat = directory / "confirmed_chat.go"
original, fork = chat.read_text(), donor(chat.name)
limit = line(original, "\tmaxChatReceipts ")
original = original.replace(limit, limit + line(fork, "\tmaxDirectReceipts "))
# Retain the custom snapshot's entire limited-mode path, including Chrome.
limited = between(original, "\t\tif err := state.reserveMessage(", "\t\t// A pause may")
direct = between(fork, "\t\tif full {\n\t\t\t// Direct owner IDs", "\t\t} else {\n\t\t\tif err := state.reserveMessage(")
chat.write_text(original.replace(limited, direct + "\t\t} else {\n" + limited + "\t\t}\n"))

# Keep the pause assertion, but check the split store for the full-mode ID.
pause = directory / "console_pause_test.go"
original = pause.read_text()
marker = "state.Receipts[messageReceipt(state.Key, q)]"
unique(original, marker)
pause.write_text(original.replace(marker, marker.replace("Receipts", "DirectReceipts")))
PY

(
    cd "$root"
    # The snapshot also has one unaligned table in a language test.
    gofmt -w internal/wecom/{state,confirmed_chat,console_pause_test}.go \
        cmd/mistermorph/consolecmd/wecom_language_test.go
    git apply --check "$docs/wecom-direct-followups.patch"
    git apply "$docs/wecom-direct-followups.patch"
    cp "$docs/wecom-direct-replay/replay_test.go.txt" internal/wecom/direct_replay_test.go
)
printf '%s\n' "$root"
