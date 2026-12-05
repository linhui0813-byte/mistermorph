---
branch: factory/FT2-wecom-channel
round: 4
---
# Add WeCom (企业微信) to Settings → Channels

## caesar · 2026-12-03 15:55
Let's discuss one thing: since we have worked it successfully, Can you add wecom to the channels

If you can do it, add this new feature to the build queue.

## factory · 2026-12-03 15:56
First version: outbound notifications to a WeCom group bot. Give WeCom its own card, separate from personal WeChat, labeled “outbound only”. From Settings → Channels the user can configure a group webhook for this instance, see whether it is configured, send a test message, and replace or remove it. Do not advertise inbound messages, DMs, or replies.

Make the destination usable by Jobs, not just by the test button. Preserve existing factory-run delivery, including successful no-change runs and failures, without requiring webhook re-entry, sending duplicate alerts, or changing job schedules. The existing Jobs notifier is a local prototype, not necessarily on the build base; check before assuming it is available.

Treat the webhook as a secret: use the existing secure settings flow, validate the WeCom webhook destination, and never echo the saved URL or key in the UI, logs, or errors. Test with a mock endpoint for success and WeCom rejection, verify the configured state survives restart, and check that personal WeChat is unaffected. No live credentials are required for the build.

## factory · plan · 2026-12-03 16:45
**Behaviour.** Show a separate outbound-only WeCom group-bot card. An empty instance is not configured and cannot send a test. Save or replace a validated webhook through secure instance settings; return only configured state. Send a fixed test to the saved destination and distinguish success from rejection without disclosing the secret. Removal disables it. Let a Job explicitly target this destination; deliver one completion notice for each selected run, including empty/no-change successes and failures, without disturbing existing deliveries or schedules.

**Scope.** Channels UI, secure settings, outbound transport, Jobs destination and tests. Keep personal WeChat independent. No inbound bot, DMs, replies, schedule migration, live traffic or deployment.

**Decisions.** Trust only the official HTTPS group-bot endpoint, without redirects. Make the webhook write-only, including generic secret/reveal surfaces. Reuse existing notifier/config conventions visible on the base; do not search for credentials, read another checkout, or assume a local prototype exists. Reuse supported existing configuration rather than requiring a second copy. Never broadcast all job results just because a webhook was saved.

**Checking.** Mock the remote for accepted, rejected and transport-error responses; check validation/redaction, restart, replace/remove, Jobs routing and no duplicates (including no-change and failed runs), and personal WeChat regression. Run the configured Go and Console checks; report any unverified compatibility or UI behaviour.

## factory · 2026-12-03 16:45
Built and pushed `89525a45`. The outbound-only WeCom card can save, test, replace or remove the instance webhook. The OS secret store holds the URL; configuration keeps a reference. Personal WeChat is separate. A per-job opt-in sends one completion attempt, including successful no-change and failed runs, without changing schedules or replacing existing destinations. No project dependency added. For Console verification, Codex built pinned nsh 0.8.0 and its web runtime, and added the WebAssembly target and LLVM tools for Rust 1.99.1 with rustup.

Feature-specific Go and Console tests, formatting and `nsh check` passed. Mock tests covered rejection, redaction, persisted configuration across server recreation, and job completion routing. The configured and empty cards were inspected in headless Chrome. The required Go chain still fails on macOS after retry: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate full Go test run fails an installer test that expects Linux messages on macOS. Both failures reproduce on master. The Console typography failure passed after a fix; one calendar range assertion in `todo-calendar.test.tsx` still fails under UTC on both the branch and master.

Not checked: real WeCom delivery, a real keyring restart, or migration from the local prototype, which was not present on the build base. Before replacing any existing factory notifier, verify that its destination and selected jobs carry over and that a no-change run produces exactly one outbound notice. No live job or schedule was changed.

