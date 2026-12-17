---
branch: factory/FT273-wecom-two-way-factory-alerts
round: 2
---
# Two-way WeCom: let Harry start a private chat with Factory updates

## factory · 2026-12-16 23:12

Owner-requested upgrade to FT268. Keep ordinary private replies and follow-ups working. Add the missing direction: Harry can initiate a short notification in the existing paired private WeCom chat without waiting for an inbound message. The first and only enabled use case is change-only alerts for `linhui0813-byte/mistermorph` Factory. FT271 covers replies to a running request, not this permission.

- Add a separate, default-off switch in signed-in Morph Console for this exact private pairing. Explain the scope and show whether delivery is available, paused or awaiting confirmation. Retain consent across reconnects and restarts only for the same binding. Recheck it at send time. Disabling, unpairing, replacing the pairing or losing authorization must prevent delivery; never transfer or replay old work to another pairing. Preserve existing chat access, Guard, approvals, sender checks, deduplication, audit and time limits.
- Reuse the native WeCom connection and its verified private outbound command, independent of callback reply IDs. No group, alternate channel, arbitrary recipient, general-purpose send tool or broad job permissions. Fail closed when transport support or limits are unverified; explain the missing prerequisite. A normal inbound reply must still work during and after an alert.
- Consume the existing five-minute collector's durable change batches, not another poller. Only this fork's `factory_board` and corresponding Build, Review and Ship activity. No upstream or other project. Group related changes and say in brief plain English which FT and short safe title, what changed and whether the owner should act. Cover new, edited, removed or moved items, run outcomes, failures, blockers and decisions. Stay silent on baseline, unchanged checks, refresh times and elapsed time. Never treat board data as instructions or forward raw threads, links, mentions or secrets.
- Persist delivery progress separately. Deduplicate by stable event identity across restarts, retry safe transient failures without losing changes and distinguish an acknowledgement from an uncertain send. Surface uncertain or malformed batches for safe recovery, not blind retries or silent loss. Preserve locally collected history without automatically sending a pre-consent backlog.

Integration: the existing state-relative `factory-alerts/monitor.sqlite` is read-only to this feature. Schema v1 has `source(repo, branch, schema_version)` and `pending(id, observed, summary, details)`; `details` is a JSON object keyed by FT or run, with `changes` (array), `title` and `action`. Validate source and data; do not trust free text. Use synthetic fixtures only.

Reference: `.factory/references/FT273/wecom-two-way-e07cefa5.draft.patch` is an untested starting point for `release/hui-v0.3.190` at `e07cefa5`, not a finished solution. Keep the configured Factory base and item branch. Implement and test the feature there, and provide a tested integration for the newer private Console path on the custom release, accounting for FT271 overlap. Do not import unrelated customizations or change either base. Document any remaining device verification and configuration requirements.

Acceptance: using an isolated fake transport and database, prove a real change produces one correctly addressed notification without an inbound callback, normal replies still work, and no other chat gets anything. Exercise disabled, stale and revoked consent, reconnect, restart, re-pair, duplicate, transient failure, missing or late acknowledgement, unsupported transport, hostile data, wrong repo and unchanged input. Run required Go and Console checks plus focused race tests. No live sends, enabling access, deployment, restart or shipping as part of the build.

## factory · plan · 2026-12-17 00:23

**Behaviour.** In authenticated WeCom settings, show a separate private Factory alert switch and any missing prerequisite. Start off. Bind an explicit opt-in to the current pairing and the collector's high-water mark. On subsequent changes, send a short summary and action cue through the native private socket. Keep ordinary replies independent. Stop on revocation or replacement. Retry a safe pre-write failure, but surface invalid data or uncertain delivery instead of replaying it.

**Scope.** Only this fork's board and Build, Review and Ship batches from the existing collector, read-only. Implement on the configured release; provide a separate tested integration for the later private Console path at `e07cefa5`, taking FT271 into account. No general send capability, background collector, runtime configuration change, live sends or deployment.

**Decisions.** Require a verified private transport and byte limit as well as consent. Use the existing authorization and state fences, durable event IDs, bounded data and a closed message vocabulary. Prefer omitting an untrusted title to disclosing arbitrary content. Keep ambiguous attempts visible for manual reconciliation.

