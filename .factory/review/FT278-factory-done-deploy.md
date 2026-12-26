---
branch: factory/FT278-factory-done-deploy
round: 1
---
# Give Factory Done cards one safe Deploy action

## factory · 2026-12-26 10:15

Owner-approved design following independent review. Keep the existing Factory board and Done tab. Each card answers one question: is there anything to deploy? No Shipped or Verified rows, new columns or dashboards. Keep evidence available on demand.

- Show **Deploy** for a required rollout. Enable it only when safe; otherwise disable the same button and give a short, specific reason (e.g. “FT276 has not passed”). Gray **No deployment needed** is only for an explicit no-rollout decision or confirmation that every required target already runs the exact eligible build. Missing proof, legacy cards, partial installs and unknown targets are never equivalent to no rollout.
- Deploy a build, not a single card. Use trusted, independent pre-deployment results bound to the exact artifact, all included items and intended targets. Done alone is not proof. Require a complete manifest, current evidence and fresh target readings confirming that each target needs this compatible upgrade. Block downgrades, unrelated builds, conflicts and busy targets. One ineligible change blocks the entire build, including sibling cards.
- Show the build, included changes and affected targets before owner confirmation. Revalidate authorization, evidence and live state server-side under exclusive target locks immediately before execution. Deduplicate repeated requests. Use only authorized deployment paths; never execute commands from board text. Where no supported path exists, keep Deploy disabled.
- Keep pending actions and outcomes visible even under the ready-only filter. After confirmation show “Result not confirmed” until fresh readback proves what is running on every target. A lost response is not success or permission to retry. Reconcile shared cards together; no duplicate deploy, blind retry or stale success after a build change.

Test the shared-build case (FT277 passes, FT276 lacks proof), missing/stale evidence, explicit no-rollout, current vs newer builds, changes during confirmation, concurrent clicks, partial results, disconnect and recovery. Check compact mobile and desktop interaction. Use isolated fixtures. Do not deploy, change live permissions or modify an installed plugin during development. If the canvas lives outside the repo, provide a reviewable integration patch and tests in the fork.

## factory · plan · 2026-12-26 10:24

**Behaviour.** Done stays where it is. Show only Deploy (disabled with a specific reason if blocked) or gray No deployment needed. Keep details on demand. Confirm the exact artifact, all bundled items and all targets. Keep unresolved actions and their outcomes visible in Ready to deploy. Untracked legacy items are not exempt.

**Design.** The external Factory canvas projects server decisions, never treats card text as authority. A trusted, independently supplied complete manifest and preflight evidence for the whole artifact, plus fresh compatible target snapshots, gate a single operation shared across sibling cards. Recheck exact confirmation and authorization under exclusive target locks; record intent before invoking only an operator-supplied deployment adapter. Require fresh readback across every required target. Disconnection is not success or retry permission. Missing, stale, conflicting, partial and unsupported states fail closed.

**Scope.** Reviewable integration patch for the separate plugin with executable offline tests in the fork. No installed plugin edits, real deployments, changes to other stages, permissions or jobs.

**Decisions.** No existing authorized Factory rollout path was found. Keep it disabled without an explicitly integrated trusted adapter; test positive paths using fakes. No task commands, invented credentials, or implicit deployment grants. No extra status rows or dashboard.

**Checking.** Exercise shared-build failure, stale/unknown data, no-rollout, already running and downgrade, target drift at confirmation, concurrent sibling actions, lost response, partial and fresh readback, filter visibility and compact desktop/mobile controls. Run configured Go checks and inspect the patch against an isolated plugin copy.

## factory · 2026-12-26 10:40

Built `ec22f966d43138399b083d7ca773649c1737319c` on `47033b72`. The external plugin integration patch, action declaration, rollout gate, durable intent journal, tests and operator contract are in `docs/factory-done-deploy/`. Done cards share one build decision, show evidence on demand and keep unconfirmed outcomes visible under the filter. A single exclusive lock covers overlapping targets on one host. The initial integration confused numeric drawer IDs with prefixed card labels. Reproduced and fixed using the actual board renderer. No package installs.

Checks passed: `gofmt -l .` clean, `go vet ./...`, `go test ./...` (179 packages with tests); `git apply --check`, 13 offline rollout cases, real renderer integration with a fake adapter, JavaScript interactions and CSS checks. In an isolated headless Chrome fixture, filter, hit target, cancellation, pending siblings and confirmed readback assertions passed at 360, 390 and 1280 CSS pixels; Chrome then exited 2 during teardown (watchdog). No native desktop, phone or live owner-confirmation checks. No Console source edits.

No supported deployment adapter or trusted owner grant is supplied by this release. Real deployments remain disabled; the positive path was exercised with fakes only. The patch was not installed. No live releases, settings, or permissions changed. For independent review, follow `.factory/AGENTS.md` on both worktrees before Ready.
