---
branch: factory/FT2-wecom-channel
round: 1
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
