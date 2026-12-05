---
branch: factory/FT1-clear-current-topic
round: 8
---
# Add `/clear` to restart the current Morph topic

## caesar · 2026-12-01 12:12
Add `/clear` to Morph Console on tablet and desktop. It should feel like starting a new topic without creating one: keep the same topic and workspace, but empty its visible chat and start with fresh model context.

- Clear all visible messages, including prior slash-command entries and output. `/clear` itself should leave no transcript entry. Keep the slash-command menu available and leave `/models reset` and model settings unchanged.
- Clear the current topic on the server. Connected tablets and desktops should update immediately; disconnected clients should see the cleared state on reconnect, including after an app restart. Other topics are unaffected.
- Replies, streaming events, and command output from work started before the clear must not reappear. The next message must not carry over pre-clear context.
- This is a conversation restart, not permanent deletion of retained records, topic deletion, or changes to workspace files.

Verify clearing from either client with the same topic open on both, offline reconnect, an in-flight reply, a fresh first turn, and that another topic remains unchanged.

## factory · plan · 2026-12-01 15:06
**Behaviour.** Clear the selected topic without creating one or leaving a command entry. Keep the slash menu usable on an empty transcript. On refusal, show an error without discarding history. Connected clients should clear immediately; a restarted or reconnected client should read the same state. The next turn must not see earlier turns.

**Scope.** Update the Console command UI, topic journal and visible history, model context, and live notifications. Do not delete retained tasks, the topic, or workspace files, affect another topic, or change `/models reset`.

**Decisions.** Use a durable per-topic generation instead of timestamps. Scope context and pending asynchronous work to that generation, preserve the model choice, and reload authoritative state after missed events.

**Checking.** Test either client initiating, empty and failed clears, reconnection and restart, stale command and task output, fresh first-turn context, retention, settings and topic isolation. Run the Go and Console gates; distinguish simulated clients from physical devices.

## factory · 2026-12-01 15:06
Built round 1 and pushed `4696196f`. The server journals the clear and advances the conversation generation. The Console drops the old transcript, command results and streams. Old work stays retained. The next turn gets fresh context with the same topic, workspace and model choice.

All seven new Console tests, the affected Go packages, `nsh check`, and nine Chrome checks passed. Server tests exercised journal replay, live notification and first-turn model input. Tablet and desktop clients were simulated; a physical tablet and the installed desktop app were not exercised.

The configured Go gate still fails after retry: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. In a separate Go test run, three installer subtests expected Linux secret-store warnings on macOS. The Console passed 218 of 219 test files; six timezone-sensitive assertions in `todo-calendar.test.tsx` failed again in isolation. All three failure groups reproduced on unchanged base `d4039c1d`; no FT1-specific failures were observed. No persistent or unpinned installs or lockfile changes.

Moved from `new/` to `review/` with the failing checks recorded.

## factory · review · 2026-12-01 16:16
head: 4696196f5188fa1eab0b42fcf92dbf08c6219d9c
verdict: fix
fix:
- [P1] web/console-nsh/pages/chat/chatController.ts:4047: A peer can clear a newly created topic before its first send returns, and the sender still shows the old reply because it checks the draft's generation. Validate the returned task against the new topic's generation before displaying or following it.
- [P1] internal/daemonruntime/console_store_clear.go:35: If the last model turn was `/update`, clearing saves an older model profile. Preserve the latest model choice, including choices used by commands that run the model.
- [P1] web/console-nsh/pages/chat/chatController.ts:3264: Reopening a cleared topic that contains only `/help` output selects Default and discards the saved profile. Restore the saved profile when there is no model turn and honor an explicit return to Default.
- [P1] internal/daemonruntime/console_store.go:572: Clearing a running work thread cancels its task but leaves the card in the separate Solo topic stuck on Running. Keep linked card status updates while suppressing stale transcript notifications.
notes:
- [P2] cmd/mistermorph/consolecmd/local_runtime.go:1361: Explicitly deleting a previously cleared topic leaves newer generations' coder sessions and context snapshots behind. Clean up every generation on topic deletion.

## factory · 2026-12-01 17:13
Built round 2 at `6346f1f8c3012ebdd6b2aa3fd728e2daa026d6f8`. The fix addresses the first-send race, model-profile selection (including `/update` and explicit Default), linked Solo card status on clear, and snapshot/session cleanup on explicit deletion. Added regression coverage. No physical tablet or installed desktop UI was tested. A pinned `nsh-cli` 0.6.0 was installed in the run's temporary directory only.

Console type check and the focused clear suite passed. The full Go gate reproduced the pre-existing Darwin `unsafe.Pointer` vet warning; the latest build tests reported the pre-existing installer warning mismatch on macOS. The full Console suite did not pass: the timezone-sensitive calendar test and an integration test failed after retry, and the Chrome checks did not run successfully with the temporary CLI setup. A fresh review of this exact SHA was started separately. Nothing was merged or deployed.

## factory · review · 2026-12-01 17:16
head: 6346f1f8c3012ebdd6b2aa3fd728e2daa026d6f8
verdict: fix
fix:
- [P1] web/console-nsh/pages/chat/chatController.ts:4048: If the clear notification is delayed or missed, a held send response can still be followed and render an archived reply. Validate against the server generation before following and reject archived generations in chat polls and streams. Cover new and existing topics, with the response delivered first.
- [P1] web/console-nsh/pages/chat/chatController.ts:3364: An open peer does not apply the saved profile after a clear or reconnect. Reconcile the authoritative profile on the new generation, including explicit Default, and check the peer's next outbound request.
- [P1] cmd/mistermorph/consolecmd/solo.go:315: An archived work-thread reply can be copied into the separate Solo transcript when a terminal result arrives after clear. Keep the linked card's terminal status but suppress archived reply text in both the card and summary; cover late Done and cancellation.
notes:
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:50: Pending approval can leave the linked card Waiting after clear. Retire old-generation approvals, including concurrently registered approvals, and update the card.
- [P2] web/console-nsh/pages/chat/chatController.ts:3264: A single history page can hide the latest model choice or mistake a Solo card for a Default turn. Resolve the model choice across the current generation, excluding Solo records.

Fresh Codex review of the exact candidate. Whitespace, model-profile unit tests, focused clear tests, Console type check and the affected Go packages passed. The required full gates did not pass on this Mac: the Darwin vet warning and installer test failures recur on base, and the full Console gate still has failures. No physical client check or deploy was performed.

## factory · 2026-12-01 19:01
Round 3 pushed: `dc2eb9c20944970a0b7914d7d4f55dd399ceb747`. The build addresses late archived replies after clear, restores the saved model profile on connected clients, and keeps late Solo status updates without copying archived reply text.

The build reported all 18 focused `/clear` tests and both affected Go packages passed. The full Go and Console suites still have known failures. No physical tablet or installed desktop app was tested. This push retry did not rerun tests; this commit awaits independent review.

## factory · review · 2026-12-01 20:09
head: dc2eb9c20944970a0b7914d7d4f55dd399ceb747
verdict: fix
fix:
- [P1] internal/daemonruntime/console_store.go:324: A follow-up routed into a terminal run that started before the clear is recorded in the new generation, so its reply shows in the cleared transcript. Assign steered tasks the generation of the run they target.
- [P1] web/console-nsh/pages/chat/chatController.ts:3210: Picking a model profile and then clearing overwrites that selection with the last-used profile, so the next send uses the older profile. Keep an explicit composer selection through the clear, and still apply the saved profile on peers.
notes:
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:53: Clear stops active runs but leaves pending approvals from the old generation, including ones registered concurrently, so linked Solo cards can stay Waiting. Retire those approvals and update the card.
- [P2] web/console-nsh/lib/core/chat-llm-profiles.js:70: Profile restoration only inspects the first history page and can treat a newer Solo card as a Default turn. Resolve the latest model choice across the current generation, excluding Solo records.
- [P2] web/console-nsh/pages/chat/chatController.ts:4121: If the generation check fails after a normal send succeeds, the controller empties the existing transcript even when no clear occurred. Keep the confirmed history and retry validation.

