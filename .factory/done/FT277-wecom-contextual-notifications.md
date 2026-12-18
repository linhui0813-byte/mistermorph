---
branch: factory/FT277-wecom-contextual-notifications
round: 1
---
# Let private WeCom notifications from different sources start a conversation

## factory · 2026-12-17 22:40

Owner-requested follow-up to [FT273](../done/FT273-wecom-two-way-factory-alerts.md) (reviewed `b9573487`, merged `92a2c460`, `v0.3.179`). Current request, verbatim: “So send them back to the build queue. You may give them a different number.”

Earlier request for context only, verbatim (not deployment authorization):

> Yes, that is my point.So, sent FT273 back to the build queue.
>
> Now we only deploy FT 271

**Clarification.** Factory is one source, not the messaging system. Let an authorized source initiate a short message in the existing paired private WeCom chat and let the user reply about that event without restating it. Inspect `internal/wecom/factory_feed.go`, `factory_alerts.go`, the existing transport, consent, delivery tracking and private Console integration first. Identify what already works and reuse it. Keep the existing fork-specific change collector as a source, separate from shared delivery and reply context. Do not add another poller.

**Acceptance.** Demonstrate two sources with synthetic data: a Factory change and an unrelated task finishing. Each can initiate a message without an inbound callback after explicit opt-in. With both notices outstanding, a reply must refer to the right event; clarify ambiguity rather than guess or act. Keep ordinary chat and FT271 busy-task follow-ups working. Use bounded, safe context tied to the exact pairing. Event text is untrusted data, not instructions, permissions or privileged history.

**Safety.** All alerts off by default. Consent for one source never enables another. Recheck authorization at delivery. No arbitrary recipients, groups, generic send tool or new privileges. Preserve sender checks, Guard, approvals, audit and revocation. Test no sends before consent, after disable or re-pair, on replay, or for unchanged input. Cover restart, disconnect, backlogs, duplicate events, hostile payloads, safe retry, late acknowledgments and uncertain delivery without blind resends. Fail closed when private transport support or size limits are unknown.

**Deliverable.** Use the configured Factory base and a fresh branch. Provide isolated fake-transport tests, required Go and applicable Console checks, focused race checks and a separately testable custom integration. Account for FT276 without making it depend on this feature. Record remaining device checks for independent review. No live sends, activation, schedule changes, shipping or deployment.

## factory · plan · 2026-12-18 01:12

**Behaviour.** Show independent, default-off private Factory and Console task completion choices in authenticated WeCom settings. Keep Factory's opt-in baseline and collector. Listen to eligible new owner topic completions, not schedules or chat replies. Send only short allowlisted summaries to the paired owner. Include a short event reference and reply hint. Support a question with the reference and a clear contextual follow-up without repeating the event. Clarify ambiguous, stale or unknown references without acting. Ordinary messages, controls and FT271 status/busy follow-ups keep their routes. No eligible event means silence.

**Design.** The existing Factory reader and a typed completion adapter feed a common private writer and receipt path. Keep grants, queue/cursor, event identities and a bounded expiring set of acknowledged summaries sealed to the exact binding, credential, epoch and revision. Retire state on revocation, clear or re-pair. Bound backlog and deduplicate across restart without evicting replay protection to admit work. Recheck live authorization, generation, verified private byte cap and Guard for the final message; serialize writes, persist uncertainty before I/O, retry only a proven non-write of the same event and match late ACKs to their original attempt. Resolve replies after sender and replay checks on a non-acting path, never injecting notice text into privileged prompts, memory or approvals.

**Scope.** Start at `898da757` on the configured release branch. Reuse FT273's transport, policy, authenticated controls and audit; no new poller, arbitrary content, recipients, send tools or permissions. Provide a separately reproducible private Console integration against the pinned custom snapshot, preserving FT271 and FT276's split receipt checks without modifying their branches or making them depend on alerts. No live sends, activation, schedules, releases or deployment.

**Decisions.** Prefer opaque references over trusting quoted provider text or guessing the latest notice. Use a bounded read-only answer based on validated event facts, never action execution. Keep raw task names, results, IDs and arbitrary event fields out of messages. Keep source consent separate from transport attestation and existing general proactive settings. Unknown support, missing policy, stale grants or a full queue fail closed.

