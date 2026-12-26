# Give Factory Done cards one safe Deploy action

## factory · 2026-12-26 10:15

Owner-approved design following independent review. Keep the existing Factory board and Done tab. Each card answers one question: is there anything to deploy? No Shipped or Verified rows, new columns or dashboards. Keep evidence available on demand.

- Show **Deploy** for a required rollout. Enable it only when safe; otherwise disable the same button and give a short, specific reason (e.g. “FT276 has not passed”). Gray **No deployment needed** is only for an explicit no-rollout decision or confirmation that every required target already runs the exact eligible build. Missing proof, legacy cards, partial installs and unknown targets are never equivalent to no rollout.
- Deploy a build, not a single card. Use trusted, independent pre-deployment results bound to the exact artifact, all included items and intended targets. Done alone is not proof. Require a complete manifest, current evidence and fresh target readings confirming that each target needs this compatible upgrade. Block downgrades, unrelated builds, conflicts and busy targets. One ineligible change blocks the entire build, including sibling cards.
- Show the build, included changes and affected targets before owner confirmation. Revalidate authorization, evidence and live state server-side under exclusive target locks immediately before execution. Deduplicate repeated requests. Use only authorized deployment paths; never execute commands from board text. Where no supported path exists, keep Deploy disabled.
- Keep pending actions and outcomes visible even under the ready-only filter. After confirmation show “Result not confirmed” until fresh readback proves what is running on every target. A lost response is not success or permission to retry. Reconcile shared cards together; no duplicate deploy, blind retry or stale success after a build change.

Test the shared-build case (FT277 passes, FT276 lacks proof), missing/stale evidence, explicit no-rollout, current vs newer builds, changes during confirmation, concurrent clicks, partial results, disconnect and recovery. Check compact mobile and desktop interaction. Use isolated fixtures. Do not deploy, change live permissions or modify an installed plugin during development. If the canvas lives outside the repo, provide a reviewable integration patch and tests in the fork.