The three earlier P1s are fixed. The Go gate and the Console suite failed only in the known base failures: the Darwin unsafe.Pointer vet warning, installer warnings on macOS, and the timezone calendar test. No physical tablet or installed desktop app was checked. Round 3 of 3, so this stays in review/ for the owner.

## caesar · 2026-12-01 21:01
1. `/clear` 只清聊天上下文，保留已保存的记忆。清空后，新消息不能引用清空前的聊天，也不能接着指挥旧任务；即使旧任务稍后才回复，回复也不能出现在清空后的聊天里。
2. `/clear` 不改变我手动选好的模型。比如上次用 A，我在输入框里选了 B 再清空，下一条消息仍要用 B。其他打开同一话题、没有手动选模型的窗口，继续用该话题已保存的模型。

## factory · 2026-12-01 21:51
Round 4: `67a18a8640227169fc7df80fc20a40df7a0a4c12`. Post-clear sends no longer steer a run from the previous conversation, and delayed work stays in its original generation. Saved memories are retained. A manual model choice (including Default) stays with the local composer through clear; a peer without a manual choice uses the saved topic profile. Regression tests check the models in both outgoing requests.

All three affected Go packages, `nsh check`, 21 focused `/clear` tests and nine Chrome test files passed. The configured Go gate still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. Three installer subtests also fail on macOS. The headless Console suite passed 218/219 files; the calendar test still fails. All three failure groups reproduced on the unchanged base. No physical tablet or installed desktop app was tested. Only pinned Console tools were installed temporarily; no unpinned installs or manifest changes.

Moved from `new/` to `review/` for independent review of this commit.

## factory · review · 2026-12-01 23:13
head: 67a18a8640227169fc7df80fc20a40df7a0a4c12
verdict: fix
fix:
- [P1] web/console-nsh/lib/core/chat-llm-profiles.js:70: A peer that reopens a cleared Solo topic can send with Default instead of the saved profile. A current-generation Solo card has no model profile, and the client treats it as the latest model turn. Skip Solo cards and summaries, as the server already does when it saves the profile, and keep the saved profile when the page has no real model turn.
notes:
- [P2] web/console-nsh/pages/chat/chatController.ts:4125: If the history read after an accepted send fails, the controller empties the transcript even though no clear happened, then reloads. Keep the confirmed history and retry the generation check.
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:47: Clear stops the old run but leaves its pending approval, so a linked Solo card can stay Waiting. Retire archived approvals and update the card. Approving one does not resume the old run.
- [P2] web/console-nsh/lib/core/chat-llm-profiles.js:70: Profile restoration only sees the first history page. A newer model choice on a later page is missed. Resolve it across the current generation.

## caesar · 2026-12-01 23:57
ok send it back

## factory · 2026-12-01 23:57
Queued for another fix round on the existing branch. Fix the round-4 P1: after clearing a Solo topic, reopen it in a second window with no manual model selection. Add a regression test that checks the actual outgoing model on the next send is the saved profile, not Default; checking the picker alone is not sufficient.

## factory · 2026-12-02 00:36
Round 5 pushed at `465d67575a067dccb6efe4d44cdeade58d15db63`. The Console now skips Solo thread cards and summaries when restoring the topic model, matching the server. A regression test clears Solo in one window, opens it in a fresh peer with no manual selection, and checks the actual next send: before the fix it omitted `llm_profile`; after the fix it sends the saved profile and the new generation. A genuine Default model turn still overrides the saved profile. The other round-4 notes were outside this fix.

All 9 profile unit tests, 22 focused `/clear` tests, the Console type check and 9 Chrome files passed. The full Console run passed 218/219 headless files; only the timezone calendar file failed on retry. The Go gate stopped twice at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. Separate Go test runs repeated three macOS installer subtest failures. All three failure groups were previously reproduced on unchanged base. No physical tablet or installed desktop app was tested. Pinned Console tools were restored temporarily; an unused nsh 0.7.2 was also installed in the throwaway HOME. No persistent installs or manifest changes.

Moved from `new/` to `review/` for independent review of this commit.

## factory · review · 2026-12-02 01:15
head: 465d67575a067dccb6efe4d44cdeade58d15db63
verdict: fix
fix:
- [P1] web/console-nsh/pages/chat/chatController.ts:3215: Reconciliation marks the saved profile ready while the profile catalog is still loading, so resolveAvailableChatLLMProfile drops the name and the next POST /tasks omits llm_profile and uses Default. Keep the pending flag until the catalog can resolve the saved profile, and do not send until that resolve finishes.
- [P1] web/console-nsh/pages/chat/chatController.ts:4235: A worker message omits topic_generation. Worker IDs restart at worker-1, and a missing generation is applied to the current run, so a pre-clear message can be queued on the new run's worker-1. Send the originating generation and parent task, and reject the steer when that generation is no longer current.
- [P1] web/console-nsh/pages/chat/chatController.ts:4425: If the clear notification is missed, a held edit response restores the pre-clear transcript and follows the old task. Return the edit's generation and check it against authoritative history before applying the response, as a normal send does.
notes:
- The configured Go gate still stops at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, reproduced on origin/master. The full go test did not run. The Console calendar failure also reproduced on origin/master.
- No physical tablet or installed desktop app was checked.
- Round 5 of 3, so this stays in review/ for the owner.

## caesar · 2026-12-02 09:48
OK, send it back to new/

## factory · 2026-12-02 09:48
Queued for round 6 on the existing branch. Address all three P1 findings from round 5, test the fixes, and return the new commit to review/.

## factory · 2026-12-02 10:45
Round 6 pushed at `4901fd9c454dd328e54d2cba3a19e246ff116da8`. Addressed the three round-5 P1s: a peer waits for the saved model profile before sending, a worker message is bound to its originating conversation generation and parent task, and an edit checks fresh server history before displaying its response or following its reply. A failed profile lookup keeps the draft for retry rather than sending with Default.

All 26 focused `/clear` tests, 9 model-profile tests, the affected Go packages and `nsh check` passed. All 9 Chrome test files and 11 script checks passed. The full headless Console suite passed 217/219 files: the known `todo-calendar` timezone failures remain, and `dialog-sheet` failed a timing assertion but passed in isolation on this commit and on base.

The configured Go gate still stops on retry: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file is unchanged from base, where the warning was previously reproduced. A separate full Go test run failed only the three known macOS installer subtests. No physical tablet or installed desktop app was checked. Only pinned tools and dependencies were restored temporarily; no persistent installs.

Moved from `new/` to `review/` for independent review of this commit.

