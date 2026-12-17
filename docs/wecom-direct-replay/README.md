# FT276 · Replay protection for FT271 direct follow-ups

[The add-on](../wecom-direct-replay.patch) changes only direct Console
admission in `internal/wecom/confirmed_chat.go` and `internal/wecom/state.go`.
It applies **after** [FT271](../wecom-direct-followups.patch) on the split-store
fixture below. Keep the original FT271 patch unchanged for its single-store
target. Neither FT273 nor proactive messaging is part of this change.

**Verification limit.** The private v0.3.197 integration was unavailable.
These results cover a synthetic public combination only. Exact source review,
application and test runs against the intended integration remain open.

## Reproduce offline

Use a local repository containing the following public objects. The scripts
require Bash, Git, tar, Python 3, Go 1.25.5 and a populated module cache.
Run from the repository root with an isolated test home and writable temporary
directory. No checkout, service, credentials or live connection is required.

| Input | Git revision |
| --- | --- |
| Factory base | `92a2c460ed00e00f59ddd00a4677d73710cb2924` |
| Original FT271 patch | `8675f468575d3edb61b1f9bb034b46901a6b56f4` |
| Custom snapshot exported with `git archive` | `5de10b8cc9ba7f2400fc398fdb06534bae95a1ea` |
| Split-store code read with `git show` | `a2a685957a63a9f89dd2bb2125c3db69970516cd` |

[fixture.sh](fixture.sh) adds only the donor's `DirectReceipts` field,
`maxDirectReceipts`, `pruneReceipts`, `hasReceipt`, `reserveMessage`,
`reserveDirectMessage` and the full-mode call to it. The custom non-full
branch, revision fence, consent and other state stay in place. In the export
only, the pause test checks the permanent map for the direct message, and
gofmt aligns a pre-existing table in `wecom_language_test.go`. The script then
applies FT271 and copies [the regression tests](replay_test.go.txt) into
`internal/wecom/direct_replay_test.go`.

```sh
export GOPROXY=off GOTOOLCHAIN=local GOWORK=off
export GOFLAGS="${GOFLAGS:-} -mod=readonly"
fixture=$(bash docs/wecom-direct-replay/fixture.sh) || exit 1
(cd "$fixture" && go test -count=3 -run '^TestDirectReplay' ./internal/wecom)
```

Expect assertion failures before applying the add-on. Check that the callback
case writes a second status frame and the restart case reports an unexpected
Console launch. A build or dependency failure does not reproduce either bug.

```sh
bash docs/wecom-direct-replay/apply.sh "$fixture" || exit 1
(
  cd "$fixture" || exit 1
  go test -count=3 ./internal/wecom ./cmd/mistermorph/consolecmd \
    -run 'TestDirectReplay|TestRequestGate|TestDirectFollow|TestConsoleDirectTopic|TestConsoleRevocation|TestConsolePauseDuringReceive|TestConsolePrivateGate|TestWeComConsole|TestWeComChatHasNoTools'
  go test -race -count=1 ./internal/wecom
  go test -race -count=1 ./cmd/mistermorph/consolecmd -run '^TestWeCom'
  test -z "$(gofmt -l .)" && go vet ./... && go test ./...
)
```

[apply.sh](apply.sh) compares the two gofmt-normalized **public fixture**
files with their recorded Git blob IDs and runs `git apply --check` before
writing. Stop on any mismatch. A different integration needs independent
review of the split store, migration, quota, authenticated full-mode branch,
pause ordering and commit-before-start contract. Patch context alone cannot
verify them. The add-on SHA-256 is
`9ed4f0f457f6de781537508828829f03411b64c6bac8f3fa91f088a2ad52c6d8`.

## Admission and evidence

FT271 wrote a year-9999 callback receipt into the temporary map. The next
message reservation moved it into the permanent map, where the old callback
check missed it. In the opposite direction, duplicate message handling
returned before recording the new callback.

The add-on reserves both fingerprints under the existing store lock after
authorization and before the pause check, owner grant or side reply.
Only a fresh pair can proceed. A matching prior task from any connection
also suppresses work. A replay commits its unseen partner, so changing the
other ID again cannot create a fresh pair after restart or task cleanup.
An exact permanent repeat needs no write.

Migration runs before quota accounting. Each missing permanent key costs
one of 32,768 slots. A fresh pair needs two. A matching live temporary
receipt blocks work and gains permanent protection without changing its
existing expiry. The 8,192-entry confirmed budget stays independent.
Overflow rolls back the transaction, including migration. A failed commit
cannot launch work or send a reply. No receipt is evicted to admit work.

| Synthetic check | Before | After |
| --- | --- | --- |
| Changed message ID, same status callback | Second reply in 3/3 runs | Silent |
| Restart, status callback reused for work | Unexpected launch in 3/3 | Silent |
| Same message, new callback, then new message | Unexpected launch in 3/3 | Both partners consumed |
| One direct slot left, fresh pair | Reply in 3/3 | No write, reply or task |
| One slot left, one migrated partner | Incorrect storage or reply | Last slot consumed without work |

The focused suite passed three times after the fix. A fresh export was
then checked independently with a separate test home for each package.
Formatting, `go vet ./...` and `go test ./...` passed on the Factory tree
and the patched public fixture (179 packages with tests each). The full
WeCom race suite passed on both. The Console WeCom race tests also passed
on the fixture, including the shortcut and proxy cases. Earlier sandbox
runs blocked local test sockets; the reruns allowed local test sockets
and used no live WeCom account.

The focused run also exercises a held monitor, prompt receipt, contextual
status, a tool-free side answer, conflict refusal, approval wait, timeout,
late and missing ACKs, one attributed final, disconnect, revocation,
re-pairing, pause races and write failure. The fake socket and request gate
check the existing stream and deadline rules. On a controlled tenant and
device, separately verify receipt visibility, stream replacement and lifetime,
approval display, reconnection and exactly one final on the original request.
No device trial or deployment was performed.
