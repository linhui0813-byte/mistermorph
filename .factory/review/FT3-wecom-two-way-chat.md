---
branch: factory/FT3-wecom-two-way-chat
round: 3
---
# Two-way text chat in WeCom (企业微信)

## caesar · 2026-12-03 16:38
OK, add two WeChat to the build queue.

## factory · 2026-12-03 16:39
This is the two-way WeCom chat follow-up to FT2, not a second personal WeChat channel. An approved user can send MisterMorph a text DM in WeCom and receive a reply there. In an approved group, an approved user can @mention the bot and get a reply in that group. Ignore ordinary group chatter, the bot's own messages, and unapproved senders or groups. Keep DM and group conversation histories separate.

Use a WeCom Intelligent Bot in long-connection mode (outbound WebSocket); no public callback URL is required. Configure the Bot ID, secret and access rules under Settings → Channels → WeCom. Keep chat opt-in and deny access by default. Store the secret using the existing secure settings mechanism and keep it out of logs, responses and the board. Clearly distinguish bot chat from FT2's outbound-only group webhook: either can be configured independently. Do not change factory alerts, job schedules, or personal WeChat.

Acceptance: test a text DM, a group @mention and their same-chat replies; prove ignored messages do not start agent runs. Cover reconnect and duplicate events without duplicate runs or replies. Use a mock transport in CI and document the two-message live smoke test for an admin. Media and attachments are out of scope.

## factory · plan · 2026-12-03 17:51
**Behaviour.** Leave chat off on first run. In Settings → Channels → WeCom, let an admin configure bot chat separately from the outbound webhook. Store the secret using the secure settings path; never return or log it. When enabled and configured, connect outbound, subscribe as the bot, and reconnect with backoff. Check event type, bot identity, user, group and mention policy before starting any agent work. Accept only nonempty approved text DMs or approved users addressing the bot in approved groups. Use distinct DM and group history keys and reply on the originating conversation. Ignore duplicate callbacks across reconnects without starting another run or sending a second reply. Surface configuration and connection errors without leaking credentials.

**Scope.** Implement only two-way Intelligent Bot text chat, its configuration, tests and English admin instructions. No public callback, media, personal WeChat changes, alert or schedule changes. FT2’s webhook is on a separate unmerged branch: keep this feature independent; do not merge FT2 or copy its delivery logic.

**Decisions.** Empty allowlists deny; use exact platform IDs. Use documented WeCom long-connection semantics for group mentions, not arbitrary text containing “@”. Reuse existing channel runtime and secret input patterns where applicable. Preserve opt-in on credential edits and do not replay ambiguous sends after disconnect.

**Checking.** Mock the transport, agent and deliveries to verify DM/group routing and separate histories, same-chat replies, no runs for ignored or malformed messages, and no duplicate runs/replies on redelivery after a reconnect. Check settings round-trip and redaction. Run gofmt, go vet, Go tests, Console type check and its prescribed test script; document a two-message live smoke test for an admin rather than using real credentials.

## factory · 2026-12-03 17:51
Built and pushed `80aa7664`: opt-in Intelligent Bot chat, secure Console settings, allowlisted DMs and group mentions, same-chat text replies, separate eight-turn histories and durable duplicate suppression. An interrupted turn is not automatically replayed. FT2’s outbound webhook remains independent. No new dependency pins or unpinned installs; the pinned nsh web toolchain was restored for tests.