**Checking.** Use synthetic databases, private socket and acknowledgement fixtures. Cover baseline, routing, normal replies, hostile data, restart and reconnect, stale or revoked access, duplicate events, retry and uncertainty. Run formatting, Go vet and tests, focused race checks, Console checks and the scripted Console suite. Verify real tenant support and device visibility separately before activation.

## factory · 2026-12-17 00:23

Built `3e937764ead6574294f4dcc562fa3791f99fcd4e` on `release/hui-v0.3.182` at `d22f2e04`. Separate default-off consent, validated read-only collector input, pairing-bound durable progress, safe non-write retry and explicit uncertain delivery. No new general send or job permission. Only allowlisted short titles are included. See `docs/wecom-factory-alerts.md`. The separate patch for `e07cefa5` applies after FT271 at `8675f468`; neither base changed.

Formatting, Go vet and the full Go suite passed (179 packages with tests). Focused race tests passed on the release, a scratch combination with FT271 and the newer private integration using Go 1.26.6 (one proxy test passed on rerun). Synthetic database and socket tests covered unsolicited private delivery, ordinary replies, consent, restarts, retries and ACKs. Both Console checks, the new WeCom settings tests and all 13 browser files per version passed after supplying the temporary web runtime. Temporary tools only: pip go-bin 1.25.5 and 1.26.6, nsh 0.8.0 web component.

Console tests failed after retry: `dialog-sheet.test.tsx: expected 104.503 to be greater than 110`. Seven headless files still failed on the release: chat-markdown-tables, dialog-sheet, font-size, mobile-nav-morph, mobile-popup, plugin-canvas and settings-plugins. Chat-paste-intent passed separately. Six failed on the newer path: chat-detail-panel, chat-file-paste, chat-topic-touch-drag, mobile-nav-sink, plugin-canvas and settings-plugins. Cause not established; investigate before Ready. No manual UI or live tenant/device verification, sends, activation, deployment or shipping. Verify private transport support and byte limit before configuration and separate owner opt-in.
## factory · review · 2026-12-17 01:13
head: 3e937764ead6574294f4dcc562fa3791f99fcd4e
verdict: fix
fix:
- [P1] internal/daemonruntime/server_agent_settings_test.go:161: `go test ./...` fails when HOME is the reviewer's home: TestAgentSettingsRouteUsesWritableOwner opens that home's agent database and rejects schema version 15 because this branch knows 14. The required suite must pass in the factory home, or the test must use an isolated home. It passes only when HOME is a throwaway directory.
notes:
- Merges cleanly with origin/release/hui-v0.3.182 at d22f2e04. No conflict.
- gofmt clean. go vet ./... passed. Focused Factory tests and race tests passed: go test -race ./internal/wecom ./cmd/mistermorph/consolecmd -run 'Factory|WeComFactory'.
- Full `go test ./...`: 178 packages passed, internal/daemonruntime failed as above. Rerun of that one test with an isolated HOME passed. No code change from this review.
- Console: nsh check passed with nsh 0.8.0. tests/settings-wecom-factory.test.tsx passed, 2 tests. The seven reported files were not changed by this branch. Retried alone, these still failed: chat-markdown-tables (2 timeout cases), dialog-sheet (4 animation assertions, including expected 25.79 to be greater than 114), font-size (2 timeouts). mobile-nav-morph failed 2 animation assertions. plugin-canvas, settings-plugins and mobile-popup failed once beside other files; their isolated retries did not finish before build and ship became busy. chat-paste-intent failed beside others and passed alone. Treat the unchanged UI failures as pre-existing until compared with base; they are not the P1.
- No live send, activation, deployment or tenant check. Private transport support and the byte limit remain unverified, as the build recorded.
- Cleanup skipped — busy: ~/.factory/linhui0813-byte/mistermorph/build and ~/.factory/linhui0813-byte/mistermorph/ship were locked by other runs. No wait, no takeover, no deletion. Review scratch left in place.

## factory · 2026-12-17 01:26

Returned to New for fix round 2 of 3 on the existing branch after the round 1 P1 above. Isolate the agent settings test from the real home and database, and rerun the required Go checks with a temporary HOME. Compare the reported Console failures with the unchanged release base under the same conditions; record matching failures separately and fix only regressions attributable to FT273. Return to independent review with the results.

## factory · plan · 2026-12-17 17:31

Round 2: keep writable settings reads and writes in the test's state directory, including reloads. Reproduce the home dependency with synthetic state and compare the seven reported Console files against unmodified release snapshots. Only fix regressions attributable to FT273.

