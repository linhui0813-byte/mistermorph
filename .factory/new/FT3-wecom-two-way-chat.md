# Two-way text chat in WeCom (企业微信)

## caesar · 2026-12-03 16:38
OK, add two WeChat to the build queue.

## factory · 2026-12-03 16:39
This is the two-way WeCom chat follow-up to FT2, not a second personal WeChat channel. An approved user can send MisterMorph a text DM in WeCom and receive a reply there. In an approved group, an approved user can @mention the bot and get a reply in that group. Ignore ordinary group chatter, the bot's own messages, and unapproved senders or groups. Keep DM and group conversation histories separate.

Use a WeCom Intelligent Bot in long-connection mode (outbound WebSocket); no public callback URL is required. Configure the Bot ID, secret and access rules under Settings → Channels → WeCom. Keep chat opt-in and deny access by default. Store the secret using the existing secure settings mechanism and keep it out of logs, responses and the board. Clearly distinguish bot chat from FT2's outbound-only group webhook: either can be configured independently. Do not change factory alerts, job schedules, or personal WeChat.

Acceptance: test a text DM, a group @mention and their same-chat replies; prove ignored messages do not start agent runs. Cover reconnect and duplicate events without duplicate runs or replies. Use a mock transport in CI and document the two-message live smoke test for an admin. Media and attachments are out of scope.