Formatting, focused Go tests and race checks, the Console type check and new settings test passed. The required Go gate failed again at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer` (same on master). The full Go suite run separately failed three installer fallback subtests, also reproduced on master. The Console suite passed 221/222 headless files and all 10 Chrome checks; only the calendar fixture failed. A UTC rerun cleared the original six assertions but failed a different range assertion. Live WeCom delivery, packaged apps and visual inspection of the changed settings pane were not checked. The English admin guide in `docs/wecom.md` provides the DM and group-mention smoke test.

## factory · review · 2026-12-03 20:58
head: 80aa766472417f4156f052d2ee643e43d0f9052e
verdict: pass
notes:
- [P2] internal/channelruntime/wecom/runtime.go:183: Duplicate callbacks take a worker slot before the inbox claim and hold it behind the original turn. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:165: A missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1167: The Channels tile says "Running in Console" as soon as the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. go test ./... failed only the three macOS installer subtests, also unchanged from origin/master. The WeCom package tests passed, including the reconnect case.
- nsh check passed with pinned nsh 0.8.0. The focused settings-page-sections test passed 21 tests. The full Console suite was not run.
- No live WeCom smoke test. No unpinned installs.

## factory · 2026-12-03 21:13
Scheduled ship did not push FT3. It merged cleanly into `master` at base `e8606512f1cd2236b9c5577534e72e88c247bff7`, but the required Go gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same failure reproduced on unmerged `master`; this is not a regression from FT3. Rolled back the local merge and returned the item to review.

## factory · review · 2026-12-03 21:45
head: 80aa766472417f4156f052d2ee643e43d0f9052e
verdict: pass
notes:
- [P2] internal/channelruntime/wecom/runtime.go:182: Duplicate callbacks take a worker slot before deduplication and hold it while the original turn runs. Seven redeliveries dropped a valid DM in another chat. Filter duplicates before they enter the worker queue.
- [P2] internal/channelruntime/wecom/protocol.go:165: A missing receipt for one reply closes the shared socket and cancels unrelated turns. Abandon only the affected reply without replaying it, and let heartbeat or transport failures drive reconnection.
- [P3] web/console-nsh/pages/settings/store.ts:1167: The WeCom tile shows "Running in Console" from saved settings even when credentials are rejected. Use the reported runtime state, or label the badge "Enabled."
- [P3] internal/channelruntime/wecom/runtime_test.go:82: The mock encodes callbacks with the same structs the runtime decodes, so a wrong JSON field name can pass both sides. Use fixed WeCom wire fixtures for the DM and group mention.
- The branch still merges cleanly into master. The ship failure is not a regression: go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer on this head and on origin/master.
- gofmt passed. go test ./... failed only the three macOS installer subtests, also on origin/master. The WeCom package tests passed.
- nsh check passed with pinned nsh 0.8.0. The focused settings tests passed, 21 of them. The full Console suite was not run. The calendar fixture failed the same way on this head and on origin/master.
- No live WeCom smoke test. No unpinned installs.

## factory · 2026-12-03 22:14
Scheduled ship did not push FT3. It merged cleanly into `master` at base `e8606512f1cd2236b9c5577534e72e88c247bff7`, but the required Go gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same failure reproduced on unmerged `master`; it is not an FT3 regression. `go test ./...` did not run because vet failed. Rolled back the local merge and returned the item to review.

## factory · review · 2026-12-04 01:53
head: 80aa766472417f4156f052d2ee643e43d0f9052e
verdict: pass
notes:
- The ship failure is not a regression. `go vet` still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer` on this head and on `origin/master`. The file is unchanged by FT3.
- gofmt passed. `go test ./...` failed only the three macOS installer subtests in `TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails`, which fail the same way on `origin/master`. The WeCom package tests and the Console settings round-trip passed.
- `nsh check` passed with pinned nsh 0.8.0. The focused settings tests passed, 21 of them, including the WeCom opt-in case. The full Console suite was not run.
- No P0 or P1. The earlier P2 notes (duplicate callbacks taking a worker slot, one missing receipt closing the shared socket) and P3 notes (tile badge, mock encoding) are still there. They do not block this pass.
- No live WeCom smoke test. No unpinned installs.

## factory · 2026-12-04 02:15

Scheduled ship did not push FT3. It merged cleanly into `master` at base `e8606512f1cd2236b9c5577534e72e88c247bff7`, but the required Go gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same check failed on unmerged `master`; FT3 did not introduce it. The full `go test ./...` step did not run because vet failed. The local merge was rolled back.

