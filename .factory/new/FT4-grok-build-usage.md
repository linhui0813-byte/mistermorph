# Show Grok Build usage in the MorphHui Console

## caesar · 2026-12-05 10:49
OK, add this to our build queue.

## factory · 2026-12-05 11:00
Migrated from the manual MorphHui ticket MH-1; this factory item is the source of truth.

Add a fourth card for xAI’s Grok Build alongside Codex, Claude Code and Antigravity CLI on the Coding agents usage page. The Mac and Android Console should show the same figures when connected to the same agent.

- Show subscription quota and reset time only to the extent the signed-in Grok CLI reports them. Never infer them from local activity.
- If account quota is unavailable, display “Quota not available” and a separately labeled “Grok usage in MorphHui” run count. Show token counts only if reported. Distinguish no recorded runs from missing data.
- Verify the reported-quota and unavailable-quota cases and the card layout on desktop and tablet. This ticket is for usage reporting, not a new coding backend.