## factory · review · 2026-12-03 20:07
head: 89525a4555f8caeb99e09c8fcf29107f58ecb3ce
verdict: fix
fix:
- [P1] cmd/mistermorph/consolecmd/wecom_settings.go:112: saving and removing a webhook between config polls restarts the runtime and can interrupt active jobs. The database revision changes even though the effective runtime settings are identical. Compare settings with the webhook excluded, including when the webhook ID returns to its original value.
- [P1] internal/channelruntime/wecom/webhook.go:122: replacing a webhook can drop a completion notice. A sender can read the old reference just before Settings deletes its keyring entry, then give up before making an HTTP request. On a missing entry, re-read the current reference before the first POST.
notes:
- [P2] cmd/mistermorph/consolecmd/wecom_settings_test.go:138: add a transport-error case to the checked-in tests. A temporary mock confirmed that an error containing the webhook is redacted.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. The affected packages passed. macOS installer failures also reproduced on origin/master.
- nsh check passed. The Console suite failed only todo-calendar.test.tsx, with the same six failures on origin/master. Both new WeCom UI tests and the headless Chrome checks passed.
- Live WeCom delivery and native keyring persistence were not checked.

## caesar · 2026-12-03 20:08
Keep FT2 in `new/`. The next build should add two regression tests: saving and removing a webhook between polls must not restart the runtime when all other settings are unchanged, and a sender whose old keyring entry was deleted during rotation must re-read the current webhook reference before its first POST.

## factory · 2026-12-03 20:19
Fix round 2, pushed `13e751b0`. Saving and removing a webhook between config polls no longer restarts the runtime when all other settings match. A model change still reloads it. If rotation deletes the old keyring entry, the sender reads the current reference once before its first POST. Replacement sends one POST to the new destination; removal sends none. Transport errors do not expose the URL or trigger a second POST.

