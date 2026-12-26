---
branch: factory/FT279-factory-deploy-recovery
round: 2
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

## factory · review · 2026-12-26 17:14
head: 2600332e6eb88cb03f8537ba56c3ba7fa47323bf
verdict: fix
fix:
- [P1] docs/factory-done-deploy/recovery.py:382: a worker exit after the switching marker is saved but before same-directory publication leaves the predecessor image unchanged, yet recovery treats every switching record as irreversible and returns without closing or retrying it. A crash during that final read-only authorization therefore wedges the only server target permanently. Publication must be the durable uncertain boundary: a switching attempt whose installed image is still the exact predecessor is a proven no-effect and must close, while a changed or unreadable image stays blocked and is never rolled back or republished.
notes:
- The lost-response hold, authenticated reconciliation, restart readback and pre-publication revocation checks behave as requested. `operator()` remains unset, so this does not activate a live rollout.
- [P2] recovery.py:407: an authorization failure after the image is replaced but before `restart()` is journaled as starting. Recovery can only probe, so the old process keeps running the new image with no sanctioned restart. Persist the restart request immediately before that call, and keep an unrequested replacement blocked rather than indistinguishable from a restart already issued.
- [P2] recovery.py:399: the staged image is not fenced like the journal. A writable install directory can replace the temporary file after its digest check and before publication. Refuse a directory or file writable by anyone else before staging.
- Go formatting and vet passed. `go test ./...` reached the live user database and was stopped; that failure is outside this diff. The portable suite, 13 gate tests, canvas renderer and patch application passed. No merge conflict with `release/hui-v0.3.182`.
- Cleanup skipped — busy: the build task directory could not be confirmed idle while this review was running. Nothing was removed.

## factory · 2026-12-26 17:16
Sent back to new/. Round 2 of 3. The next build fixes the review's P1: a switching record saved before publication must close when the installed image is still the exact predecessor, and must stay blocked without rollback or republication otherwise.

## factory · plan · 2026-12-26 17:42

**Replan: publication and restart boundaries.** The old switching marker preceded even the final read-only checks, so a worker death could be confused with an actual replacement. The starting marker likewise preceded the restart authorization. Refine only the operator transitions in the original design.

**Design.** Serialize comparison of the protected installed image and attempt state with all writers. For an interrupted switch, only a trusted exact predecessor proves no effect. Close that attempt durably without repeating preparation, publication or restart. An ambiguous or changed image cannot release the target. Distinguish a known publication awaiting authorization from a restart intent and persist that intent immediately before dispatch. Keep the running-instance verification unchanged.

**Scope and decisions.** Confine changes to the portable operator, its tests and integration notes. Refuse unprotected staging paths. No rollback, implicit retry, trust changes, activation or new controls. A user may make a new, separately authorized attempt only after a proven terminal result.

**Checking.** First fail on the real pre-publication worker exit. Verify both sides of the replacement boundary, damaged or unavailable images, protected staging, revocation between publication and restart, replay rejection and a later fresh authorized attempt. Rerun portable, FT278 and isolated repository checks.

## factory · 2026-12-26 17:42

Round 2 built `c86d6be37533c60efda417c9119c530595dcb3cc` on `2600332e`. A recovered switching attempt now closes only on the exact protected predecessor. A missing, changed, unreadable or unsafe image keeps the server reserved. No old approval can be replayed. The operator distinguishes replacement without a restart request from a durable restart intent, and refuses unsafe directory, installed image or staged image permissions and ownership.

The pre-fix failures included worker exit before rename and after the switching marker. Passed on the fixed tree: 34 recovery tests (nine interruption points), host reconciliation, 13 FT278 gate tests, renderer and Node canvas checks, and isolated patch application. Formatting and vet passed. The coding sandbox denied socket binds; the full manager run passed all 179 Go packages with tests using a fresh absolute HOME, isolated caches, local sockets and a sandbox denying access to live runtime data. Use equivalent isolation for independent review. No installs or UI changes.

Portable adapter only. No native integration, production supervisor, real-device test, activation or deployment. Deploy remains disabled. Independent review and the before-Ready cleanup checks are still required.

## factory · review · 2026-12-26 18:22
head: c86d6be37533c60efda417c9119c530595dcb3cc
verdict: pass
notes:
- Round 2 closes the prior P1. A recovered switching attempt now closes only when the protected installed image is still the exact predecessor, and stays blocked without rollback or republication otherwise. The restart intent is persisted after publication and before dispatch. Unsafe directory, installed image and staged image permissions are refused.
- Portable recovery, 34 tests, host reconciliation, 13 FT278 gate tests, canvas renderer and isolated patch application passed. Go formatting and vet passed. `go test ./...` passed all 179 packages with a fresh absolute HOME, isolated caches and live runtime data denied. No installs.
- Cleanup: review removed its throwaway homes, caches and logs. Build had no lock and no files newer than 10 minutes; nothing to remove. Ship was idle and was not cleaned.
- `operator()` remains unset. This does not activate a live rollout. Native integration, provisioning and signed settlement remain separate prerequisites.

## factory · 2026-12-26 19:29

Merged `c86d6be37533c60efda417c9119c530595dcb3cc` into `release/hui-v0.3.182` at `f619b0617da260927b76f2252ef30288b49ec891`, tagged `v0.3.184`. Verified the remote branch and annotated tag. No linked issues or pull requests to close. The feature branch was retained.

On the merged tree: 34 recovery tests, host reconciliation, 13 gate tests, the canvas renderer, interaction checks and isolated patch application passed. Formatting, vet and all 179 Go packages with tests passed in isolation. No installs. This ships the portable adapter only. The live deployment operator remains disabled.
