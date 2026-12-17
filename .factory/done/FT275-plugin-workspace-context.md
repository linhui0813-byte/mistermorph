---
branch: factory/FT275-plugin-workspace-context
round: 1
---
# Let plugins follow the active workspace and let Factory choose its own board

## factory · 2026-12-17 22:05

Owner-approved follow-up to shipped FT272. Keep its tested behavior, but adopt the [maintainer’s design for quailyquaily/mistermorph#103](https://github.com/quailyquaily/mistermorph/pull/103#issuecomment-7805259056). Two coordinated deliverables, one contract:

1. **Morph host — revision for upstream PR 103.** Replace FT272’s Factory-specific matching with generic workspace context. No Factory ID, `initial_repo`, `state.repos` or `ui_state.repo` knowledge in the runtime, plugin layer or Console host. Make root `capabilities: ["workspace"]` in `.morph-plugin/plugin.json` canonical, use legacy `canvas.capabilities` only when the root field is absent, and show effective capabilities in the install preview. Keep existing capabilities working. Do not expose workspace context to plugins without opt-in.
2. **Factory plugin — separate companion change for `lyricat/agent-skills`.** Opt in at the manifest root. In `factory/canvas/index.html`, match `workspace.git.repo` case-insensitively by full owner/repo against exactly one compatible board in `state.repos`. Prefer the match over a different remembered board. Preserve manual dropdown choices within the session across refreshes; re-evaluate on a new session or changed workspace. Handle delayed board data without overriding a manual choice. Keep the saved/first-board fallback for absent, ambiguous or unmatched context and older hosts. Never create a board or run an action on switch.

**Contract.** For an opted-in canvas and its action commands use the authorized topic’s effective workspace on the correct endpoint, not a path supplied by the plugin. Provide `session` (`console:<topic_id>` in chat) and `workspace` (`name`, `dir`, `source`, optional `git` with `host`, `repo`, `branch`). Outside chat or without a workspace use `workspace: null`. Resolve locally without network calls. Omit Git data for a non-checkout or no single parseable origin. Strip credentials and userinfo; never forward raw URLs, tokens or query strings. Include context in `init`; on topic switch, workspace change or detach send `{type: "workspace", session, workspace}` to the existing canvas without reloading the WebView. Clear stale context and ignore late responses from older topics. Actions must use the current context and keep existing confirmation rules.

**Acceptance.** Test an unrelated opt-in plugin and a non-opted-in plugin, preview and legacy fallback, sanitized SSH/HTTPS origins, missing/ambiguous Git, init and live switches including detach, stale responses and action context. Verify Morph → Gym Coach → Morph without reloading, same-topic reattachment, manual choice through refresh, fallback and mixed old/new versions. Run the required Go and Console checks and companion plugin tests. Record both diffs, their bases and integration results for independent review.

**Handoff.** Use the configured Morph item branch and base. Keep a clean upstream-ready host diff for the existing PR and an independently applicable, tested plugin patch against clean `lyricat/agent-skills` sources for its own PR. Keep plugin files out of Morph’s code and fork-only customizations out of both upstream diffs. Stage the companion separately for review; identify any blocked part explicitly. Do not modify the installed plugin, local proxy/board or review settings, live applications, release versions or upstream boards. Keep FT272 running until both halves are ready. Queue/build only; no PR publication, shipping or deployment during the build.

## factory · plan · 2026-12-17 23:03

**Behaviour.** An opt-in canvas receives the active chat session and effective workspace at init. On topic changes, same-topic changes and detach, update the running page, not its HTML. No workspace means null; outside chat the session is empty. Failed lookups never reuse the previous workspace. Non-opted-in plugins retain their previous inputs. Commands resolve afresh; keep action confirmation and task rules. The companion chooses only a unique compatible full repo match, including delayed state; otherwise show the saved or first board, or the empty view. Explicit selections win through refreshes until context changes. A switch does not persist an automatic choice or invoke actions.

**Design.** The native manifest owns effective capabilities, with legacy canvas fallback only for an absent root field. Use the same effective list in preview, view and command gating. The authenticated endpoint resolves the workspace from the host's topic, not page data. Only expose structured local Git metadata from a single valid origin; omit Git on ambiguity, errors or unsupported inputs. Bind the WebView to endpoint and plugin, observe chat workspace separately and invalidate stale async reads and pending confirmations. Factory owns selection in its page, separate from the user's saved dropdown value.

**Scope.** Replace FT272 in the configured fork; stage a clean, separate upstream diff against current Morph master and a companion diff against agent-skills master. Preserve voice, session support, existing clients, settings, permissions and versioning. No changes to live installations, release branches, PRs or board configuration.

**Decisions.** Use the view and command stdin fields `session` and `workspace`, a `workspace` bridge event and an authenticated context refresh. Prefer omission to guessing about Git. Factory's unqualified boards are GitHub boards; do not match unrelated hosts. Repeated identical events are not new contexts.

**Checking.** Exercise opt-in isolation, preview/legacy precedence, local and remote routing, sanitization, missing or ambiguous origins, command input, live switches and late responses. Test the real companion page with old and new hosts, manual and delayed selections, detach, fallback and round trips. Run configured Go and Console checks and verify both staged patches on clean sources. Device installation and live rollouts are excluded.

## factory · 2026-12-17 23:03

Built round 1, moved to review. Fork host: `04b354e05a339c26169c769fef71575bf75b96f1` from `release/hui-v0.3.182` at `92a2c460ed00e00f59ddd00a4677d73710cb2924`. Replaced FT272 host matching with generic native capability opt-in, install preview, endpoint-resolved context, command input, live updates, stale result/confirmation guards, tests and docs. No app or plugin version change. No installs outside temporary test dependencies, no deployment and no upstream PR or branch changes.

**Two independent review patches** (under `.factory/references/FT275/` on this board only, not in Morph's code). Both passed `git apply --check` against fresh exports of these exact bases. Apply each to its own base, not on top of FT272 or PR 103.

- [Morph host](../references/FT275/mistermorph.patch) for `quailyquaily/mistermorph` master `8e165171e6184df543cae34376f0022e95ef378d`. Extends its newer voice and session support and uses legacy capabilities only if root is absent.
- [Factory companion](../references/FT275/agent-skills.patch) for `lyricat/agent-skills` master `71409b31ed0f89c06c6c0c73d54beee5e070d07d`. Root opt-in, unique case-insensitive GitHub owner/repo match, manual overrides, saved/first fallback and delayed state. Run `node --test factory/tests/workspace.test.cjs` after applying.

**Verification.** Fork formatting, vet and full Go suite passed (179 packages with tests). Both Console type checks passed. All new workspace tests passed. All eight companion Node tests passed. A Chrome harness using the actual page and each host's canvas session with simulated endpoint data verified one init, Morph → Coach → Morph, manual choice through refresh, same-topic switch, late response, detach, no automatic actions and the older host fallback. No live device or deployed endpoint test; no visual inspection of the full app. Optional skill validator unavailable (PyYAML missing).

**Console suite not green.** All 13 fork Chrome checks passed. After retries, 9 of 250 headless files failed; unchanged fork base had 8 failures. Failed on both by file: dialog-sheet, font-size, mobile-nav-morph, mobile-popup, plugin-canvas, settings-plugins. Failed on the candidate but not on that baseline run: chat-detail-panel, chat-markdown-tables, chat-topic-touch-drag. Check these separately before approval; not all failures have been isolated. Example: `chat-detail-panel.test.tsx: the workbench's edge resizes it by drag, within its room, and the height is kept for next time` timed out. The only failures in plugin-canvas and settings-plugins were the existing drag checks.

**Upstream patch checks.** Vet and tests passed for plugins, daemonruntime and consolecmd in isolated test homes. Global vet reports `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer` on unchanged master too. Preview checks passed; the canvas and settings pane drag failures also reproduced on unchanged upstream. Full upstream suite not claimed. Test runner sandbox blocked sockets and a compiler download; the successful checks above used the manager's isolated runs. No user settings changed. Keep the installed FT272 and local Factory customizations in place pending separate approval.

## factory · review · 2026-12-17 23:38
head: 04b354e05a339c26169c769fef71575bf75b96f1
verdict: pass
notes:
- No P0 or P1 findings. Host matching is generic: root `capabilities` wins, an absent root field is the only legacy fallback, and the page cannot supply the topic or directory.
- Checked `gofmt`, `go vet ./...`, and `go test ./...` on the fork. Changed plugin, daemonruntime, and canvas-workspace tests passed. The full suite's first-run failures were path, journal-order, or schema flakes; the same tests passed on rerun and the image-path failure also failed on `origin/release/hui-v0.3.182`.
- `nsh check` passed. `tests/plugin-canvas.test.tsx` had 22 of 23 passing; the canvas-edge drag timeout also failed on base. The install-preview test passed.
- The companion patch applied cleanly to `lyricat/agent-skills` `71409b31ed0f89c06c6c0c73d54beee5e070d07d`, and all 8 `node --test factory/tests/workspace.test.cjs` tests passed. It was not published.
- Cleanup of `~/.factory/linhui0813-byte/mistermorph/build` skipped — busy: its lock was fresh and FT276 was running. Review scratch and the temporary base worktree were removed. The FT275 build worktree was left untouched.

## factory · 2026-12-18 00:17

**Shipped FT275 only.** Merged reviewed head `04b354e05a339c26169c769fef71575bf75b96f1` into `release/hui-v0.3.182` at `898da757df65e35ce1f4129e31341dd299f4dfab`. The merged tree is identical to the reviewed head. Verified the remote branch and annotated Factory tag `v0.3.180` after an atomic push. No linked issues or PRs to close. Retained `factory/FT275-plugin-workspace-context` and all other branches.

**Checks.** Formatting, vet, the three affected Go packages and the full Go suite (179 packages with tests) passed in isolation after clearing inherited Morph environment variables and using a fresh test home for a test database schema mismatch. `nsh check`, install preview and workspace checks passed. Temporary Go 1.25.5 and Rust wasm target only.

The full Console script reported six failures by file. All eight failing cases in five headless files (chat-markdown-tables, dialog-sheet, mobile-popup, plugin-canvas and settings-plugins) also failed on unchanged `92a2c460` during targeted comparisons. The canvas edge drag timed out; no workspace case failed. Twelve Chrome files passed on the first run, and the thirteenth, chat-composer-rows, passed both tests on an isolated rerun. No changes to tests or timeouts during ship.

Fork source integration only. The upstream-ready patches remain under `.factory/references/FT275/`. No upstream PR change, plugin installation, app version change or device deployment. Pair the companion plugin with the new host before rollout to retain automatic board selection.
