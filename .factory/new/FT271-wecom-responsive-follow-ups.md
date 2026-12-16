# Keep private WeCom chat responsive during long tasks

## factory · 2026-12-16 20:53

Owner-requested follow-up to FT268. A monitoring request can occupy the conversation while it waits, leaving the next message unanswered. The user should know the request was received and be able to keep chatting without resending it.

- Acknowledge accepted long-running requests immediately, before waiting on tools or a model. A prompt final answer can stand on its own. Acknowledgement must not consume or replace the final reply.
- Run monitoring in the background, without holding the conversation open. Report when a decision is needed, then send the outcome, failure or timeout to the originating paired chat. Do not auto-approve anything or send a message for each poll.
- Answer contextual follow-ups such as status questions and independent messages while the original task is still running. If conflicting work must wait, explicitly acknowledge the queue and handle it once in order. Never silently discard a valid message or mix up replies.

Check compatibility with the newer WeCom behavior on `custom/hui-mac-mini` as well as the configured Factory base. Preserve exact pairing, access settings, approval checks, revocation, duplicate protection, audit history and existing time limits. Do not change the Factory base or import unrelated customizations.

Acceptance: with an isolated fake monitor held open, verify prompt acknowledgement, a useful status reply and an unrelated answer before completion, then one correctly attributed final result. Cover an approval wait, timeout, overlapping requests, duplicate delivery, reconnect and revocation. No replayed actions, duplicate notifications or delivery after access is revoked.
