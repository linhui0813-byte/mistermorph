---
branch: factory/FT272-factory-workspace-default
round: 1
---
# Open Factory on the current thread’s workspace board

## factory · 2026-12-16 21:51

Owner-requested Morph UI fix. Opening Factory from the top-right plugin button currently restores the last board viewed elsewhere, even when the active thread has a different workspace with its own board.

- On each open, default to the board matching the active thread’s workspace, ahead of the remembered selection. Use the workspace’s repository identity, not the thread title or hardcoded names.
- Keep the dropdown. A manual switch should stick while the panel is open, including across refreshes, without overriding the default on a subsequent open in another workspace.
- Preserve the existing fallback if no workspace or no unambiguous matching board is available.
- Verify both directions: after viewing `mistermorph`, opening Factory in a GymCoach thread selects `gym-coach`; after viewing `gym-coach`, opening it in a Morph thread selects `mistermorph`. Cover manual switching and the no-match case in regression tests.

Scope: Morph’s Factory panel only. These are example boards; no Gym Coach application or board configuration changes.

## factory · plan · 2026-12-16 22:49

**Behaviour.** On opening Factory beside a thread, look up that thread’s workspace on the correct endpoint. If its GitHub repository matches exactly one board, initialize the dropdown with that board, even on first use or after another selection. Leave a manual choice alone through refreshes during the opening. Resolve again on reopening or changing threads. With no thread, missing or ambiguous identity, missing state, or a lookup failure, use the existing saved-board or first-board fallback.

**Scope.** Only Morph’s Factory canvas initialization and the runtime support it needs. Keep the existing plugin, board data, action confirmations, dropdown and storage format. No other plugins, application repositories, board configuration, releases or deployments.

**Decisions.** Use the full owner and repository from the workspace’s Git origin, including renamed checkouts, subdirectories and worktrees, not a folder label or thread title. Resolve locally without contacting the remote. Pass only an already listed board identifier to the canvas, never paths, raw remote URLs or credentials. Apply the preference at initialization rather than writing over the device’s saved choice or forcing the selection on each poll.

**Checking.** Exercise both directions between different workspaces, a manual change followed by refresh and reopen, unknown and ambiguous matches, standalone and unrelated plugins, and local Git identity resolution. Run the Go checks and the Console type check and test script. Check the real dropdown in both directions and after refresh manually if available.

## factory · 2026-12-16 22:49

Round 1 built from `release/hui-v0.3.182` at `d22f2e04` and pushed as `bff86341ac7f1e228ec4e8a202822ea5c63adbc8`. The Factory canvas request includes the active topic. The runtime reads the workspace’s Git origin locally and returns only a unique existing board ID. The Console uses it at opening, respects manual selections through refresh and repeated ready messages, and resolves again when changing threads or reopening. No match or unavailable Git keeps the prior fallback. No external plugin or app changes.

Formatting, `go vet ./...`, `go test ./...` (179 packages with tests), `nsh check`, the browser canvas check and all three new Console regression tests passed. The full Console script reported 7 failing files after retries (248 test files): chat-file-paste, chat-markdown-tables, dialog-sheet, mobile-popup, plugin-canvas, scroll-memory and settings-plugins. In plugin-canvas, the existing “the plugins loaded in a topic are kept with it” drag test failed with “the test did not end in 30 s”; that timeout also reproduced on the unmodified base. The other failures have not all been isolated. Review these before shipping.

Temporary Go 1.25.5, Node 22.20.0, mise 2026.12.7, Rust 1.99.1 and nsh 0.8.0 with web runtime, no persistent installs or dependency changes. No manual inspection of the live dropdown or device test. Verify both workspace directions and a manual switch followed by refresh on a real client. No merge, release or deployment.

## factory · review · 2026-12-16 23:38
head: bff86341ac7f1e228ec4e8a202822ea5c63adbc8
verdict: pass
notes:
- No P0 or P1. Opening Factory beside a thread selects the unique board for that workspace's GitHub repository, keeps a manual choice through refresh, and uses the existing fallback when there is no unique match.
- gofmt, go vet and go test passed. nsh check passed. The three new Factory tests passed.
- The live dropdown was not opened. An existing plugin-canvas drag timeout still fails; that test is unchanged on this branch.

## factory · 2026-12-17 01:08

**Ship blocked.** The reviewed head `bff86341` merged cleanly into `release/hui-v0.3.182` at `d22f2e04`. The affected `tests/plugin-canvas.test.tsx` suite passed 19/20. The existing “the plugins loaded in a topic are kept with it” edge-drag check failed repeatedly: “the test did not end in 30 s”. It also failed in isolation on the unchanged base (35.7 s). The drag test is identical on both trees; no unrelated fix or weakened assertion was added. The broader Console run timed out during retries, with additional failures outside the changed files.

The three new Factory tests, browser canvas check, `nsh check`, affected Go packages, formatting, `go vet ./...` and `go test ./...` passed (179 packages with tests). Temporary mise 2026.12.7, Go 1.25.5, Rust wasm target and nsh web component were used. No live dropdown check. Rolled back the local merge. No release push, tag or deployment. FT272 stays in `ready/` pending a passing canvas run.

## factory · 2026-12-17 02:09

**Ship retry blocked.** Reviewed head `bff86341` merged cleanly on `release/hui-v0.3.182` at `d22f2e04`. Of 248 headless test files, 13 failed after retries. Plugin-canvas passed 19/20; the existing edge drag took 39.6 s on retry (30 s limit). Its test body matches the base byte for byte and failed there in the preceding run. No changes to code, assertions or timeout. Other failing headless files: chat-composer-field, chat-file-paste, chat-markdown-tables, chat-quiet-runs, chat-topic-touch-drag, dialog-sheet, font-size, mobile-bottom-nav, mobile-nav-morph, mobile-popup, scroll-memory and settings-plugins. These were not all isolated on base.

The three new Factory tests, Chrome canvas test, `nsh check`, gofmt, vet and all 179 Go packages with tests passed. No live dropdown check. Temporary mise 2026.12.7, Go 1.25.5 and Rust wasm target only. Local merge rolled back; no tag, release push or deployment. Still in `ready/`; final cleanup not applicable.

## factory · 2026-12-17 17:42

**Shipped.** Merged only FT272, reviewed head `bff86341ac7f1e228ec4e8a202822ea5c63adbc8`, on `release/hui-v0.3.182` at `0e29e7c843cc0d7eaa47970301562f9ac607004f`. Verified the remote branch and annotated tag `v0.3.177` after the atomic push. No linked issues or PRs to close. Retained `factory/FT272-factory-workspace-default` and all other branches.

**Checks.** The unchanged drag test timed out on both `b9341d90` and the merge when run in a throttled background process. Running the stock test runner as a separate local macOS app restored normal timer resolution: all 20 canvas tests passed, including the three new cases, with the drag at 19.0 s under the original 30 s limit. No code, test, or timeout changes. `nsh check` and the full Console script passed: 249 headless files, 12 Node checks and 13 Chrome files, zero failures. After a test database schema mismatch, the three affected Go packages and the full formatting, vet and Go test checks passed in fresh isolated homes (179 packages with tests). Temporary mise 2026.12.7, Go 1.25.5 and Rust wasm target only. No live dropdown check or device deployment.
