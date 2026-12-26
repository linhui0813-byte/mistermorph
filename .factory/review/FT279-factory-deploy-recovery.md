---
branch: factory/FT279-factory-deploy-recovery
round: 1
---
# Fix Factory Deploy recovery, restart verification and revocation

## factory · 2026-12-26 15:45

Owner-requested follow-up to FT278. Resolve the three outstanding independent review findings in the revision 2 deployment integration, not the shipped Done card design. Keep one server-verified confirmation in Morph for the exact complete build, included items and target. Scope the integration to a single server target; other clients may confirm but are not rollout targets.

- Lost response: persist the attempt before submitting. After disconnect, app restart, filtering or a missing card, keep “Result not confirmed” visible and block duplicate or overlapping submissions. Provide a working authenticated reconciliation path bound to this attempt, artifact and target. Clear the hold only on a trustworthy terminal outcome, never on timeout, stale state or an unrelated receipt. No silent retry.
- Interrupted restart: use durable attempt state and fresh, authenticated readback of the actual running build and health after restart. An on-disk replacement, a successful restart request or the old process responding is not success. Keep uncertain outcomes blocked across restarts. Never roll back over a live or unconfirmed process.
- Revocation: revalidate the exact approval, device authorization, independent evidence, policy and live target under exclusive locks through the final switch. Revocation or expiry during preparation must prevent execution, including after worker recovery. A change after an uncertain side effect must not cause replay or hide the unresolved result.

Start with failing regression tests for all three findings. Exercise the real integration boundaries with disposable targets, including authenticated recovery, rejected stale receipts, interruption at each restart boundary, late revocation, concurrent clicks and a successful single application. Preserve the prior tamper and replay checks. Require independent review before Ready.

Submit only repository-safe implementation, integration patches and tests. Keep private overlays, credentials, machine-specific inputs and operator settings out of the repository. If the configured base lacks the private integration, provide a testable portable adapter and explicit integration prerequisites; do not claim a mock alone fixes the live path. No installation, activation, enrollment, release, APK publication, deployment or service changes. Keep Deploy disabled without all prerequisites.

## factory · plan · 2026-12-26 15:58

**Behaviour.** Refuse a missing or ambiguous route. A single native owner confirmation binds the complete immutable build, included items, server and attempt. Persist a single-flight hold before submission. Keep Result not confirmed visible independently of cards and filters until authenticated reconciliation of this exact attempt; never auto-resubmit. A lost request needs authoritative closure, not a timeout.

**Design.** Put the hold and receipt check in the trusted host, not the card. Use a protected persistent one-server journal for deduplication, target exclusion, approval consumption and phase transitions. Stage without side effects. Fence the final decision with the authorization and target writers, re-read exact live predecessor, proof, device, approval and policy after preparation and on recovery. Persist intent before irreversible operations; never repeat an uncertain effect or roll back over an unverified process. Only a fresh authenticated challenge to the new healthy running instance can establish success.

**Scope.** The Factory base contains FT278 but not the private revision 2 integration. Provide portable host, operator and reconciliation code, boundary tests and explicit integration prerequisites alongside FT278, without changing the Done design, granting authority or touching any live rollout path.

**Decisions.** Pin one server per operator; never treat confirming clients as targets. Unknown, stale, unauthorized, corrupt and missing state fail closed. Keep uncertain outcomes locked even when trust changes; distinguish proven no-effect from success.

**Checking.** First reproduce the three gaps with failing tests. Exercise isolated durable stores, authenticated round trips, disposable processes, every restart boundary, concurrent clicks, cancellation, stale and unrelated receipts, late revocation, proof and policy drift, tamper/replay and one successful application. Recheck the FT278 patch and repository gates. Native integration and activation require separate review.

## factory · 2026-12-26 16:23

Built `2600332e6eb88cb03f8537ba56c3ba7fa47323bf` from `2c971e22`. The portable adapter in `docs/factory-done-deploy/` shares the FT278 snapshot, persists the host hold before submission, binds a single confirmation to the offer, and reconciles by authenticated challenge. The single-server worker rechecks grants and the live predecessor under the writer lock after staging. Interrupted switches stay blocked. A verified new healthy running instance must match the boot measurement and launch identity. No rollback or automatic resubmission.

The initial regression run reproduced all three gaps in the isolated FT278 boundary. Passed: 27 portable Python tests (including worker interruption at seven boundaries), Node shell-to-host test with no cards, 13 prior gate tests, one renderer integration, Node canvas checks and isolated patch application. Formatting clean, Go vet passed, and 179 Go packages with tests passed in the manager run after the coder sandbox denied local socket binds. No installs. Temporary socket paths observed outside the task directory were recorded locally and not removed.

No private updater or native host bindings are in this base. See `RECOVERY.md` for trust, storage, fencing, supervisor and UI prerequisites. Shell and canvas interactions exercised with test DOMs only; no visual browser or device check. No service, deployment, APK, authorization or live plugin changes. Deploy remains disabled. Independent review required before Ready, including the build and review cleanup checks in `.factory/AGENTS.md`.