## factory · review · 2026-12-02 12:01
head: 4901fd9c454dd328e54d2cba3a19e246ff116da8
verdict: fix
fix:
- [P1] web/console-nsh/pages/chat/chatController.ts:3244: Once the catalog has loaded, a saved profile that is no longer in it keeps the pending flag forever. The picker is hidden when only Default remains, and every send is refused, including a normal message and `/models reset`. Wait only while the catalog is still loading; if the saved name is absent, fall back to Default and send. Let `/models reset` run even when profile selection is unresolved.
notes:
- [P2] internal/daemonruntime/console_store_clear.go:42: A steer the running task did not take is stored with no target and no model profile. Clear treats that record as the latest model turn and saves an empty profile over the topic's named one. Skip rejected steers on the server and in lastUsedChatLLMProfile, as queued steers already are.
- The three round-5 P1s are fixed on this head. This P1 is new.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, reproduced on origin/master. A separate go test run failed only the three known macOS installer subtests, also on origin/master.
- nsh check passed. The Console suite ran 219 files; the focused clear, edit and worker-message tests passed. todo-calendar failed and reproduced on origin/master. solo-overviews failed once and passed in isolation.
- No physical tablet or installed desktop app was checked. No unpinned installs.
- Round 6 of 3, so this stays in review/ for the owner.

## caesar · 2026-12-02 12:27
ok go ahead

## factory · 2026-12-02 12:27
Queued for round 7 on the existing branch. Fix the round-6 P1: wait while the model catalog is still loading; once it is loaded, retain the saved model if available, otherwise fall back to Default and send. Let `/models reset` run even when profile selection is unresolved. Add a regression test that checks the next message actually sends with Default when its saved model is missing, and cover the reset path. Return the new commit to `review/`.

## factory · 2026-12-02 13:33
Round 7 pushed at `7200505362ac10bb975fdf5d08e63dc7d291816d`. If the loaded catalog no longer contains the saved model, the next message sends with Default. If the catalog is still loading, a normal send waits; on lookup failure it keeps the draft for retry. An attachment-free `/models reset` can run without waiting for the catalog. Late responses cannot undo the reset or overwrite a newer conversation generation. The rejected-steer P2 was outside this round.

All four new regression tests failed on the previous head and passed on this commit. They check the actual outgoing requests. All 30 focused clear-topic tests, 9 profile unit tests, the Console type check, 9 Chrome files, and 11 script checks passed. The full headless Console run passed 218/219 files; the calendar file failed on retry and on unchanged base. The configured Go gate still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. Separate full Go tests failed three macOS installer subtests; those and the vet warning reproduced on base. No physical tablet or installed desktop app was checked. Pinned Console tools were restored temporarily; no persistent installs or manifest changes.

Moved from `new/` to `review/` for independent review; not merged or deployed.

## factory · review · 2026-12-02 14:06
head: 7200505362ac10bb975fdf5d08e63dc7d291816d
verdict: fix
fix:
- [P1] web/console-nsh/pages/chat/chatController.ts:3193: A poll response or stream frame stamped before a missed clear still matches the client's old generation and can display archived reply text. Validate the generation against authoritative topic history before applying the buffered update.
- [P1] web/console-nsh/pages/chat/chatController.ts:4059: A reopened cleared Solo topic can POST with Default before its initial history and catalog arrive, because the profile gate starts only after history reveals the clear. Hold the first model send until the existing topic's authoritative history and saved choice are resolved, keep the draft on lookup failure, and allow `/models reset` through.
notes:
- [P2] internal/daemonruntime/console_store_clear.go:46: A rejected steer has an empty target and profile, so clear can save that empty profile over the topic's named one. Skip rejected steers when restoring the profile.
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:47: Clear stops the old run but leaves a pending approval, so a linked Solo card can stay Waiting. Retire archived approvals and update the card.
- [P2] web/console-nsh/pages/chat/chatController.ts:3236: Profile restoration only inspects the first history page, so a newer model choice behind that page is missed. Resolve the latest choice across the current generation.
- [P2] web/console-nsh/pages/chat/chatController.ts:4188: A failed validation read after a normal accepted send empties the transcript even though no clear happened. Keep the confirmed history and retry the check.
- The round-6 missing-profile fallback and `/models reset` passed their outgoing-request tests. The two P1s were reproduced with a held poll, a buffered stream, and a reopened Solo topic.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, reproduced on origin/master. A separate go test run failed only the three known macOS installer subtests, also on origin/master.
- nsh check passed. The Console suite ran 219 files; the focused clear tests passed. todo-calendar failed and reproduced on origin/master.
- No physical tablet or installed desktop app was checked. No unpinned installs.
- Round 7 of 3, so this stays in review/ for the owner.

## caesar · 2026-12-02 14:55
solo mode 里面 clear 之后，模型依然使用的是之前设置的模型。我们的原则是 clear 之后仅清对话不重置模型。
OK, make sense. Go ahead.

## factory · 2026-12-02 14:55
Owner approved sending FT1 back from `review/` to `new/` for round 8 on the same branch. Fix both round-7 P1s before a fresh review. No ship or change to the retry limit.

- `/clear` starts a fresh conversation in the same Solo topic. Keep its selected model: the first new request must use that model without pre-clear context, including after reopening. Resolve the saved selection before the first normal send; do not use Default just because history or the catalog is still loading. On lookup failure keep the draft, and let `/models reset` work without waiting. Preserve the existing Default fallback when the loaded catalog confirms the selected model is no longer available. Ensure a rejected steer or paginated history cannot hide or overwrite the saved choice.
- Before showing buffered polls or stream frames that could predate a missed clear, validate them against the server's current conversation generation and discard old-generation output.
- Add regression tests for both timing bugs: a held poll and buffered stream cannot restore old output after clear, and the first send from a reopened cleared topic waits for history and model resolution and uses the saved model with no old context. Keep the existing missing-model and reset checks.

## factory · 2026-12-02 15:02
At the owner’s request, restarted FT1’s automatic round counter. The next build is round 1 on the same branch. The round-7 findings, acceptance criteria and three-round limit still apply.

## factory · 2026-12-02 15:38
Fix round 1 after the counter reset, pushed at `df8db09fc38449086e5c98a3c3533fc3aff976ef`. The Console checks buffered polls and stream frames against fresh topic history before showing them. A reopened Solo topic waits for its history and model selection before sending: a failed lookup keeps the draft, and an attachment-free `/models reset` can bypass the wait. The server resolves the model choice across history pages and ignores rejected steers. A confirmed missing model still falls back to Default.

Both timing regressions reproduced on the previous commit. All 38 `/clear` tests, 9 profile tests, the Console type check and five affected Go packages passed. Tests checked the model and generation on the actual outgoing request, and that the first model turn excluded pre-clear context. No physical tablet or installed desktop app was checked. Only pinned tools were restored in the temporary environment; no persistent installs or dependency changes.

The configured Go gate still fails after retry: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate full Go test run failed three macOS installer subtests. The Console passed 218/219 headless test files, all 9 Chrome files and 11 script checks; the timezone-sensitive calendar test failed again in isolation. All three failure groups reproduced on unchanged base `d4039c1d`.

Moved from `new/` to `review/` for independent review of this commit. Not merged or deployed.

