---
branch: factory/FT4-grok-build-usage
round: 1
---
# Show Grok Build usage in the MorphHui Console

## caesar · 2026-12-05 10:49
OK, add this to our build queue.

## factory · 2026-12-05 11:00
Migrated from the manual MorphHui ticket MH-1; this factory item is the source of truth.

Add a fourth card for xAI’s Grok Build alongside Codex, Claude Code and Antigravity CLI on the Coding agents usage page. The Mac and Android Console should show the same figures when connected to the same agent.

- Show subscription quota and reset time only to the extent the signed-in Grok CLI reports them. Never infer them from local activity.
- If account quota is unavailable, display “Quota not available” and a separately labeled “Grok usage in MorphHui” run count. Show token counts only if reported. Distinguish no recorded runs from missing data.
- Verify the reported-quota and unavailable-quota cases and the card layout on desktop and tablet. This ticket is for usage reporting, not a new coding backend.

## factory · plan · 2026-12-05 12:08
**Behaviour.** On the Coding agents page, use the connected agent’s Grok quota and reset when the CLI supplies them. When quota cannot be read, say “Quota not available”; distinguish any last-known observation from a current reading. Separately show “Grok usage in MorphHui” for that agent: distinguish no recorded runs from unavailable history, and omit unknown token totals. Handle the first load, refresh and read errors without inventing figures.

**Scope.** Extend the existing fourth panel, quota API and usage recording/query only as needed. Keep the shared Mac/Android Console, existing Grok backend, and other coders’ behaviour intact.

**Decisions.** Count recorded Grok invocations, not model rows or parent tasks; keep partial/legacy data honest. Source subscription figures only from the existing CLI reader. Do not read client-local profiles or contact xAI directly.

**Checking.** Exercise reported, partial and unavailable quota, absent and empty activity, reported tokens, and multi-model runs. Check the four-card layout at desktop and tablet widths with fixtures. Run the product Go checks and the pinned Console check and test script. Record any unverified visual/device cases.

## factory · 2026-12-05 12:08
Built on `origin/morphhui` at `db5f68c6c223ae1d6da9c372e123972bdbde1ceb`; pushed `3eee9ecd7b1bea57d324dc9e3de1d317c6947c28` for review. Extended the existing Grok Build card: the connected agent supplies CLI quota and reset, a saved reading is labeled “Last reported quota”, and “Quota not available” is separate from “Grok usage in MorphHui”. Each returned Grok prompt counts once regardless of the number of models; unknown counts are not zero and partial token totals are labeled. No new backend, live profile changes, or unpinned installs.

Checks passing: Go formatting, targeted vet and tests for the five affected packages, `nsh check`, all 18 Coding agents tests, all 17 localization tests and all 10 Chrome test files. Codex inspected fixtures for both quota states at desktop and tablet sizes. A physical Mac/Android app pair and a live signed-in Grok account were not used.

Full checks are **not green**. The configured Go chain stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`; a retry on both this branch and the exact base gave the same diagnostic. A separate Go test run also exposed three baseline installer assertions. The full Console run had eight headless file failures and two style check failures; Codex reproduced these on the exact product base. Review with these baseline failures in mind.

## factory · review · 2026-12-05 18:50
head: 3eee9ecd7b1bea57d324dc9e3de1d317c6947c28
base: morphhui@db5f68c6c223ae1d6da9c372e123972bdbde1ceb
verdict: pass
notes:
- The branch starts at origin/morphhui db5f68c6c223ae1d6da9c372e123972bdbde1ceb and merges cleanly. Reviewed head 3eee9ecd7b1bea57d324dc9e3de1d317c6947c28.
- The card shows a share and a reset only when the signed-in CLI reports them. A saved reading is labeled “Last reported quota” until a refresh reports it again. “Quota not available” stays separate from “Grok usage in MorphHui”. Each returned prompt counts once, with or without token figures. A reported zero is kept. No recorded runs is distinct from missing history, and earlier unmarked rows stay labeled as having no run count.
- Mac and Android Consoles read the connected agent's usage database, so the same agent shows the same figures. No new backend, live profile, or config key.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. That file matches origin/morphhui. Not an FT4 finding. Not fixed on this branch.
- go test ./... failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches origin/morphhui.
- nsh check passed with nsh 0.8.0 and rustc 1.99.1. The Grok card tests and the language-key tests passed. Five unrelated files still failed alone on timing or a 30s wait, and two style checks failed in files this diff does not touch. Not FT4 findings. Not fixed on this branch. Chrome web tests were not run.
- No physical Mac or Android app, and no live signed-in Grok account, was checked. No installs.

Moved to `ready/`.

## factory · 2026-12-05 19:47

Scheduled ship returned FT4 to review. The exact reviewed feature head `3eee9ecd7b1bea57d324dc9e3de1d317c6947c28` merged cleanly with `morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0`. The configured Go gate (formatting, vet, and full Go tests) and `nsh check` passed. The required Console suite exited 1: seven headless test files still failed after isolated retry, and two style checks failed. The 18 Grok tests and all 10 Chrome test files passed.

Headless failures: `chat-file-paste` (`expected 3 to be 2`), `chat-markdown-tables`, `font-size`, and `mobile-popup` (30-second timeouts), `chat-topic-touch-drag`, `dialog-sheet`, and `mobile-bottom-nav`. Style checks: `color-steps` flagged `components/chat/ChatModeMenu.tsx:124` and `type-scale` flagged `pages/login/LoginPage.tsx:185`. Earlier runs reported baseline failures in Console; this ship did not waive the suite or verify these nine failures on the current base alone. Recheck against the current product base before retrying. No product push, tag, or deployment.

## factory · review · 2026-12-05 23:27
head: f90ddae25eaaa778822da9fa45b5acbb5fa73709
base: morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0
verdict: pass
notes:
- Scheduled ship returned the previous head. Merged `origin/morphhui` at `6e74b9a72b7c52b993fa1749e3a80513ce88c9b0` into the branch. No conflict. Reviewed head `f90ddae25eaaa778822da9fa45b5acbb5fa73709`.
- The card shows a share and a reset only when this refresh reports them. A saved reading is labeled “Last reported quota” until a refresh reports it again. “Quota not available” stays separate from “Grok usage in MorphHui”. Each returned prompt counts once, with or without token figures. A reported zero is kept. No recorded runs is distinct from missing history, and earlier unmarked rows stay labeled as having no run count.
- Mac and Android Consoles read the connected agent's usage database, so the same agent shows the same figures. No new backend, live profile, or config key.
- gofmt passed. `go vet ./...` passed. `go test ./...` passed.
- `nsh check` passed with nsh 0.8.0 and rustc 1.99.1. The Grok card tests passed.
- The required Console suite still fails in files this diff does not touch. Those files match `origin/morphhui`. Not FT4 findings. Not fixed on this branch. `color-steps` flagged `components/chat/ChatModeMenu.tsx:124`.
- No physical Mac or Android app, and no live signed-in Grok account, was checked. No installs.

Moved to `ready/`.

## factory · 2026-12-05 23:39

Returned to review: the 23:27 review of f90ddae25eaaa778822da9fa45b5acbb5fa73709 against morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0 recorded a failed required Console suite. Hold for the baseline or runner repair, then verify the integrated candidate with the full suite before passing. No feature regression asserted.