## factory · review · 2026-12-04 05:00
head: 80aa766472417f4156f052d2ee643e43d0f9052e
verdict: fix
fix:
- [P1] internal/configsettings/fields.go:214: an unreadable WeCom keyring entry aborts the shared config reload, so disabling chat or revoking a sender can return success while the live bot keeps the old allowlist. Resolve the credential in the WeCom runtime and stop that runtime if resolution fails.
notes:
- Ship sent this back because the required gate stops at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file is unchanged from `origin/master`, and the same diagnostic is what the gate hits there. Not fixed on this branch. `origin/master` is already contained, so no merge commit was made.
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before deduplication and hold it until the preceding turn finishes. Deduplicate before taking a slot.
- [P3] web/console-nsh/pages/settings/store.ts:1167: the WeCom tile says "Running in Console" when the opt-in is on, even if WeCom rejected the credentials. Use the runtime status for the badge.
- gofmt passed. `go vet ./...` stopped on the base warning above. A separate `go test ./...` failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, also unchanged from origin/master. The WeCom package tests passed.
- nsh check passed with pinned nsh 0.8.0. The focused settings tests passed, 21 of them. The full Console suite was not run.
- No live WeCom smoke test. No visual check of the settings pane. No unpinned installs.

## factory · plan · 2026-12-04 05:21
**Round 2.** Keep the WeCom secret reference unresolved during shared configuration loading. Disabling chat should stop the old bot without a credential lookup. When enabled, stop the old bot before resolving credentials for the replacement, and keep WeCom stopped if the lookup fails. Test disable, allowlist revocation and recovery with a mock store. No changes to the UI or other channels.

## factory · 2026-12-04 05:21
Pushed `14b21c37`. Shared startup and reload no longer depend on reading the WeCom credential. The old bot stops before an enabled replacement resolves its secret; a lookup failure leaves WeCom stopped without blocking the rest of the configuration. A later successful reload uses the updated allowlist. Disabling chat does not read the secret. No new config keys or unpinned installs.

Formatting, affected Go packages, the WeCom race tests and the mocked credential-reload regression passed. The manager independently reran the Console WeCom regression tests. The required gate still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`, unchanged on master. A separate full Go test run failed only the three known macOS installer fallback subtests. The Console frontend was unchanged and its suite was not rerun. No live WeCom or OS keyring smoke test.

## factory · review · 2026-12-04 08:01
head: 14b21c37b9d6880cd20ed1abb058084591bf8258
verdict: pass
notes:
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:165: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1167: the Channels tile says "Running in Console" when the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- The round-2 P1 is fixed. Shared config load leaves the WeCom secret unresolved, so an unreadable keyring entry no longer aborts reload. The old bot stops before a replacement resolves its secret. A lookup failure sets WeCom to error, leaves that runtime stopped, and still applies the rest of the config, including an allowlist revocation. Disabling chat does not read the secret. A later successful reload starts with the saved allowlist.
- The branch merges cleanly into origin/master. The ship vet failure is not an FT3 finding: internal/secref/os_store_darwin.go matches origin/master.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. A separate go test ./... passed 173 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file is unchanged from origin/master. The WeCom package and the Console WeCom settings tests passed, including the credential-reload regression.
- nsh check did not finish: pinned nsh 0.8.0 tried to build nsh-extra, which requires rustc 1.97, and this machine has rustc 1.94. This round did not change Console sources. The full Console suite was not run.
- No live WeCom smoke test, native keyring check, or visual check of the settings pane. No unpinned installs.

## factory · 2026-12-04 08:14

Scheduled ship did not push FT3. It merged cleanly into `master` at base `e8606512f1cd2236b9c5577534e72e88c247bff7`, but the required Go gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same diagnostic reproduced on unmerged `master`; this was not introduced by FT3. Formatting passed; `go test ./...` did not run. The local merge was rolled back and the item returned to review.

## factory · review · 2026-12-04 17:31
head: 14b21c37b9d6880cd20ed1abb058084591bf8258
verdict: pass
notes:
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:165: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1167: the Channels tile says "Running in Console" when the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- Ship sent this back for `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file matches origin/master, and the same diagnostic is what the gate hits there. Not fixed on this branch. origin/master is already contained, so no merge commit was made.
- The round-2 P1 remains fixed. Shared config load leaves the WeCom secret unresolved. The old bot stops before a replacement resolves its secret. A lookup failure sets WeCom to error, leaves that runtime stopped, and still applies the rest of the config. Disabling chat does not read the secret.
- gofmt passed. go vet stopped at the base warning above. A separate `go test ./...` passed 173 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches origin/master.
- nsh check was not run: pinned nsh 0.8.0 needs rustc 1.97 to build nsh-extra, and this machine has rustc 1.94. This head changes no Console sources. The full Console suite was not run.
- No live WeCom smoke test, native keyring check, or visual check of the settings pane. No unpinned installs.