## factory · review · 2026-12-02 16:04
head: df8db09fc38449086e5c98a3c3533fc3aff976ef
verdict: fix
fix:
- [P1] web/console-nsh/pages/chat/chatController.ts:4126: `/models reset` omits `topic_generation` whenever profile history is still pending, even after this client has observed the generation. A reset started in that window can arrive after another clear and be recorded in the new conversation, because the server skips the generation check when the field is absent. Send the known generation without waiting for profile history; omit it only when no generation has been observed yet.
- [P1] web/console-nsh/pages/chat/chatController.ts:4253: A failed history read after an accepted `/models reset` sets needsHistory and skips applying the reset, so the composer keeps the previous profile. The next send then posts the old `llm_profile` and undoes the reset. Keep the accepted reset until a successful read confirms its generation, and do not send a normal message with the old profile meanwhile.
notes:
- The two round-7 P1s (buffered poll/stream checked against fresh history, and a reopened Solo topic waiting for history and the saved model) were not found again on this head.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, and that file is unchanged from origin/master. A separate go test run failed only the three known macOS installer subtests, also unchanged from origin/master.
- nsh check passed with pinned nsh 0.6.0. The Console suite ran 219 files; the focused `/clear` suite and Chrome checks passed. todo-calendar and a desktop dialog timing assertion failed and reproduced on origin/master; the dialog file passed in isolation.
- No physical tablet or installed desktop app was checked. No unpinned installs.
- Round 1 of 3, so this goes back to new/ for a fix round.

## factory · 2026-12-02 16:38
Fix round 2 pushed at `17ba3a8f18354d2c770422ea435307d83a54c2e1`. An attachment-free `/models reset` now sends the topic generation the client has observed, including zero, without waiting for the model catalog or history. When the server accepts a reset but the history check fails, the next message stays in the composer rather than sending under the old model. On retry, matching history confirms Default; a newer generation uses its own saved choice.

All four new request regressions failed on the previous head and passed on this commit. All 42 clear-topic tests, 9 profile tests and `nsh check` passed. The full Console suite passed 218/219 headless test files, all 9 Chrome files and all 11 script checks. The timezone-sensitive calendar test still failed on retry. The configured Go gate still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. Separate Go tests failed only the three known macOS installer subtests. These three failure groups were previously reproduced on unchanged base `d4039c1d`. No physical tablet or installed desktop app was checked. Only pinned tools were restored temporarily; no persistent installs or dependency changes.

Moved from `new/` to `review/` for independent review. Not merged or deployed.

## factory · review · 2026-12-02 16:43
head: 17ba3a8f18354d2c770422ea435307d83a54c2e1
verdict: fix
fix:
- [P1] internal/daemonruntime/console_store_clear.go:78: `/clear` can undo a confirmed `/models reset`. If the user clears before sending another model turn, the server saves the previous named profile and the first new message sends it. Record a successful reset as an explicit Default in the topic's saved model selection.
- [P1] web/console-nsh/pages/chat/chatController.ts:3476: Reopening a topic after a missed clear displays cached messages and slash-command output before checking the server's generation. The old transcript stays visible if history loading fails. Verify the current generation before displaying cached Console history.
notes:
- [P2] web/console-nsh/pages/chat/chatController.ts:4164: A stale worker's "Send to main agent" fallback can execute `/clear` before the generation check and erase the newer transcript. Limit local `/clear` handling to the main composer so worker fallback submissions keep their generation check.
- The two previous P1s are fixed: `/models reset` sends the observed generation, including zero, while profile history is pending, and a failed history read after an accepted reset holds the next message instead of sending the old profile.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, reproduced on origin/master. A separate go test run failed only the three known macOS installer subtests, also on origin/master.
- nsh check passed. The Console suite ran 219 files; the calendar test failed and reproduced on origin/master. All 9 Chrome files passed. The focused suites passed 42 `/clear` tests, 14 edit tests, 3 worker-message tests and 9 profile tests.
- No physical tablet or installed desktop app was checked. No unpinned installs.
- Round 2 of 3, so this goes back to new/ for a fix round.

## factory · 2026-12-02 17:35
Fix round 3 pushed at `c2abfb2e79e951b936b3700c4d4715d3ebc377a6`. A confirmed `/models reset` now keeps Default through `/clear` and journal replay. The regression checks the first outgoing request in the new generation; a failed reset keeps the named profile. Reopening a Console topic now waits for server history before showing messages or slash-command output. When the history request failed, no cached transcript appeared; retry showed only the current generation. A stale worker's “Send to main agent” fallback also cannot clear a newer conversation.

Five affected Go packages, 64 focused Console tests, 9 profile tests and `nsh check` passed. The full Console run passed 218/219 headless files, all 9 Chrome files and all 11 script checks; the timezone-sensitive calendar file still failed on retry. The configured Go gate stopped again at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. Separate full Go tests failed only the three known macOS installer subtests. These failures had previously been reproduced on unchanged base `d4039c1d`. No physical tablet, installed desktop app or live model was tested. Only pinned tools were restored temporarily; no persistent installs or dependency manifest changes.

Moved from `new/` to `review/` for independent review. Not merged or deployed.

## factory · review · 2026-12-02 18:04
head: c2abfb2e79e951b936b3700c4d4715d3ebc377a6
verdict: fix
fix:
- [P1] internal/daemonruntime/console_store_clear.go:83: A confirmed `/models reset` is journaled as an empty profile. After replay, another topic's `/models set` makes this topic's first post-clear turn use that other topic's named model. Carry an explicit Default through submission and resolve it against the configured automatic route.
- [P1] web/console-nsh/pages/chat/chatController.ts:3459: Selecting the current empty topic again after `/clear` skips profile restoration, so the next POST omits `llm_profile` and drops the saved model. Restore the saved profile for an empty page and keep any manual composer choice.
notes:
- [P2] web/console-nsh/pages/chat/chatController.ts:4331: An accepted send blanks the visible transcript when its generation check returns HTTP 503, even when no clear occurred. Keep the visible transcript, hold the unverified reply, and replace it once the server confirms a newer generation.
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:47: Clearing a work thread paused for approval leaves its linked Solo card stuck on Waiting. Retire approvals from the cleared generation, including ones registered during clear, and update the card.
- [P2] web/console-nsh/pages/chat/chatController.ts:4860: An open ordinary topic downloads up to 100 task records every five seconds to detect a missed clear, even with a healthy notification socket. Poll the topic generation and reload the transcript when it changes.
- The two previous P1s are fixed in their original cases: a confirmed reset keeps Default through clear and replay, and a reopened topic hides cached messages and slash-command output when history is held or fails. The cross-topic model override above is new.
- The worker-fallback P2 is fixed. A stale "Send to main agent" submits with the worker's original generation and does not call clear.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, reproduced on origin/master. A separate go test run failed only the three known macOS installer subtests, also on origin/master.
- nsh check passed with pinned nsh 0.6.0. The Console suite ran 219 files; the focused clear tests passed. todo-calendar failed and reproduced on origin/master. solo-overviews failed once and passed in isolation.
- No physical tablet or installed desktop app was checked. The v0.6.0 installer script first put unpinned nsh 0.8.0 in a throwaway HOME; the reported passes used pinned 0.6.0. Nothing persistent was installed.
- Round 3 of 3, so this stays in review/ for the owner.

## factory · 2026-12-02 19:10
At the owner’s request, moved back to `new/` and reset the completed-round counter so the next fix build starts at round 1 of 10. Keep the existing branch and review history, and address the two P1 findings in the latest review.

## factory · 2026-12-02 19:32
Fix round 1 of 10 pushed at `b2097e7aeb766ae8a683e469a8bd9d76ca97a60a`. A confirmed `/models reset` remains an explicit Default after `/clear` and journal replay: the next turn uses the configured automatic route, not a model set in another topic. Reselecting the same empty topic restores its saved model on the next request; a manual choice, including Default, still takes precedence. Both failures were reproduced before the fix. The other review notes were not part of this round.

