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
