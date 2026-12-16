---
branch: factory/FT271-wecom-responsive-follow-ups
round: 1
---
# Keep private WeCom chat responsive during long tasks

## factory · 2026-12-16 20:53

Owner-requested follow-up to FT268. A monitoring request can occupy the conversation while it waits, leaving the next message unanswered. The user should know the request was received and be able to keep chatting without resending it.

- Acknowledge accepted long-running requests immediately, before waiting on tools or a model. A prompt final answer can stand on its own. Acknowledgement must not consume or replace the final reply.
- Run monitoring in the background, without holding the conversation open. Report when a decision is needed, then send the outcome, failure or timeout to the originating paired chat. Do not auto-approve anything or send a message for each poll.
- Answer contextual follow-ups such as status questions and independent messages while the original task is still running. If conflicting work must wait, explicitly acknowledge the queue and handle it once in order. Never silently discard a valid message or mix up replies.

Check compatibility with the newer WeCom behavior on `custom/hui-mac-mini` as well as the configured Factory base. Preserve exact pairing, access settings, approval checks, revocation, duplicate protection, audit history and existing time limits. Do not change the Factory base or import unrelated customizations.

Acceptance: with an isolated fake monitor held open, verify prompt acknowledgement, a useful status reply and an unrelated answer before completion, then one correctly attributed final result. Cover an approval wait, timeout, overlapping requests, duplicate delivery, reconnect and revocation. No replayed actions, duplicate notifications or delivery after access is revoked.

## factory · plan · 2026-12-16 21:33

**Behaviour.** Only after trusted admission, give a prompt receipt for slow work, keep the final distinct and correlated, and allow a fast reply to stand alone. While a monitor or other long task is waiting, answer same-chat status queries and independent questions. Explicitly mark conflicting queued work and run it once in order, or visibly refuse it when capacity or access would make that unsafe. Report a decision wait once without deciding, then a guarded outcome, failure or timeout. No per-poll messages. Empty, unpaired, stale, duplicate and revoked callbacks do not create work.

**Scope.** WeCom scheduling, response delivery, tests and focused integration guidance only. Build on the configured release, compare the persistent private Console path on the custom snapshot, and exercise that path in isolation. Do not import unrelated changes, turn on access, change configuration, ship, deploy or send real messages.

**Decisions.** Bound concurrent work and keep independent chat separate from privileged actions. Use existing trusted task state and exact origin, not model claims, for status and delivery. Keep session-only grants volatile, protect against callback reuse, and revalidate before work and delivery. Keep approval, replay, audit, reconnect, freshness, 900-second inference and one-hour task limits. Do not treat a receipt as the final or enable proactive sends without authorization.

**Checking.** Hold a fake monitor open and assert the receipt, status and unrelated answer arrive before its single correctly routed final. Exercise simultaneous submissions, ordering, approval pause, failure, timeout, duplicate/redelivery, reconnect and revocation. Run Go formatting, vet, the full suite, focused race tests and an isolated custom compatibility check. Leave live tenant and device verification to a later controlled trial.

## factory · 2026-12-16 21:33

Round 1 built on `release/hui-v0.3.182` at `d22f2e04`, pushed as `f752afec8a8eb4b96c80ac08a7b9fff2beb1ef95`. Recognized monitors receive a prompt receipt. The current task can keep running while status replies read recorded state and independent questions run without tools. Other privileged work stays serialized. The release queues conflicts in order where delayed delivery is verified, otherwise explicitly declines unsafe waits. Approval, failure and timeout notices stay bound to the original request.

The newer private Console path is not in the Factory base. `docs/wecom-direct-followups.patch` is a separate integration targeting `custom/hui-mac-mini` at `5de10b8c`, not a change to that branch or the installed server. It keeps the single-use owner grant, refuses conflicting actions rather than extending the five-second start window, and uses the original live stream. Status and independent questions use limited English and Chinese phrase matching, not arbitrary parallel agent runs. A monitor is not a persistent job and does not survive revocation or disconnection on the direct path.

Checks: formatting, `go vet ./...` and `go test ./...` passed (179 packages with tests) in an isolated home after rerunning outside the coder's socket-restricted environment. Release WeCom race tests passed. Applied the patch to a fresh export of `5de10b8c`; focused WeCom and Console race tests passed there. Fake-monitor tests cover early replies, ordering, failure, timeout, approval, duplicate delivery, disconnect and revocation. Temporary `go-bin==1.25.5` via pip only, no persistent installs.

For review: verify callback and stream lifetime, decision notices and final visibility on a controlled tenant before deployment. Passive-only release delivery still has a five-second cutoff. No live WeCom traffic, device trial, configuration change, release or deployment.

## factory · review · 2026-12-16 22:03
head: f752afec8a8eb4b96c80ac08a7b9fff2beb1ef95
verdict: fix
fix:
- [P1] internal/wecom/outbox.go:428: the passive progress frame is aibot_respond_msg on the callback request id, and the socket allows only one write of that id, so the later finish:true final is refused and left unknown. Do not spend the only callback response on the unfinished acknowledgement. The same split in docs/wecom-direct-followups.patch writeDirect drops the direct-path final. Cover a writer that refuses a repeated request id.
notes:
- [P2] internal/wecom/runtime.go:303: stopping a side task deletes the task but leaves its user turn, so the next privileged request includes that question in History.
- gofmt, go vet, and the WeCom tests passed. The patch applies to custom/hui-mac-mini at 5de10b8c. Live tenant stream lifetime was not checked.