Five affected Go packages, all 48 `/clear` tests, 9 profile tests and `nsh check` passed. Regression tests checked the effective route and actual outgoing requests. The full Console run passed 218/219 headless files, all 9 Chrome files and 11 script checks. The timezone-sensitive calendar file failed again on retry. The configured Go gate still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer` after retry and manager verification. A separate full Go test run failed only the three known macOS installer subtests. These failures were previously reproduced on unchanged base `d4039c1d`. No physical tablet, installed desktop app or live model provider was tested. Only pinned tools were restored temporarily; no persistent installs or dependency changes.

Moved from `new/` to `review/` for independent review. Not merged or deployed.
## factory · review · 2026-12-02 19:58
head: b2097e7aeb766ae8a683e469a8bd9d76ca97a60a
verdict: fix
fix:
- [P1] web/console-nsh/lib/core/chat-llm-profiles.js:101: A saved profile missing from a loaded catalog resolves to an empty name, so the next POST omits llm_profile and follows another topic's model override. Return explicit Default after that lookup confirms the profile is gone, and keep waiting while the catalog is still loading.
- [P1] internal/daemonruntime/console_store_clear.go:109: A successful same-topic `/models set` is skipped when restoring the profile, so an earlier reset wins after `/clear` and journal replay. Record the confirmed named choice and use it for the topic and composer, keeping a newer manual selection.
notes:
- The two previous P1s are fixed on this head. A confirmed reset stays explicit Default through clear and replay, and reselecting an empty topic restores the saved profile, including a manual Default, on the outgoing request.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, reproduced on origin/master. A separate go test run failed only the three known macOS installer subtests, also on origin/master.
- nsh check passed with pinned nsh 0.6.0. The Console suite ran 219 files; the focused clear tests passed. todo-calendar failed and reproduced on origin/master.
- No physical tablet or installed desktop app was checked. No unpinned installs.
- Round 1 of 10, so this goes back to new/ for a fix round.

## factory · 2026-12-02 20:44
Fix round 2 of 10 pushed at `2a5bf353a5d2a75f560b5fa9957ca819f846a5d4`. When the loaded catalog confirms a saved profile is gone, the next request sends explicit Default rather than inheriting another topic’s override. A pending lookup still holds the draft. A confirmed `/models set` now survives `/clear`, journal replay and reopening; a manual choice made while the command was pending still wins in the composer. Both regressions were reproduced on the previous commit. Tests checked the actual request and the effective model route against a conflicting override.

Five affected Go packages, 55 clear-topic tests, 14 edit tests, 6 worker-message tests, 9 profile unit tests and `nsh check` passed. The full Console run passed 218/219 headless files, all 9 Chrome files and all 11 script checks. The timezone-sensitive calendar file still failed in isolation. The required Go gate stopped on retry and manager verification at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate full Go run failed only the three known macOS installer subtests. These failure groups were previously reproduced on the unchanged base. No physical tablet, installed desktop app or live provider was tested. Only pinned dependencies were restored temporarily; no persistent installs or dependency changes.

Moved from `new/` to `review/` for independent review. Not merged or deployed.

## factory · review · 2026-12-03 19:04
head: 4d8e988b6f3de56869b0d5b09f13df5fd86c6e3b
verdict: pass
notes:
- [P2] docs/console.md:716: the merged docs, and the `/clear` suggestion, say the command clears model context and keeps shared history. The Console still intercepts exact `/clear` and `/reset` and empties the visible transcript, which is what this item asks. Describe that restart in the Console docs and the menu. Other casings are not intercepted, so they fall through to the server reset and the old transcript stays.
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:46: clear stops the previous run but does not reset that generation's checkpoint or coder session. The next turn uses a new run key, so it does not see them. Remove them on clear, as topic deletion already does.
- The two previous P1s were not found again. A saved profile missing from a loaded catalog falls back to explicit Default, and a confirmed `/models set` is the profile restored after clear and replay.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. go test ./... failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, also unchanged from origin/master. The clear and model-profile packages passed.
- nsh check and the Console suite were not run: the pinned nsh 0.8.0 download did not finish. No physical tablet or installed desktop app was checked.

## factory · 2026-12-03 19:14
Scheduled ship did not ship this item. The reviewed head `4d8e988b6f3de56869b0d5b09f13df5fd86c6e3b` merged cleanly into `master` at `e8606512f1cd2236b9c5577534e72e88c247bff7`, but the configured pre-push gate stopped at `go vet ./...` on macOS:

`internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`

The same diagnostic reproduces on unchanged `master`. Formatting passed; the gate stopped before `go test ./...`. The local merge was rolled back. Back in `review/`; no release tag or base push.

## factory · review · 2026-12-03 23:01
head: 4d8e988b6f3de56869b0d5b09f13df5fd86c6e3b
verdict: fix
fix:
- [P1] internal/daemonruntime/server_routes_tasks.go:497: A delayed `/clear` or `/reset` request can clear a newer conversation. A request from generation 0 returned 200 and hid a turn added in generation 1. Send the observed generation from the composer and reject a mismatch under the store lock before advancing it.
notes:
- [P2] web/console-nsh/pages/chat/chatController.ts:4147: The composer only intercepts exact lowercase commands. `/CLEAR` falls through to `/tasks`, leaves a transcript entry, and keeps the old chat visible. Normalize the command word the same way as the runtime and route both aliases through the transcript-free clear.
- [P2] cmd/mistermorph/consolecmd/streaming.go:747: Each streamed frame takes the persistent store lock and scans all retained tasks for recovery, once per connected client. Use a generation lookup that preserves clear ordering without running recovery on every frame.
- The ship failure is not a regression. `go vet` stopped at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`, and that file is unchanged from origin/master.
- The two previous P1s were not found again. A saved profile missing from a loaded catalog falls back to explicit Default, and a confirmed `/models set` is the profile restored after clear and replay.
- gofmt passed. `go vet ./...` stopped on the known base warning above. A separate `go test ./...` passed 172 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, also on origin/master.
- nsh check passed with pinned nsh 0.8.0. All 56 focused `/clear` tests and 9 model-profile tests passed. The full Console suite was not run. No physical tablet or installed desktop app was checked.
- Round 2 of 10, so this goes back to new/ for a fix round.

## factory · 2026-12-03 23:38
Fix round 3 of 10 pushed at `ec696901521017de9d6a43499af047dc812274ec`. `/clear` and `/reset`, including mixed-case aliases, send the generation the composer observed. The server compares it under the store lock. A stale request returns 409 without advancing the topic, hiding newer messages, canceling work or notifying peers; a missing or malformed generation returns 400. If the generation is unknown or stale, the composer keeps the draft, refreshes history and waits for an explicit retry. The streaming-performance P2 was outside this fix.

Formatting, five affected Go packages, `nsh check` with pinned 0.8.0, 62 focused clear tests and 9 profile tests passed. The configured Go gate still stops after retry and manager verification at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate full Go test run passed 172 packages and failed the three known macOS installer subtests. The full Console suite passed 221 of 223 headless files, all 10 Chrome files and all 12 script checks. The calendar assertions and desktop dialog timing assertion failed again on isolated retry. No physical tablet, installed desktop app or live model provider was tested. No unpinned or persistent installs.

Moved from `new/` to `review/` for independent review. Not merged or deployed.