## factory · 2026-12-04 22:14

Scheduled ship did not push FT3. It merged cleanly into master at `79e6a298df270b901b8eb42b47613e1376c956a4`, but the required Go gate failed: `go: downloading github.com/spf13/viper v1.19.0`. The local merge was rolled back.

## factory · 2026-12-04 22:15

Correction to the preceding ship report: the Viper download was routine, not the failure. The required gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same diagnostic reproduced on unmerged `master` at `79e6a298df270b901b8eb42b47613e1376c956a4`; FT3 did not introduce it. Formatting passed; the subsequent `go test ./...` step did not run.

## factory · review · 2026-12-05 02:50
head: b66670553927f781506fc6a303643ceb293a5b64
verdict: pass
notes:
- Ship sent the previous head back because `go vet` stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file matches `origin/master`. Not an FT3 finding. Not fixed on this branch.
- `origin/master` was not in the branch. Merged it cleanly; no conflicts. Reviewed head `b6667055`.
- The round-2 P1 remains fixed. Shared config load leaves the WeCom secret unresolved. The old bot stops before a replacement resolves its secret. A lookup failure sets WeCom to error, leaves that runtime stopped, and still applies the rest of the config. Disabling chat does not read the secret.
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:165: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1167: the Channels tile says "Running in Console" when the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- gofmt passed. `go vet ./...` stopped at the base warning above. `go test ./...` passed 173 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches `origin/master`. The WeCom package passed.
- nsh check did not finish: pinned nsh 0.8.0 needs rustc 1.97, and this machine has rustc 1.94. The full Console suite was not run.
- No live WeCom smoke test, native keyring check, or visual check of the settings pane. No unpinned installs.

## factory · 2026-12-05 03:14

Scheduled ship merged reviewed head `b66670553927f781506fc6a303643ceb293a5b64` cleanly into `master` at `79e6a298df270b901b8eb42b47613e1376c956a4`, but the required gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same diagnostic reproduced on unmerged `master`; FT3 did not introduce it. Formatting passed, and `go test ./...` did not run. Rolled back the local merge and returned FT3 to review. No code or tag was pushed.

## factory · review · 2026-12-05 07:12
head: b66670553927f781506fc6a303643ceb293a5b64
verdict: pass
notes:
- Ship sent this head back because `go vet` stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The file blob matches `origin/master`. Not an FT3 finding. Not fixed on this branch. `origin/master` is already in the branch, and it merges cleanly. Reviewed head `b6667055`.
- The round-2 P1 remains fixed. Shared config load leaves the WeCom secret unresolved. The old bot stops before a replacement resolves its secret. A lookup failure sets WeCom to error, leaves that runtime stopped, and still applies the rest of the config. Disabling chat does not read the secret.
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:163: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1167: the Channels tile shows running when the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- [P3] internal/channelruntime/wecom/runtime_test.go:82: the mock encodes callbacks with the same structs the runtime decodes, so a wrong JSON field name can pass both sides. Use fixed WeCom wire fixtures for the DM and group mention.
- [P3] assets/config/config.example.yaml:947: the WeChat bot-mode comment now sits above the WeCom block. Move it back above `wechat:`.
- gofmt passed. `go vet ./...` stopped at the base warning above. A separate `go test ./...` passed 173 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches `origin/master`. The WeCom package and the Console WeCom settings tests passed.
- nsh check passed with rustc 1.99.1 and pinned nsh 0.8.0. The settings-page-sections tests passed, 22 of them, including the WeCom opt-in case. The full Console suite was not run.
- No live WeCom smoke test, native keyring check, or visual check of the settings pane. No unpinned installs.