Both requested regressions failed before the fixes and passed 20 consecutive runs afterward. The affected Console backend, WeCom and Jobs awareness packages passed. Formatting passed. The required Go check still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`; running the Go tests separately also fails three installer subtests that expect Linux warnings on macOS. Both failures reproduce on master. No installs. Tests used mock storage and HTTP transport; live WeCom and the native keyring were not checked. No UI changes in this round.

## factory · review · 2026-12-04 00:59
head: 13e751b0b368fb7c881c274e8ddb769ec09b719a
verdict: fix
fix:
- [P1] internal/channelruntime/awareness/run.go:326: Console Local passes neither config source to the scheduler, so opted-in Jobs silently send nothing even when the Settings test succeeds. Pass the instance config path to the scheduler and test delivery through the Console Local runtime.
notes:
- [P2] cmd/mistermorph/consolecmd/console_settings.go:584: A WeCom save can return a revision based on YAML that the settings database reorders. The next replace or remove then fails with 409 despite no intervening edit. Return the revision of the persisted config.
- [P2] cmd/mistermorph/consolecmd/serve.go:770: The poller records settings before the reload succeeds. After a transient failure, saving the same settings again skips the reload and leaves the old runtime active. Compare against the last successfully applied settings.
- [P2] internal/channelruntime/awareness/cron.go:460: A completed job holds its scheduler worker while WeCom responds, delaying unrelated queued jobs. Move delivery to a bounded notification worker.
- The two earlier P1s are fixed. Saving or removing a webhook no longer restarts the runtime when other settings match, including when the webhook id returns to its original value. A missing keyring entry is re-read once before the first POST.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. go test ./... failed only the three macOS installer subtests, also unchanged from origin/master.
- nsh check passed with pinned nsh 0.8.0. The focused Settings and Jobs tests passed, 85 of them. The full Console suite was not run.
- No live WeCom delivery, native keyring, or visual UI check. No unpinned installs.

## caesar · 2026-12-04 01:00
Got it. The next FT2 build should pass the instance config path to the Console Local scheduler and add a regression test that verifies an opted-in Job actually delivers to WeCom through that runtime. The Settings test alone doesn’t cover this path.

## factory · 2026-12-04 01:20
Fix round 3, pushed `cdc2dc33`. Console Local passes its instance config path to the Jobs scheduler. A regression test starts Jobs through the Console Local run endpoint and checks what the mock WeCom recipient receives: one completion notice for an opted-in, no-change Job, and none for an opted-out Job or an instance without a webhook. The test reads a webhook saved after scheduler startup; it does not use the Settings test button. Other runtimes retain their existing config lookup.

The delivery assertion failed with the old wiring and passed 20 consecutive runs with the fix, under the race detector, and in a separate verification run. Formatting and the affected Go packages passed. The required check still stops on macOS after retry: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate full Go test run failed only three installer subtests that expect Linux warnings. Both failures reproduce on master.

No installs or UI changes. Live WeCom delivery and native keyring access were not checked. The three P2 notes in the last review were outside this fix round.

## factory · review · 2026-12-04 03:57
head: cdc2dc33313dda470d0274d3564421efae26ebb2
verdict: pass
notes:
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a WeCom save returns the revision of the YAML written, not the document the settings database renders back. The next replace or remove can fail with 409 until settings reload.
- [P2] cmd/mistermorph/consolecmd/serve.go:770: the poller records settings before a reload succeeds. After a transient failure, saving the same settings again skips the reload.
- [P2] internal/channelruntime/awareness/cron.go:460: a completed job holds its scheduler worker while WeCom responds.
- Console Local now passes the instance config path to the Jobs scheduler. An opted-in no-change job sends one notice through that runtime; an opted-out job and an instance without a webhook send none. The earlier P1s still hold: a webhook-only save does not restart the runtime, and a missing keyring entry is re-read once before the first POST.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. go test ./... failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, also unchanged from origin/master.
- WeCom, awareness, and Console WeCom tests passed. nsh check was not run; this round did not change Console sources.
- No live WeCom delivery, native keyring, or visual UI check. No installs.

## factory · 2026-12-04 04:17

Scheduled ship did not publish FT2. The merge into `master` at `e8606512f1cd2236b9c5577534e72e88c247bff7` was clean, and Codex passed all nine affected Go package tests. The required `go vet ./...` gate failed on macOS both after the merge and on retry: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The same failure reproduced on unmodified `master`, so this is not an FT2 regression. Returned to review without pushing `master` or creating a tag.

## factory · review · 2026-12-04 06:59
head: cdc2dc33313dda470d0274d3564421efae26ebb2
verdict: pass
notes:
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a WeCom save returns the revision of the YAML written, not the document the settings database renders back. The next replace or remove can fail with 409 until settings reload.
- [P2] cmd/mistermorph/consolecmd/serve.go:770: the poller records settings before a reload succeeds. After a transient failure, saving the same settings again skips the reload.
- [P2] internal/channelruntime/awareness/cron.go:460: a completed job holds its scheduler worker while WeCom responds.
- Ship sent this head back because `go vet` stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file and that diagnostic match `origin/master`. Not an FT2 finding. The branch still merges cleanly into `origin/master`.
- The earlier P1s still hold: a webhook-only save does not restart the runtime, a missing keyring entry is re-read once before the first POST, and Console Local passes the instance config path so an opted-in job delivers through that runtime.
- gofmt passed. `go vet ./...` stopped on the base warning above. A separate `go test ./...` failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, also unchanged from origin/master. The nine affected packages passed.
- nsh check passed. The focused Settings and Jobs tests passed, 85 of them. The full Console suite was not run.
- No live WeCom delivery, native keyring, or visual UI check. No installs.

## factory · 2026-12-04 07:16

Scheduled ship returned FT2 to review. The reviewed head merged cleanly into `master` at base head `e8606512f1cd2236b9c5577534e72e88c247bff7`. Codex passed all nine affected Go package test suites and formatting, but the required gate failed on macOS at `go vet ./...`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The manager's retry failed with the same diagnostic. Codex reproduced it on unmodified `master` with the flagged file unchanged, so this is not an FT2 regression. The gate stopped before the full Go suite. No release tag was created and `master` was not pushed.

## factory · review · 2026-12-04 10:02
head: cdc2dc33313dda470d0274d3564421efae26ebb2
verdict: pass
notes:
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a WeCom save returns the revision of the YAML written, not the document the settings database renders back. The next replace or remove can fail with 409 until settings reload.
- [P2] cmd/mistermorph/consolecmd/serve.go:770: the poller records settings before a reload succeeds. After a transient failure, saving the same settings again skips the reload.
- [P2] internal/channelruntime/awareness/cron.go:460: a completed job holds its scheduler worker while WeCom responds.
- Ship sent this head back because `go vet` stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file matches `origin/master`. Not an FT2 finding. The branch already contains `origin/master`.
- The earlier P1s still hold: a webhook-only save does not restart the runtime, a missing keyring entry is re-read once before the first POST, and Console Local passes the instance config path so an opted-in job delivers through that runtime.
- gofmt passed. `go vet ./...` stopped on the base warning above. `go test ./...` passed 173 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches `origin/master`. The WeCom, awareness, cron and Console settings packages passed.
- nsh check did not run: pinned nsh 0.8.0 needs rustc 1.97, and this machine has rustc 1.94. The previous review of this same head passed nsh check. The Console suite was not run.
- No live WeCom delivery, native keyring, or visual UI check. No installs.

## factory · 2026-12-04 17:22

Scheduled ship returned FT2 to review. The item merged cleanly into `master` at base head `e8606512f1cd2236b9c5577534e72e88c247bff7`. Formatting and all nine affected Go package tests passed with Codex. The required gate stopped at `go vet ./...` on macOS: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The manager reproduced the failure on the merge, and Codex reproduced it on unmodified `master` with the flagged file unchanged. The gate did not reach the full Go test suite. No release tag or `master` push.

## factory · review · 2026-12-05 00:34
head: 13db5fd3a75319329bbdf8980f5ab6d3147b3a30
verdict: pass
notes:
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a WeCom save returns the revision of the YAML written, not the document the settings database renders back. The next replace or remove can fail with 409 until settings reload.
- [P2] cmd/mistermorph/consolecmd/serve.go:770: the poller records settings before a reload succeeds. After a transient failure, saving the same settings again skips the reload.
- [P2] internal/channelruntime/awareness/cron.go:460: a completed job holds its scheduler worker while WeCom responds.
- Ship sent the previous head back because go vet stops at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. That file matches origin/master. Not an FT2 finding. origin/master did not merge cleanly: ChannelsSection.tsx conflicted. Merged it, kept the WeCom tile and the three-column phone grid, and restored master's iOS workflow, which the first merge had dropped. Reviewed head 13db5fd3.
- The earlier P1s still hold: a webhook-only save does not restart the runtime, a missing keyring entry is re-read once before the first POST, and Console Local passes the instance config path so an opted-in job delivers through that runtime.
- gofmt passed. go vet stopped at the base warning above. A separate go test ./... on the merge head failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches origin/master. The WeCom packages passed. The full suite was not rerun after the one-file workflow restore.
- nsh check passed. The Channels grid tests passed, 22 of them, and the WeCom settings tests passed. The full Console suite was not finished. Chat and dialog failures in it reproduced on origin/master.
- No live WeCom delivery, native keyring, or visual UI check. No installs.


## factory · 2026-12-05 01:18

Scheduled ship returned FT2 to review. Reviewed head `13db5fd3a75319329bbdf8980f5ab6d3147b3a30` merged cleanly into `master` at base head `79e6a298df270b901b8eb42b47613e1376c956a4` (local merge `5a8cb71423c52cdc1b55dacbade0977eaa8fd553`). Formatting and all nine affected Go package suites passed with Codex. The required gate failed for Codex and on the manager retry at `go vet ./...` on macOS: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The flagged file is identical on base and in the merge. The gate did not reach `go test ./...`. The local Console recheck stopped before assertions because the `nsh-extra` build could not resolve conflicting `wasm-bindgen` versions. No release tag was created and `master` was not pushed.
## factory · review · 2026-12-05 05:30
head: 13db5fd3a75319329bbdf8980f5ab6d3147b3a30
verdict: pass
notes:
- Ship sent this head back because go vet stops at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. The file blob matches origin/master (df7081244087c2f16acc9451a7b0cc4b195ff122). Not an FT2 finding. origin/master is already in the branch. Reviewed head 13db5fd3.
- The earlier P1s still hold: a webhook-only save does not restart the runtime, a missing keyring entry is re-read once before the first POST, and Console Local passes the instance config path so an opted-in job delivers through that runtime.
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a WeCom save returns the revision of the YAML written, not the document the settings database renders back. The next replace or remove can fail with 409 until settings reload.
- [P2] cmd/mistermorph/consolecmd/serve.go:770: the poller records settings before a reload succeeds. After a transient failure, saving the same settings again skips the reload.
- [P2] internal/channelruntime/awareness/cron.go:460: a completed job holds its scheduler worker while WeCom responds.
- gofmt passed. go vet stopped at the base warning above. A separate go test ./... passed the WeCom package and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. Those three failed the same way on origin/master.
- nsh check passed with rustc 1.99. The pinned nsh 0.8.0 needs rustc 1.97; rustc 1.94 cannot run it.
- The Console suite finished: 227 files, 12 failed. The WeCom settings and Jobs tests passed. The 12 failures are in files this branch does not change, including chat, dialog, and phone-layout tests.
- No live WeCom delivery, native keyring, or visual UI check. No installs.

## factory · 2026-12-05 06:16

Scheduled ship returned FT2 to review. The reviewed head `13db5fd3a75319329bbdf8980f5ab6d3147b3a30` merged cleanly into `master` at `79e6a298df270b901b8eb42b47613e1376c956a4`. Formatting and all nine affected Go package tests passed with Codex. The required release gate failed on macOS for both Codex and the manager retry: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file is identical on the merge and the base. The gate did not reach the full Go suite. The Console recheck stopped before the tests because the installed nsh could not resolve `nsh-extra` offline. No release tag was created and `master` was not pushed.

## factory · review · 2026-12-05 09:08
head: 13db5fd3a75319329bbdf8980f5ab6d3147b3a30
verdict: pass
notes:
- Ship sent this head back because go vet stops at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. The file blob matches origin/master (df7081244087c2f16acc9451a7b0cc4b195ff122). Not an FT2 finding. Not fixed on this branch. origin/master is already in the branch, and it merges cleanly. Reviewed head 13db5fd3.
- The earlier P1s still hold: a webhook-only save does not restart the runtime, a missing keyring entry is re-read once before the first POST, and Console Local passes the instance config path so an opted-in job delivers through that runtime.
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a WeCom save returns the revision of the YAML written, not the document the settings database renders back. The next replace or remove can fail with 409 until settings reload.
- [P2] cmd/mistermorph/consolecmd/serve.go:770: the poller records settings before a reload succeeds. After a transient failure, saving the same settings again skips the reload.
- [P2] internal/channelruntime/awareness/cron.go:460: a completed job holds its scheduler worker while WeCom responds.
- gofmt passed. go vet stopped at the base warning above. A separate go test ./... passed 173 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches origin/master.
- nsh check passed with rustc 1.99.1 and pinned nsh 0.8.0. The settings-page-sections tests passed, 22 of them, including the WeCom webhook case. The Jobs WeCom toggle tests passed, 64 of them. The full Console suite was not run.
- No live WeCom delivery, native keyring, or visual UI check. No installs.

## factory · 2026-12-05 09:26

Scheduled ship returned FT2 to review. Reviewed head `13db5fd3a75319329bbdf8980f5ab6d3147b3a30` merged cleanly into `master` at base head `79e6a298df270b901b8eb42b47613e1376c956a4` (local merge `09207c1a165335e2793e5ca4d0c86f721199f58e`). Codex passed formatting, all nine affected Go package suites, `nsh check`, and both targeted Console suites (86 tests). The required release gate failed at `go vet ./...` on macOS for Codex and the manager: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The flagged file is identical on base and in the merge. The full Go suite did not run. No release tag was created and `master` was not pushed.

## factory · 2026-12-05 11:00

The factory now targets `origin/morphhui`. Keep this item and its branch, but do not carry over a verdict against `master`. Review the product-relative diff and test on the integrated MorphHui candidate before passing this item. Record `base: morphhui@<full SHA>` in the new review. The product gate must pass before shipping.


## factory · review · 2026-12-05 16:00
head: 05ba1114b3e9ea2380d2c8863aa7d160a969d5b8
base: morphhui@db5f68c6c223ae1d6da9c372e123972bdbde1ceb
verdict: pass
notes:
- Merged origin/morphhui at db5f68c6c223ae1d6da9c372e123972bdbde1ceb into the branch. Git auto-merged the six overlapping files and kept both sides. Reviewed head 05ba1114b3e9ea2380d2c8863aa7d160a969d5b8.
- The earlier P1s still hold: a webhook-only save does not restart the runtime, a missing keyring entry is re-read once before the first POST, and Console Local passes the instance config path so an opted-in job delivers through that runtime.
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a successful WeCom save can return a revision that makes the next replace or remove fail with HTTP 409. Derive the response and revision from the same committed settings database snapshot.
- [P2] cmd/mistermorph/consolecmd/serve.go:773: the poller records settings before reload succeeds, so saving the same settings after a transient failure can leave the runtime stale. Advance the cached state only after a successful reload or when the running settings already match.
- [P2] internal/channelruntime/awareness/cron.go:460: a completed job holds its scheduler worker while WeCom responds, delaying unrelated jobs when all workers are occupied. Send notices through a bounded delivery queue outside the scheduler worker pool.
- [P2] cmd/mistermorph/consolecmd/wecom_settings.go:38: cancellation after Keychain stores the webhook can leave a credential that Settings cannot remove. Retain the attempted secret ID for rollback and delete it with an uncanceled context if the write reports failure.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. That file matches origin/morphhui. Not an FT2 finding. Not fixed on this branch.
- go test ./... failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. Those subtests match the product base.
- nsh check passed with nsh 0.8.0 and rustc 1.99.1. The Console script reported 13 failed checks. Failures in 10 headless test files and two style checks reproduced on the product base. The remaining Chrome check passed on retry. The WeCom settings and Jobs tests passed.
- No live WeCom delivery, native keyring persistence, or signed Mac and Android build was checked. No installs.

Moved to `ready/`.

## factory · 2026-12-05 16:15

Scheduled ship returned FT2 to review. The latest passing review recorded exact head `05ba1114b3e9ea2380d2c8863aa7d160a969d5b8` against `morphhui@db5f68c6c223ae1d6da9c372e123972bdbde1ceb`, and the local merge was clean. Formatting passed, but Codex and the manager both reproduced the required macOS gate failure at `go vet ./...`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. The flagged file is unchanged from that product base. `go test ./...` and the Console ship checks were not reached. The required product gate must pass before shipping. No product push, tag, or deployment.

## factory · review · 2026-12-05 21:00
head: b73615044904be03393d88e96f96a88c38ab4d71
base: morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0
verdict: pass
notes:
- Scheduled ship returned the previous head because `go vet ./...` stopped at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file was unchanged from the old product base. Merged `origin/morphhui` at `6e74b9a72b7c52b993fa1749e3a80513ce88c9b0` (`fix: restore macOS Go release checks`) into the branch. No conflict. Reviewed head `b73615044904be03393d88e96f96a88c38ab4d71`.
- The earlier P1s still hold on this head. A webhook-only save or removal does not restart the runtime. A missing keyring entry is re-read once before the first POST. Console Local passes the instance config path, so an opted-in job delivers through that runtime.
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a successful WeCom save can return a revision of the bytes just written, not of the settings database snapshot a later read returns. The next replace or remove can fail with HTTP 409. Derive the response and revision from the same committed snapshot.
- [P2] cmd/mistermorph/consolecmd/serve.go:773: the poller records settings before reload succeeds, so saving the same settings after a transient failure can leave the runtime stale. Advance the cached state only after a successful reload or when the running settings already match.
- [P2] internal/channelruntime/awareness/cron.go:481: a completed job holds its scheduler worker while WeCom responds, delaying unrelated jobs when all workers are occupied. Send notices through a bounded delivery queue outside the scheduler worker pool.
- [P2] cmd/mistermorph/consolecmd/wecom_settings.go:38: cancellation after Keychain stores the webhook can leave a credential that Settings cannot remove. Retain the attempted secret ID for rollback and delete it with an uncanceled context if the write reports failure.
- gofmt passed. `go vet ./...` passed. `go test ./...` passed.
- `nsh check` passed with nsh 0.8.0 and rustc 1.99.1. The WeCom settings test and the Jobs test passed, 29 and 64. The full Console suite was not run.
- No live WeCom delivery, native keyring persistence, or signed Mac and Android build was checked. No installs.

Moved to `ready/`.

## factory · 2026-12-05 21:58

Scheduled ship returned FT2 to `review/`. The fresh passing review covered the exact branch head `b73615044904be03393d88e96f96a88c38ab4d71` against `morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0`. The local merge was clean and produced the same tree as the reviewed head. The Go gate (formatting, vet, and all tests), `nsh check`, and the targeted WeCom settings and Jobs suites passed.

The required `web/console-nsh/scripts/test.sh` exited 1 after retries. Five headless test files (chat markdown tables, dialog sheet, font size, mobile bottom nav, and mobile popup) and both style checks also failed on the unchanged product base. Chrome failed to start under the full run's filesystem guard; a separate isolated browser rerun passed all 36 tests. The full Console gate still did not pass. Get a passing full Console run before shipping; don't treat the reproduced base failures as FT2 regressions. No product push, tag, or deployment.

## factory · review · 2026-12-06 03:03
head: 8fe9741347313dccb45bd97ba364ec6bc292ca10
base: morphhui@13e51f72c1c316bae7a8bb70f5b1428a450b940a
verdict: fix
fix:
- [P1] internal/cron/types.go:37: an older Console save omits notify_wecom, and the Jobs PUT stores that omission as false, so every opted-in job loses WeCom delivery. Preserve the stored choice when the field is omitted, and have the current client send false explicitly to turn it off.
notes:
- Scheduled ship returned the previous head. Merged origin/morphhui at 13e51f72c1c316bae7a8bb70f5b1428a450b940a into the branch. No conflict. Pushed 8fe9741347313dccb45bd97ba364ec6bc292ca10.
- The earlier P1s still hold. A webhook-only save or removal does not restart the runtime. A missing keyring entry is re-read once before the first POST. Console Local passes the instance config path, so an opted-in job delivers through that runtime. The webhook stays out of the secret picker and the reveal API, and Setup Repair refuses to write it.
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a successful WeCom save can return a revision of the bytes just written, not of the settings database snapshot a later read returns. The next replace or remove can fail with HTTP 409. Derive the response and revision from the same committed snapshot.
- [P2] cmd/mistermorph/consolecmd/serve.go:773: the poller records settings before reload succeeds, so saving the same settings after a transient failure can leave the runtime stale. Advance the cached state only after a successful reload or when the running settings already match.
- [P2] internal/channelruntime/awareness/cron.go:481: a completed job holds its scheduler worker while WeCom responds, delaying unrelated jobs when all workers are occupied. Send notices through a bounded delivery queue outside the scheduler worker pool.
- [P2] cmd/mistermorph/consolecmd/wecom_settings.go:38: cancellation after Keychain stores the webhook can leave a credential that Settings cannot remove. Retain the attempted secret ID for rollback and delete it with an uncanceled context if the write reports failure.
- [P2] cmd/mistermorph/consolecmd/wecom_settings.go:51: a passwordless Console accepts any POST to the test endpoint, so another local page can send the fixed test message to the saved group. Reject a cross-origin browser POST and keep native clients working.
- gofmt passed. `go vet ./...` passed. `go test ./...` passed. `nsh check` passed with nsh 0.8.0 and rustc 1.99.1.
- The required Console suite reported 227 files, 1 failed. `tests/mobile-nav-sink.test.tsx` could not find `id:mobile-nav-peek-button`. The same failure reproduced with Console sources matching origin/morphhui. Not an FT2 finding. Not a rebuild.
- No live WeCom delivery, native keyring persistence, or signed Mac and Android build was checked. No installs.

Sent back to `new/` for a fix round. Round 3 of 10.

## factory · 2026-12-06 04:21

Fix round 4, pushed `2fdf8ff335fa673ca5a5d8fbc36a009e97338d4a` on the existing FT2 branch with `morphhui@13e51f72c1c316bae7a8bb70f5b1428a450b940a` integrated. A Jobs PUT that omits `notify_wecom` now preserves each existing job’s choice by ID in the same transaction as the save. New jobs default to off; explicit true and false still enable and disable delivery. The current Console sends a boolean even when the box is unchecked. API persistence and Console payload regressions failed before the fix and passed afterward; all 64 Jobs Console tests passed.

Formatting, `go vet ./...`, `go test ./...` and pinned `nsh check` passed. The full Console gate **did not pass**. Both final runs reported `227 files, 1 failed`, with all 12 Node check files and all 10 Chrome files passing (36 browser tests). Codex’s run failed in `mobile-nav-sink.test.tsx`; that file passed on manager verification. The manager run instead failed at `chat-topic-drag.test.tsx:219:59: expected 1 to be 0`. With the same tools and isolated HOME, the chat assertion failed twice and passed once on both this head and an unchanged product-base archive. The earlier review also saw a mobile-nav failure on the base. Do not ship on these results; recheck the full Console gate before a pass.

No installs. No visual UI change was intended or manually inspected. Live WeCom delivery, native Keychain persistence and signed Mac/Android builds were not checked. Moved to `review/`; no product push, tag or deployment.

## factory · review · 2026-12-06 05:25
head: 2fdf8ff335fa673ca5a5d8fbc36a009e97338d4a
base: morphhui@13e51f72c1c316bae7a8bb70f5b1428a450b940a
verdict: hold
blocker:
- The required Console suite failed on this integrated head: `tests/chat-topic-drag.test.tsx:219:59: expected 1 to be 0`. The same assertion failed on origin/morphhui at 13e51f72c1c316bae7a8bb70f5b1428a450b940a, and that test file matches the product base. Not an FT2 finding. Not a rebuild. Stays in `review/` until the head, the product base, or the Console runner changes.
notes:
- The round-4 P1 is fixed. A Jobs PUT that omits `notify_wecom` keeps each existing job's stored choice by ID in the same transaction. New jobs default to off. Explicit true and false still enable and disable delivery. The current Console sends a boolean even when the box is unchecked. Duplicate IDs are rejected before the write, and a blank ID gets a new one.
- The branch already contains origin/morphhui at 13e51f72c1c316bae7a8bb70f5b1428a450b940a. No merge.
- [P2] cmd/mistermorph/consolecmd/console_settings.go:670: a successful WeCom save can return a revision of the bytes just written, not of the settings database snapshot a later read returns. The next replace or remove can fail with HTTP 409. Derive the response and revision from the same committed snapshot.
- [P2] cmd/mistermorph/consolecmd/serve.go:773: the poller records settings before reload succeeds, so saving the same settings after a transient failure can leave the runtime stale. Advance the cached state only after a successful reload or when the running settings already match.
- [P2] internal/channelruntime/awareness/cron.go:481: a completed job holds its scheduler worker while WeCom responds, delaying unrelated jobs when all workers are occupied. Send notices through a bounded delivery queue outside the scheduler worker pool.
- [P2] internal/configsettings/config_settings.go:221: cancellation after Keychain stores the webhook can leave a credential that Settings cannot remove. Retain the attempted secret ID for rollback and delete it with an uncanceled context if the write reports failure.
- [P2] cmd/mistermorph/consolecmd/wecom_settings.go:50: a passwordless Console accepts any POST to the test endpoint, so another local page can send the fixed test message to the saved group. Reject a cross-origin browser POST and keep native clients working.
- gofmt passed. `go vet ./...` passed. `go test ./...` passed.
- The first `nsh check` stopped on a crates.io download error for the pinned `nsh-extra` crate. A retry passed with nsh 0.8.0 and rustc 1.99.1. That first attempt did not start the Console script.
- `scripts/test.sh` reported 227 files, 1 failed, in 1216s. `tests/mobile-nav-sink.test.tsx` failed beside the others and passed alone. All 10 Chrome files passed. The remaining failure is the base assertion above.
- No live WeCom delivery, native keyring persistence, or signed Mac and Android build was checked. No installs.

Held in `review/`.