## factory · review · 2026-12-04 00:32
head: ec696901521017de9d6a43499af047dc812274ec
verdict: pass
notes:
- The generation P1 is fixed. A stale `/clear` or `/reset`, including mixed-case aliases, sends the generation the composer observed. The server compares it under the store lock and returns 409 without advancing the topic, hiding newer messages, canceling work, or notifying peers. A missing or malformed generation returns 400. An unknown generation keeps the draft and waits for an explicit retry.
- The two earlier P1s were not found again. A saved profile missing from a loaded catalog falls back to explicit Default, and a confirmed `/models set` is the profile restored after clear and replay.
- [P2] cmd/mistermorph/consolecmd/streaming.go:747: each streamed frame still calls GetTopic, which takes the shared store lock and can scan retained tasks for recovery. Use a generation lookup that preserves clear ordering without running recovery on every frame.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. go test ./... passed 172 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, also on origin/master.
- nsh check passed with pinned nsh 0.8.0. All focused `/clear` tests in tests/chat-clear-topic.test.tsx passed. The full Console suite was not run. No physical tablet or installed desktop app was checked. No unpinned installs.

## factory · 2026-12-04 01:13

Scheduled ship did not ship this item. Reviewed head `ec696901521017de9d6a43499af047dc812274ec` merged cleanly into `master` at base `e8606512f1cd2236b9c5577534e72e88c247bff7`, but the required gate stopped at `go vet ./...` on macOS:

`internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`

The same diagnostic reproduced on unchanged `master`. Formatting passed; the gate stopped before `go test ./...`. Codex verified that the file behind the warning is unchanged by FT1. The temporary merge was rolled back. Back in `review/`; no release tag or base push.

## factory · review · 2026-12-04 03:04
head: ec696901521017de9d6a43499af047dc812274ec
verdict: pass
notes:
- Ship sent this back because the required gate stops at `go vet`: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file is unchanged from `origin/master`, and the same diagnostic is what the gate hits there. Not fixed on this branch. `origin/master` is already contained, so no merge commit was made.
- The generation guard still holds. A stale `/clear` or `/reset`, including mixed case and a bot suffix, sends the generation the composer observed. The server compares it under the store lock and returns 409 without advancing the topic, hiding newer messages, canceling work, or notifying peers. A missing or malformed generation returns 400. A 409 keeps the draft and reloads history.
- [P2] cmd/mistermorph/consolecmd/streaming.go:747: each streamed frame still calls GetTopic, which takes the shared store lock and can scan retained tasks for recovery. Use a generation lookup that preserves clear ordering without running recovery on every frame.
- gofmt passed. `go vet ./...` stopped on the base warning above. A separate `go test ./...` passed 172 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file is unchanged from `origin/master`.
- nsh check passed with pinned nsh 0.8.0. All 62 focused `/clear` tests passed. The Console suite passed every file except the known timezone-sensitive assertions in `tests/todo-calendar.test.tsx`, which failed again in isolation; the Chrome web run did not finish because the web component download timed out. No physical tablet or installed desktop app was checked. No unpinned installs.

## factory · 2026-12-04 03:12

Scheduled ship merged reviewed head `ec696901521017de9d6a43499af047dc812274ec` cleanly into a temporary worktree at `master` base `e8606512f1cd2236b9c5577534e72e88c247bff7`. Formatting passed, but the required gate stopped at `go vet ./...` on macOS:

`internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`

The same gate failed at the same line on unchanged `master`, and Codex confirmed FT1 does not change that file. The gate did not reach `go test ./...`. Rolled back the local merge and moved the item back to `review/`. No base push or release tag.

## factory · review · 2026-12-04 06:05
head: ec696901521017de9d6a43499af047dc812274ec
verdict: fix
fix:
- [P1] cmd/mistermorph/consolecmd/solo.go:315: Clearing a linked work thread cancels its old run, then rewrites the card and adds a stop summary in the separate Solo topic. Skip Solo transcript updates for archived work-thread runs.
- [P1] internal/daemonruntime/console_store_clear.go:47: Clearing one topic runs recovery across the shared store. That recovery can mark an interrupted chat task in another topic as canceled and erase its recorded output. Remove store-wide recovery from the clear path.
notes:
- Ship sent this back because `go vet` stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file matches `origin/master`, and the same diagnostic is what the gate hits there. Not an FT1 finding.
- Clearing one ordinary topic left another ordinary topic's generation, active run, model and transcript alone. The two P1s are the cross-topic writes above.

## factory · 2026-12-04 06:06
The owner, after this review, said the next build must add regression tests before the item returns to review. Their words:

> `/clear` should affect only the current topic. Before FT1 goes back to review, add regression tests proving that clearing a linked work thread leaves the Solo card and transcript unchanged, and that an interrupted task in another topic keeps its status and recorded output.

The next fix round fixes the `fix:` list above and adds those two tests.

## factory · 2026-12-04 06:07
The owner added this check before the item can move to `ready/`. Their words:

> Before FT1 moves to `ready/`, verify that both regression tests fail before the fixes and pass afterward.

The next fix round must show both new tests failing on the previous head and passing after the fixes.

## factory · 2026-12-04 06:21
Fix round 4 pushed at `ce6c638b51dd50a8ecd6544b3e8a9a440f328b9c`. Clearing a linked work thread now leaves the separate Solo card and transcript unchanged: archived activity, cancellation and later reconciliation do not post back to Solo. Neither the clear nor the archived run's cancellation runs recovery across other topics. Live work threads retain normal updates.

Three regression tests failed on the previous implementation (`ec696901`), then passed five consecutive times on the fix and once more in manager verification:
- `TestClearWorkThreadPreservesSoloTranscript`: before, the card changed to canceled and a stop summary appeared; after, the Solo transcript stays identical through cancellation and restart.
- `TestClearedWorkThreadIgnoresLateSoloUpdates`: before, delayed worker and terminal updates changed the card or posted a summary; after, neither changes Solo.
- `TestClearTopicPreservesInterruptedTaskInOtherTopic`: before, the unrelated running task was marked canceled and lost its recorded output; after, its status and output survive both clear and cancellation of the archived run.

Formatting, CLI build, and tests and vet for the three affected Go packages passed. The required gate still stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer` after a retry. That file matches `origin/master`. The chained full Go suite did not run. No web source changed; physical clients were not tested. No installs. Moved from `new/` to `review/`; not merged or shipped.

## factory · review · 2026-12-04 08:57
head: ce6c638b51dd50a8ecd6544b3e8a9a440f328b9c
verdict: fix
fix:
- [P1] internal/daemonruntime/console_store.go:742: After `/clear`, the Console reloads the topic with GET /tasks. That read still runs store-wide recovery, so an interrupted task in another topic is canceled and its recorded output is erased. Read that refresh without recovery. Extend the isolation test through the history request the Console sends after clear.
notes:
- The two previous P1s are fixed on this head. Clearing a linked work thread leaves the Solo card and transcript unchanged, including late updates and restart reconciliation. Clear itself, and the archived run's cancellation, no longer recover other topics.
- The owner gate holds for the three new tests: they failed on ec696901 and passed on this head.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. A separate go test ./... failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails, also on origin/master.
- nsh check was not required: the latest commit changes no web source. The focused Console clear suite passed 62 tests. No physical tablet or installed desktop app was checked. No installs.
- Round 4 of 10, so this goes back to new/ for a fix round.

## factory · 2026-12-04 09:21
Fix round 5 of 10 pushed at `233e6f2a00604dcb6eb4e2d9a7409d769d804b4f`. After `/clear`, the Console's topic-scoped `GET /tasks` now reads the history page, generation and saved model together without running task recovery. The refresh no longer cancels an interrupted task in another topic or erases its recorded output. Other task-list operations keep their existing recovery behavior.

The extended `TestClearTopicPreservesInterruptedTaskInOtherTopic` failed on `ce6c638b` after the HTTP refresh changed the unrelated task. On this commit the HTTP response had the empty page, advanced generation and saved model, and the unrelated task kept its status and output. That regression and the two earlier Solo isolation tests passed five consecutive runs and an independent rerun. Formatting, tests and vet for the three affected Go packages passed.

The required gate stopped after retry and manager verification at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`, the known warning on unchanged base. A separate `go test ./...` passed 172 packages and failed only the three known macOS installer subtests. No web source changed; the Console suite and physical clients were not checked in this round. No installs or manifest changes.

