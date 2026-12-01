# Add `/clear` to restart the current Morph topic

## caesar · 2026-12-01 12:12
Add `/clear` to Morph Console on tablet and desktop. It should feel like starting a new topic without creating one: keep the same topic and workspace, but empty its visible chat and start with fresh model context.

- Clear all visible messages, including prior slash-command entries and output. `/clear` itself should leave no transcript entry. Keep the slash-command menu available and leave `/models reset` and model settings unchanged.
- Clear the current topic on the server. Connected tablets and desktops should update immediately; disconnected clients should see the cleared state on reconnect, including after an app restart. Other topics are unaffected.
- Replies, streaming events, and command output from work started before the clear must not reappear. The next message must not carry over pre-clear context.
- This is a conversation restart, not permanent deletion of retained records, topic deletion, or changes to workspace files.

Verify clearing from either client with the same topic open on both, offline reconnect, an in-flight reply, a fresh first turn, and that another topic remains unchanged.