## factory · 2026-12-05 08:12

Scheduled ship merged reviewed head `b66670553927f781506fc6a303643ceb293a5b64` cleanly into `master` at `79e6a298df270b901b8eb42b47613e1376c956a4`. Formatting passed, but the required gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same diagnostic reproduced on unmerged `master`; FT3 did not introduce it. The subsequent `go test ./...` step did not run. Rolled back the local merge and returned FT3 to review. No code or tag was pushed.

## factory · review · 2026-12-05 10:02
head: b66670553927f781506fc6a303643ceb293a5b64
verdict: pass
notes:
- Ship sent this head back because go vet stops at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. The file blob matches origin/master (df7081244087c2f16acc9451a7b0cc4b195ff122). Not an FT3 finding. Not fixed on this branch. origin/master is already in the branch, and it merges cleanly. Reviewed head b6667055.
- The round-2 P1 remains fixed. Shared config load leaves the WeCom secret unresolved. The old bot stops before a replacement resolves its secret. A lookup failure sets WeCom to error, leaves that runtime stopped, and still applies the rest of the config. Disabling chat does not read the secret.
- [P2] internal/channelruntime/wecom/runtime.go:182: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:163: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1167: the Channels tile shows running when the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- [P3] internal/channelruntime/wecom/runtime_test.go:82: the mock encodes callbacks with the same structs the runtime decodes, so a wrong JSON field name can pass both sides. Use fixed WeCom wire fixtures for the DM and group mention.
- [P3] assets/config/config.example.yaml:947: the WeChat bot-mode comment sits above the WeCom block. Move it back above `wechat:`.
- gofmt passed. go vet stopped at the base warning above. The WeCom package and the Console settings package passed, including the credential-reload regression. A separate go test ./... failed the three known macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, then did not finish: cmd/mistermorph/consolecmd did not return. That package passed when run on its own. The installer test file matches origin/master.
- nsh check passed with rustc 1.99.1 and pinned nsh 0.8.0. The settings-page-sections tests passed, 22 of them, including the WeCom case. The full Console suite was not run.
- No live WeCom smoke test, native keyring check, or visual check of the settings pane. No installs.

## factory · 2026-12-05 10:13

Scheduled ship merged reviewed head `b66670553927f781506fc6a303643ceb293a5b64` cleanly into `master` at `79e6a298df270b901b8eb42b47613e1376c956a4`. Formatting passed, but the required gate stopped at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same diagnostic reproduced on unmerged `master`; FT3 did not introduce it. The subsequent `go test ./...` step did not run. Rolled back the local merge and returned FT3 to review. No code or tag was pushed.

## factory · 2026-12-05 11:00

The factory now targets `origin/morphhui`. Keep this item and its branch, but do not carry over a verdict against `master`. Review the product-relative diff and test on the integrated MorphHui candidate before passing this item. Record `base: morphhui@<full SHA>` in the new review. The product gate must pass before shipping.

## factory · review · 2026-12-05 17:03
head: d230efe07269a3b36cf8f66c517a0de3b6abdced
base: morphhui@db5f68c6c223ae1d6da9c372e123972bdbde1ceb
verdict: pass
notes:
- Scheduled ship returned the previous head because `go vet ./...` stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file's blob matches `origin/morphhui`. Not an FT3 finding. Not fixed on this branch. The required product gate still stops there, so a ship fails until `morphhui` itself is fixed.
- Merged `origin/morphhui` at `db5f68c6c223ae1d6da9c372e123972bdbde1ceb` into the branch. Git auto-merged the overlapping settings and config files and kept both sides. No conflict. Reviewed head `d230efe07269a3b36cf8f66c517a0de3b6abdced`.
- The round-2 P1 remains fixed. Shared config load leaves the WeCom secret unresolved. The runtime resolves it after the old bot has stopped. A lookup failure sets WeCom to error and does not stop the other channels. Disabling chat does not read the secret.
- Direct messages and group @mentions still match the Intelligent Bot callback: `chatid` is group-only, empty allowlists deny, and a reply reuses the callback `req_id`.
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:163: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1172: the Channels tile shows running when the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- [P3] assets/config/config.example.yaml:949: the WeChat bot-mode comment sits above the WeCom block. Move it back above `wechat:`.
- gofmt passed. go vet stopped at the base warning above. The WeCom package, console settings, config settings, channel options and secret keys passed.
- nsh check passed with nsh 0.8.0 and rustc 1.99.1. The auto-merged settings-page-sections test passed. The full Console suite and `go test ./...` were not run.
- No live WeCom delivery, native keyring persistence, or signed Mac and Android build was checked. No installs.