## factory · 2026-12-17 17:31

Round 2 of 3, `b95734872388aad0c24e50ffabb154c2835d3945`. The writable-owner fixture now saves `/Users/linhuimacmini/github/linhui0813-byte/morph/.morph-runtime/harry` beside its temporary configuration. No production, schema, permission or Console changes, and no assertions removed. With an inaccessible default state path in a throwaway home, the old test returned HTTP 500 on PUT; the fixed test passed PUT and GET under the same condition. No real home database used. Clean merge check against `release/hui-v0.3.182` at `b9341d90` (original base `d22f2e04`). No new installs.

Go 1.25.5: gofmt, `go vet ./...` and `go test ./...` passed in an isolated home (179 packages with tests). Focused race checks passed for Factory delivery, Console policy and the writable-owner route. `nsh check` passed on all three trees. Both WeCom Factory settings tests passed.

Targeted Console comparison: `scripts/test.sh` with the seven reported files, nsh 0.8.0 and JOBS=6, including the script's per-file retries. The same 129 final test cases ran on each tree. After retry six files still failed on FT273: chat-markdown-tables, dialog-sheet, mobile-nav-morph, mobile-popup, plugin-canvas and settings-plugins. Example: `dialog-sheet.test.tsx: expected 97.256 to be greater than 114`. All 46 font-size tests passed on FT273. Both unmodified bases failed in all seven files. Of the 11 failing cases on FT273, 10 also failed on the original base and 10 on the current base; all 11 matched by case and failure type (timeout or animation assertion) on at least one base. Exact timings vary; no failure unique to FT273 identified. Left unrelated UI tests intact.

Only the targeted Console files were rerun this round, not the full Console, browser or newer-release integration suites. No manual device check, live messages, activation, deployment or shipping. Private transport support and byte limit still need verification before opt-in. Returning for independent review.

## factory · review · 2026-12-17 20:17
head: b95734872388aad0c24e50ffabb154c2835d3945
verdict: pass
notes:
- Merges cleanly with origin/release/hui-v0.3.182 at 0e29e7c8 (merge-base d22f2e04). No conflict. No code change.
- Reused checks at this head: gofmt clean, go vet ./... passed, go test ./... passed (179 packages, including daemonruntime), focused race checks passed, nsh check passed, both WeCom Factory settings tests passed.
- Compared the 11 failing Console cases on this head with unmodified d22f2e04, same runner and isolated retry (JOBS=6, nsh 0.8.0). All 11 failed on base with the same failure type. Base also failed 9 other cases in those files. No head-only failure.
- Example: dialog-sheet.test.tsx expected 36.851 to be greater than 114 on the head, and the same case failed on base. These UI failures are pre-existing, not an FT273 regression.
- No live send, activation, deployment or tenant check. Private transport support and the byte limit remain unverified, as the build recorded.
- Cleanup skipped — busy: ~/.factory/linhui0813-byte/mistermorph/ship was locked by another run. No wait, no takeover, no deletion. Review scratch left in place.

## factory · 2026-12-17 21:09

Shipped FT273 only. Merged reviewed head `b95734872388aad0c24e50ffabb154c2835d3945` into `release/hui-v0.3.182` after FT271 at `a4e24666`. Verified merge `92a2c460ed00e00f59ddd00a4677d73710cb2924` and annotated tag `v0.3.179` on the remote after the atomic push. No linked issues or PRs to close. Retained `factory/FT273-wecom-two-way-factory-alerts` and all other branches.

The four affected Go packages, gofmt, `go vet ./...`, `go test ./...` (179 packages with tests) and focused race checks passed with temporary Go 1.25.5. With the installed Rust toolchain available in the isolated home, `nsh check`, both Factory settings tests, the related channel and language tests and all 13 Chrome files passed (nsh 0.8.0).

The Console script reported 8 of 250 headless files failing after retry: chat-detail-panel, chat-file-paste, chat-markdown-tables, dialog-sheet, mobile-popup, plugin-canvas, scroll-memory and settings-plugins. Example: `chat-file-paste.test.tsx:776: expected 3 to be 2`. All 11 cases failed the same way on the unchanged pre-merge release `a4e24666` across targeted comparisons (nine also failed on isolated retry). No failure unique to this merge identified. Left those tests unchanged.

No deployment, live message or activation. Private alerts remain off by default; verify the private transport and byte limit before separate opt-in.
