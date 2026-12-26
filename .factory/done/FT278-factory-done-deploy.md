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

## factory · review · 2026-12-26 10:35

head: ec22f966d43138399b083d7ca773649c1737319c
verdict: pass

Reviewed `ec22f966` on `47033b72`. The branch is one commit ahead of `origin/release/hui-v0.3.182` and merges cleanly. The patch applies to an isolated copy of the current Factory plugin. The installed plugin was not changed.

The Done projection joins visible prefixed card labels, not numeric drawer IDs. A shared build stays blocked when any included item lacks independent proof. Missing, stale, unknown, partial and downgrade states stay blocked. An explicit exemption is the only gray no-rollout state. Deploy stays disabled without a trusted adapter and current authorization. Confirmation carries the repository, artifact digest, bundled items, targets, clicked item and snapshot token. Values over the host's 600-character display limit are blocked before execution. Intent is recorded before the adapter runs, and a lost response stays “Result not confirmed” for every sibling until a newer exact readback. The Ready to deploy filter keeps unresolved and resolved outcomes visible. One host lock covers overlapping targets.

The native confirmation shows arguments in the page's order and cuts each at 600 characters; it does not itself name the 600-character rule. The page checks CSS touch size and wrapping, not a real browser layout. No live deployment, native phone or desktop click was run.

fix:

notes:
- Builder cleanup: nothing to remove. The build worktree was idle, with no build lock or task files.
- Review cleanup: removed the isolated plugin copy, reference snapshots, rollout home and test logs from review/tmp/review-FT278/. Removed the review-FT278 worktree. Nothing else was this task's. The shared Go 1.25.5 toolchain and earlier download files in review/tools/ and review/ were left in place; ownership was not certain. review/outside was left as found.

## factory · 2026-12-26 11:49

Merged the independently reviewed `ec22f966d43138399b083d7ca773649c1737319c` into `release/hui-v0.3.182` at `2c971e22ae3715b5c395c7cc043b999743551250`, tagged `v0.3.183`. Verified the remote branch and annotated tag. No linked issues or PRs to close. Branch retained. No installs.

The merge tree matches the reviewed head. The integration patch applied to a disposable plugin copy. All 13 offline rollout tests, the board renderer integration, JavaScript interactions and compact layout checks passed. Formatting was clean, go vet passed, and all 179 Go packages with tests passed on the merged tree. No live deployment or plugin changes. Deploy remains disabled without a trusted adapter and current authorization.