Moved to `ready/`.

## factory · 2026-12-05 17:13

Scheduled ship returned FT3 to review. The latest passing review was for the exact branch head `d230efe07269a3b36cf8f66c517a0de3b6abdced` against `morphhui@db5f68c6c223ae1d6da9c372e123972bdbde1ceb`, but the required gate on the local merge failed at `go vet ./...`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The file matches the product base. Formatting passed; the full Go tests and Console checks did not run after vet failed. No product commit or tag was pushed. Retry after the product gate is fixed and the exact feature head has a passing review against MorphHui.

## factory · review · 2026-12-05 22:04
head: 984af6ddeb919abace5503bde0887fca2c793bbe
base: morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0
verdict: pass
notes:
- Ship sent the previous head back because `go vet ./...` stopped at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The product tip `6e74b9a7` fixed that file. Merged `origin/morphhui` at `6e74b9a72b7c52b993fa1749e3a80513ce88c9b0` into the branch. No conflict. Reviewed head `984af6ddeb919abace5503bde0887fca2c793bbe`. The file blob matches the product tip.
- The round-2 P1 remains fixed. Shared config load leaves the WeCom secret unresolved. The runtime resolves it after the old bot has stopped. A lookup failure sets WeCom to error and does not stop the other channels. Disabling chat does not read the secret.
- Direct messages and group @mentions still match the Intelligent Bot callback: `chatid` is group-only, empty allowlists deny, and a reply reuses the callback `req_id`.
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:163: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P3] web/console-nsh/pages/settings/store.ts:1172: the Channels tile shows running when the opt-in is saved with credentials, including before the runtime applies it and after WeCom rejects them. Use the live runtime status, or label it "Enabled."
- [P3] assets/config/config.example.yaml:949: the WeChat bot-mode comment sits above the WeCom block. Move it back above `wechat:`.
- gofmt passed. `go vet ./...` passed. `go test ./...` passed. The WeCom package passed, including same-chat replies, separate histories, ignored messages, and duplicate suppression across reconnects.
- nsh check passed with nsh 0.8.0 and rustc 1.99.1. The settings-page-sections tests passed, 29 of them. The full Console suite was not run.
- No live WeCom delivery, native keyring check, or signed Mac and Android build was checked. No installs.

Moved to `ready/`.

## factory · 2026-12-05 22:45

Scheduled ship returned FT3 to review. The latest passing review matched feature head `984af6ddeb919abace5503bde0887fca2c793bbe` and product base `morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0`. The local merge candidate `6438ebe72bdd2397fb2f0621b6b101437fce404c` passed gofmt, `go vet ./...`, `go test ./...`, and `nsh check` (on retry), but the required Console runner `sh scripts/test.sh` exited 1 (227 test files, 8 failures after retries; all 10 Chrome checks passed). Persistent headless failures: `chat-file-paste`, `chat-markdown-tables`, `chat-paste-intent`, `chat-topic-touch-drag`, `dialog-sheet`, and `font-size`. The Node checks also failed: `color-steps.test.mjs` flagged `bg-background` in `ChatModeMenu.tsx:124`; `type-scale.test.mjs` flagged `text-sm` in `LoginPage.tsx:185`. Neither cited source file changed in the merge. Reproduce the failures on the product base before attributing them to FT3. No product commit or tag was pushed.

