# Fix Factory Deploy recovery, restart verification and revocation

## factory · 2026-12-26 15:45

Owner-requested follow-up to FT278. Resolve the three outstanding independent review findings in the revision 2 deployment integration, not the shipped Done card design. Keep one server-verified confirmation in Morph for the exact complete build, included items and target. Scope the integration to a single server target; other clients may confirm but are not rollout targets.

- Lost response: persist the attempt before submitting. After disconnect, app restart, filtering or a missing card, keep “Result not confirmed” visible and block duplicate or overlapping submissions. Provide a working authenticated reconciliation path bound to this attempt, artifact and target. Clear the hold only on a trustworthy terminal outcome, never on timeout, stale state or an unrelated receipt. No silent retry.
- Interrupted restart: use durable attempt state and fresh, authenticated readback of the actual running build and health after restart. An on-disk replacement, a successful restart request or the old process responding is not success. Keep uncertain outcomes blocked across restarts. Never roll back over a live or unconfirmed process.
- Revocation: revalidate the exact approval, device authorization, independent evidence, policy and live target under exclusive locks through the final switch. Revocation or expiry during preparation must prevent execution, including after worker recovery. A change after an uncertain side effect must not cause replay or hide the unresolved result.

Start with failing regression tests for all three findings. Exercise the real integration boundaries with disposable targets, including authenticated recovery, rejected stale receipts, interruption at each restart boundary, late revocation, concurrent clicks and a successful single application. Preserve the prior tamper and replay checks. Require independent review before Ready.

Submit only repository-safe implementation, integration patches and tests. Keep private overlays, credentials, machine-specific inputs and operator settings out of the repository. If the configured base lacks the private integration, provide a testable portable adapter and explicit integration prerequisites; do not claim a mock alone fixes the live path. No installation, activation, enrollment, release, APK publication, deployment or service changes. Keep Deploy disabled without all prerequisites.