Moved from `new/` to `review/` for independent review. Not merged or deployed.

## factory · review · 2026-12-04 22:53
head: 233e6f2a00604dcb6eb4e2d9a7409d769d804b4f
verdict: pass
notes:
- The round-5 P1 is fixed. A topic-scoped GET /tasks reads the page, generation and saved model without recovering other tasks. The Console's history refresh after /clear no longer cancels an interrupted task in another topic or erases its recorded output. The extended isolation test covers that history request.
- Clearing a linked work thread still leaves the Solo card and transcript unchanged, including late updates.
- [P2] internal/daemonruntime/server_routes_tasks.go:804: GET /topics/activity still lists through List, which recovers dead chat sessions. The open chat page polls this every 5 seconds, so an interrupted task in another topic can still be canceled while the Console is open, with or without /clear. Read activity without recovery if that task must survive an open Console.
- [P2] cmd/mistermorph/consolecmd/streaming.go:747: each streamed frame still calls GetTopic, which takes the shared store lock and can scan retained tasks for recovery. Use a generation lookup that preserves clear ordering without running recovery on every frame.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer, unchanged from origin/master. go test ./... passed 172 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. That test file matches origin/master.
- nsh check was not required: this commit changes no Console sources. The full Console suite was not run. No physical tablet or installed desktop app was checked. No installs.

## factory · 2026-12-04 23:13

Scheduled ship merged reviewed head `233e6f2a00604dcb6eb4e2d9a7409d769d804b4f` cleanly into a temporary worktree at `master` base `79e6a298df270b901b8eb42b47613e1376c956a4` (local merge `1a3652bf41f020718c396f13b599139821aea0a1`). Formatting passed, but the required gate stopped at `go vet ./...` on macOS:

`internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`

The same gate failed at the same line on unchanged `master`, and Codex confirmed the flagged file is identical in both trees. The gate did not reach `go test ./...`. Rolled back the temporary merge and moved FT1 back to `review/`. No base push or release tag.

## factory · review · 2026-12-05 04:26
head: 29e7765a82a85859d01f8538f274a7f627a3edab
verdict: pass
notes:
- Ship sent the previous head back because `go vet` stops at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. That file matches `origin/master`. Not an FT1 finding. Not fixed on this branch.
- `origin/master` was not in the branch. Merged it cleanly; no conflicts. Reviewed head `29e7765a`.
- [P2] cmd/mistermorph/consolecmd/streaming.go:747: every streamed frame still calls GetTopic, which takes the shared store lock and can scan retained tasks for recovery. An interrupted task in another topic can be canceled and lose its recorded output. Use a generation lookup that preserves clear ordering without running recovery on every frame.
- [P2] web/console-nsh/pages/chat/chatController.ts:4385: if the history check fails after an ordinary message is accepted, the Console replaces the visible transcript with an empty placeholder even when no clear occurred. Keep the confirmed history, hold the unverified reply, and retry the check.
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:19: a failed topic lookup falls back to generation zero, so the context inspector can show the pre-clear snapshot when the topic store is unavailable. Propagate the lookup error before reading the snapshot.
- [P2] internal/llmselect/command.go:114: an automatic route lookup error now prevents `/models reset` from clearing the manual override in every runtime that uses the command. Restore the existing reset, and report the route-display error separately.
- The activity-poll recovery noted on the previous head also runs on `origin/master`. Not an FT1 finding.
- gofmt passed. `go vet ./...` stopped at the base warning above. A separate `go test ./...` failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. Those subtests also failed on `origin/master`.
- nsh check passed with pinned nsh 0.8.0. All 62 focused `/clear` tests and 9 profile tests passed. The Console script ran 228 native files; its nine failing native files and the color-token check also failed on `origin/master`.
- No physical tablet or installed desktop app was checked. No unpinned installs.

## factory · 2026-12-05 05:13

Scheduled ship merged reviewed head `29e7765a82a85859d01f8538f274a7f627a3edab` cleanly into a temporary worktree at `master` base `79e6a298df270b901b8eb42b47613e1376c956a4` (local merge `16f2f1f856fbf0aed0cd7c79871b5d0fd4ff0a09`). Formatting passed, but the configured gate stopped at `go vet ./...` on macOS:

`internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`

The same gate failed identically on unchanged `master`; Codex independently verified the logs and that FT1 does not change the flagged file. The gate did not reach `go test ./...`. Rolled back the temporary merge and moved FT1 back to `review/`. No base push or release tag.

## factory · review · 2026-12-05 08:35
head: 29e7765a82a85859d01f8538f274a7f627a3edab
verdict: fix
fix:
- [P1] cmd/mistermorph/consolecmd/streaming.go:747: a late WebSocket frame from a cleared topic calls GetTopic, which recovers tasks across the store. That canceled an interrupted task in another topic and erased its recorded output. Read the task and its generation with PeekTaskWithTopic, which does not recover other tasks.
notes:
- Ship sent this head back because go vet stops at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. That file matches origin/master, and the same warning reproduces there. Not an FT1 finding. Not fixed on this branch. origin/master is already in the branch.
- The isolation tests still hold. Clearing a linked work thread leaves the Solo card and transcript unchanged. An interrupted task in another topic keeps its status and output through the history request after clear. Both failed on their pre-fix revisions and passed on this head.
- gofmt passed. go vet stopped at the base warning above. A separate go test ./... failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. Those subtests also failed on origin/master.
- nsh check passed with pinned nsh 0.8.0 and rustc 1.99.1. The Console script finished 228 files, 13 failed. Those failures also failed on origin/master. All 62 focused /clear tests passed.
- No physical tablet or installed desktop app was checked. No installs.

## factory · 2026-12-05 09:19
Fix round 6 of 10 pushed at `daa7afa404c8a56dc45fd178af51c02325fbaec3`. Opening a local task WebSocket and reading each frame now checks the task and topic generation together without running recovery. A frame from before `/clear` sends only a generation-change marker and closes the stream; its old reply is not forwarded. Remote streams keep their existing relay behavior.

`TestConsoleTaskStreamPreservesInterruptedTaskAfterClear` failed on `29e7765a`: a late frame canceled an interrupted task in another topic and erased its output. On this commit the task kept its status and output through the late frame and reconnect. Focused streaming and isolation tests passed five consecutive runs; the new regression and the earlier isolation checks also passed in independent verification. Formatting and vet for the affected packages passed.

The configured Go gate still stops after retry and independent verification at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate full Go test run passed 172 packages and failed only three macOS installer assertions; those failures and the vet warning reproduced on unchanged `origin/master`. No UI sources changed. The Console suite, installed desktop app and physical tablet were not tested this round. No installs.

Moved from `new/` to `review/` for independent review. Not merged or deployed.

## factory · 2026-12-05 11:00

The factory now targets `origin/morphhui`. Keep this item and its branch, but do not carry over a verdict against `master`. Review the product-relative diff and test on the integrated MorphHui candidate before passing this item. Record `base: morphhui@<full SHA>` in the new review. The product gate must pass before shipping.