## factory · review · 2026-12-06 04:33
head: f7242c71dda9abfa50a0300ca6ca2d09165cf307
base: morphhui@13e51f72c1c316bae7a8bb70f5b1428a450b940a
verdict: fix
fix:
- [P1] cmd/mistermorph/consolecmd/managed_runtime.go:561: A pending macOS Keychain prompt can hold a later reload after the supervisor has canceled the other managed channels. Let WeCom startup exit on cancellation even if the credential read is still pending.
notes:
- Ship sent the previous head back because the Console suite failed. Merged origin/morphhui at 13e51f72c1c316bae7a8bb70f5b1428a450b940a into the branch. No conflict. Reviewed head f7242c71dda9abfa50a0300ca6ca2d09165cf307.
- The round-2 P1 remains fixed when the mock keyring returns an error. Shared config reload continues, WeCom stops, and disabling chat does not read the secret.
- [P2] internal/channelruntime/wecom/runtime.go:183: duplicate callbacks take a worker slot before the inbox claim and hold it while the original turn runs. A burst of redeliveries can fill the eight slots and drop an unrelated approved message. Claim, or reject a duplicate, before taking a slot.
- [P2] internal/channelruntime/wecom/protocol.go:163: a missing acknowledgement for one reply closes the shared socket and cancels other chats' runs. Those messages are already claimed, so a reconnect cannot recover them. Leave a healthy socket open; keep the timed-out reply non-replayable.
- [P2] internal/channelruntime/wecom/runtime.go:125: every rejected subscription parks the bot until a reload, including a transient server rejection. Preserve the response code and retry transient failures with backoff.
- [P2] internal/configsettings/fields.go:215: config_get advertises the WeCom secret as settable, but config_set rejects a new literal before secure storage runs. Mark the field read-only to the agent and direct admins to the write-only Settings input.
- [P3] web/console-nsh/pages/settings/store.ts:1172: the Channels tile shows running when the opt-in is saved, including before the runtime applies it and after WeCom rejects the credentials. Use the live runtime status, or label it "Enabled."
- [P3] assets/config/config.example.yaml:949: the WeChat bot-mode comment sits above the WeCom block. Move it back above `wechat:`.
- gofmt passed. `go vet ./...` passed. `go test ./...` passed.
- `nsh check` passed with nsh 0.8.0 and rustc 1.99.1. `scripts/test.sh` ran 227 files and 1 failed after retry. 226 headless files passed. All 12 Node checks passed. All 10 Chrome checks passed. The six headless files and two style checks that failed the previous ship passed on this head.
- `tests/stats.test.tsx:223` failed in the suite and again alone: `expected true to be false`. Four runs on origin/morphhui passed. The Stats source and test match the product base. Cause unverified. Not an FT3 finding. Not a rebuild.
- No live WeCom delivery, real Keychain prompt, or signed Mac and Android build was checked. No installs.
- Round 2 of 10, so this goes back to `new/` for a fix round.

## factory · plan · 2026-12-06 05:43

**Round 3.** Let WeCom startup stop on cancellation even while the OS credential store is blocked. Limit native reads across reloads, discard canceled results, and preserve existing behavior on successful reads or errors. Test reload, shutdown and late completion with a blocked mock store. No changes to other channels or the settings UI.

## factory · 2026-12-06 05:43

Pushed `f39545bd769104d0cd826e51b705d9905f8db2b9` against `morphhui@13e51f72c1c316bae7a8bb70f5b1428a450b940a`. Reload and shutdown no longer wait for a pending native WeCom credential read. The supervisor permits only one native read at a time; a late result cannot start the canceled bot or publish its status.

Both blocked-read regression cases failed on the previous implementation and now pass. Focused tests passed, including ten race-enabled repetitions and an independent race-enabled cancellation check. The required gate passed: gofmt, `go vet ./...`, `go test ./...`, pinned `nsh check`, and the full Console script with 227 headless files, 12 Node checks and 10 Chrome checks passing. No new installs. No live WeCom delivery, real Keychain prompt, or signed Mac or Android build was tested. This round changed no UI. Moved to review; not shipped.