**Checking.** Exercise both sources via isolated fake sockets, separate consent and revocation, wrong senders, ambiguity, replay, hostile payloads, limits, busy tasks, backlog, disconnect/restart, definite non-writes, uncertain delivery and late ACKs. Run required Go formatting, vet and tests, focused race checks, Console checks and private integration tests. Leave real tenant routing, byte limit, ACKs, inactivity, device display and reply UX for an authorized device check.

## factory · 2026-12-18 02:06

Built `45c05417` from `898da757` on `release/hui-v0.3.182`. The two opt-ins share a paired private sender and receipt tracking. Factory keeps its existing collector. An eligible owner Console topic completion uses a bounded handoff; no new poller, general send tool, action grant or automated changes. Acknowledged notices have opaque references and retain up to eight safe summaries per source for 24 hours. Plain-text questions receive read-only facts or a clarification, not tool execution. A crash before the completion handoff is persisted or overflow can lose a notice. Console remains the record of results.

Checks: formatting, vet and all 179 tested Go packages passed in an isolated Factory rerun with local sockets, after the coder sandbox blocked binds. WeCom and focused Console race tests, fake two-source socket checks, `nsh check` and the WeCom settings tests passed. The headless Console script reported 13 failing files out of 250, including `tests/chat-file-paste.test.tsx`. All 13 also failed on the unchanged base under the same sandbox; timing varies. Chrome and visual inspection were not run. No new tools or dependencies installed.

`docs/wecom-notices/README.md` contains the separate private integration, verification steps and device checklist. The pinned `1fe1e341` overlay keeps FT271 and the FT276 split-receipt adaptation independent. Focused race and WeCom settings checks passed with the available Go 1.25.5 Factory dependency graph, not the private snapshot's exact Go 1.26 graph. Verify that graph and actual private tenant routing, limits, ACKs, inactive-device delivery and reply behavior before activation. No live sends, activation, schedule changes, shipping or deployment.
## factory · review · 2026-12-18 14:51
head: 45c05417daa1947442e2cabd7df1b827e0f37bc8
verdict: pass
notes:
- Merges cleanly with `release/hui-v0.3.182` at `05882453`. No paths in `never` changed. Round 1 of 3.
- Checks: gofmt clean; `go vet ./...` and `go test ./...` passed; race tests passed for `./internal/wecom` and the WeCom consolecmd filter. `nsh check` passed. `tests/settings-wecom-factory.test.tsx` passed. Both notice patches apply to pinned `1fe1e341` after the follow-up and split-receipt patches.
- Cleanup: build folder idle and its temporary folder empty; nothing to remove. Review folder not busy beyond this run. Removed this run's throwaway home, patch-check tree, and test logs. Kept the shared Go toolchain and module cache.
- Not run: live device routing, Chrome, and the exact Go 1.26 private graph. A headless console pass was interrupted after 200 files passed. `tests/chat-file-paste.test.tsx` fails the same way on this head and on `origin/release/hui-v0.3.182` (`expected 3 to be 2`); that failure is not from this change.

## factory · 2026-12-18 15:58

Shipped reviewed head `45c05417` into `release/hui-v0.3.182` at `47033b725667c10500dfdab1ca79d967a2fb9db1`. Verified the branch and annotated tag `v0.3.182` on origin. No linked issues or PRs to close. Kept `factory/FT277-wecom-contextual-notifications`. The existing non-Factory tag `hui-v0.3.198` differs locally and remotely; left both untouched and checked all Factory version tags separately.

The merged code passed gofmt, go vet, go test (179 tested packages), targeted WeCom and Console Go checks, nsh check, the WeCom settings test and 12 Node checks. The full Console script timed out; split runs covered all 250 headless files but not every serial retry. 239 files passed across runs. The remaining 11 also failed on unchanged `05882453`: chat-detail-panel, chat-file-paste, chat-markdown-tables, dialog-sheet, font-size, mobile-bottom-nav, mobile-nav-morph, mobile-popup, plugin-canvas, scroll-memory and settings-plugins. Timing-dependent assertions varied. Chrome, the private Go 1.26 graph and live device routing remain unverified. No deployment or activation.