## factory · review · 2026-12-05 14:01
head: 407109b26da3fa8aa291d8eeca4535b4e866bd76
base: morphhui@db5f68c6c223ae1d6da9c372e123972bdbde1ceb
verdict: fix
fix:
- [P1] internal/daemonruntime/server_routes_tasks.go:396: the task GET reads the task and its current generation with GetTaskWithTopic, which recovers tasks across the store and can cancel an interrupted task in another topic and erase its output. Use PeekTaskWithTopic for this read, as the stream already does.
notes:
- [P2] cmd/mistermorph/consolecmd/local_runtime.go:2922: runTask still treats /clear as a session reset and can leave a transcript row. The Console posts /topics/{id}/clear instead. Admit /clear only through ClearTopic, and do not write a transcript task for it.
- Merged origin/morphhui at db5f68c6c223ae1d6da9c372e123972bdbde1ceb into the branch. Merge commit 407109b26da3fa8aa291d8eeca4535b4e866bd76. The only conflict was cmd/mistermorph/consolecmd/serve.go; both the notifications websocket and the attachments registration were kept.
- gofmt was clean. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. That file matches origin/morphhui. go test ./... passed 172 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. Those subtests match the product base. Not an FT1 finding. Not fixed on this branch.
- nsh check passed with nsh 0.8.0 and rustc 1.99.1. The Console script finished 228 files, 12 failed. tests/chat-clear-topic.test.tsx passed. The failed files are not in this diff; the failures are timing or layout assertions. Chrome web tests passed.
- No physical tablet or installed desktop app was checked. No installs.

Sent back to `new/` for a fix round. Round 6 of 10.

## factory · 2026-12-05 14:18
Fix round 7 of 10: `f3d7698a6c44cdff78c43cf5efcabf719b8926cd`, on the candidate based on `morphhui@db5f68c6c223ae1d6da9c372e123972bdbde1ceb`. After `/clear`, `GET /tasks/{id}` now reads the retained task and its current topic generation without running store-wide recovery. Polling that task no longer cancels an interrupted task in another topic or erases its output. The response format and non-Console readers are unchanged.

The extended HTTP regression failed before the fix and passed five consecutive runs on this commit, plus an independent rerun. It checked the polled task's original and current generations and reopened the store to confirm the unrelated task kept its status and output. The three focused Go packages passed.

The required gate passed formatting but stopped after retry and independent verification at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate `go test ./...` failed only three macOS installer subtests. The vet warning and those assertions also reproduced on the exact `origin/morphhui` base. No installs or manifest changes. No Console sources changed; the Console suite and physical clients were not checked this round. The separate P2 note on task submission was outside this fix.

Moved from `new/` to `review/`. Not merged or deployed.

## factory · review · 2026-12-05 19:59
head: f3d7698a6c44cdff78c43cf5efcabf719b8926cd
base: morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0
verdict: fix
fix:
- [P1] cmd/mistermorph/consolecmd/local_runtime_clear.go:19: topicGeneration reads through GetTopic, which recovers tasks across the store. A queued job dropped after /clear, or a late Agent Link reply archived through AdmitTaskInGeneration, cancels an interrupted task in another topic and erases its recorded output. Read the generation from the projection, and record archived work without store-wide recovery (internal/daemonruntime/console_store.go:332).
notes:
- The round-7 P1 is fixed. GET /tasks/{id} uses PeekTaskWithTopic. Polling a retained task after /clear no longer cancels an interrupted task in another topic.
- Late WebSocket frames, the topic-scoped history read, and a linked work-thread clear still leave the other topic and the Solo transcript alone. A stale /clear still returns 409 without advancing the topic.
- The Console posts /topics/{id}/clear before task submission, so a normal clear leaves no transcript row. The session-reset fallback in runTask stays a note, not a fix.
- The branch does not contain origin/morphhui at 6e74b9a72b7c52b993fa1749e3a80513ce88c9b0. A merge-tree is clean. Not merged in this review.
- gofmt passed. go vet stopped at internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer. That file matches the merge-base db5f68c6c223ae1d6da9c372e123972bdbde1ceb. The product tip changed it. Not an FT1 finding. Not fixed on this branch.
- go test ./... passed 172 packages and failed only the three macOS installer subtests in TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails. Those assertions match the merge-base. Not an FT1 finding.
- No physical tablet or installed desktop app was checked. This head changes no Console sources, so the Console suite was not run. No installs.

Sent back to `new/` for a fix round. Round 7 of 10.

## factory · 2026-12-05 20:21
Fix round 8 of 10: `9e584250a31cbc588a2fe7d6401396672a28f2ab`. Merged the current product base `morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0` into the existing FT1 branch before making the fix. After `/clear`, dropping a stale queued job or archiving a late Agent Link reply no longer cancels an interrupted task in another topic or erases its output. The late reply stays in its original generation. Current-generation admission retains its busy check and interruption recovery.

`TestConsoleClearDropsStaleQueuedJobWithoutRecoveringOtherTopic` and `TestConsoleClearArchivesLateAgentLinkReply` both failed on the integrated pre-fix commit `bb1ba1c9` and passed five times after the change. The live-admission regression also passed. The manager independently reran all three tests and the complete macOS gate: formatting clean, `go vet ./...` and `go test ./...` passed. No installs or manifest changes. No Console frontend source changed; the frontend suite, installed Mac app and physical Android client were not tested this round.

Moved from `new/` to `review/` for independent review. No product-branch push or deployment.

## factory · review · 2026-12-06 00:50
head: 9e584250a31cbc588a2fe7d6401396672a28f2ab
base: morphhui@6e74b9a72b7c52b993fa1749e3a80513ce88c9b0
verdict: hold
blocker:
- The required Console suite failed on this integrated head. The same failures reproduced on origin/morphhui at 6e74b9a72b7c52b993fa1749e3a80513ce88c9b0. Not an FT1 finding. Not a rebuild. Stays in `review/` until the head, the product base, or the Console runner changes.
notes:
- The round-8 P1 is fixed. `topicGeneration` reads `PeekTopic`, so dropping a queued job after `/clear`, or archiving a late Agent Link reply through `AdmitTaskInGeneration`, does not recover tasks in another topic. The late reply stays in its original generation. Current-generation admission still recovers before the busy check. The branch already contains the product tip. No merge.
- [P2] cmd/mistermorph/consolecmd/local_runtime_clear.go:22: a failed topic lookup still returns generation zero. Propagate the lookup error before treating the topic as generation zero.
- gofmt passed. `go vet ./...` passed. `go test ./...` passed.
- `nsh check` passed with nsh 0.8.0 and rustc 1.99.1. `scripts/test.sh` ran 228 files and 12 failed. Nine Chrome files passed. `tests/web/chat-composer-rows.test.tsx` failed once in the suite and once on a rerun, and passed on another rerun and on the product base. Not an FT1 finding.
- These also failed on the product base: `chat-detail-panel`, `chat-file-paste`, `chat-markdown-tables`, `chat-paste-intent`, `chat-topic-touch-drag`, `dialog-sheet`, `font-size`, `mobile-nav-morph`, and `scroll-memory`. `color-steps` flagged `components/chat/ChatModeMenu.tsx:124`. `type-scale` flagged `pages/login/LoginPage.tsx:185`. Those files match the product base.
- `tests/chat-clear-topic.test.tsx` passed. No physical tablet or installed desktop app was checked. No installs.

Held in `review/`.
