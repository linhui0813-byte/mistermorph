# Add WeCom (企业微信) to Settings → Channels

## caesar · 2026-12-03 15:55
Let's discuss one thing: since we have worked it successfully, Can you add wecom to the channels

If you can do it, add this new feature to the build queue.

## factory · 2026-12-03 15:56
First version: outbound notifications to a WeCom group bot. Give WeCom its own card, separate from personal WeChat, labeled “outbound only”. From Settings → Channels the user can configure a group webhook for this instance, see whether it is configured, send a test message, and replace or remove it. Do not advertise inbound messages, DMs, or replies.

Make the destination usable by Jobs, not just by the test button. Preserve existing factory-run delivery, including successful no-change runs and failures, without requiring webhook re-entry, sending duplicate alerts, or changing job schedules. The existing Jobs notifier is a local prototype, not necessarily on the build base; check before assuming it is available.

Treat the webhook as a secret: use the existing secure settings flow, validate the WeCom webhook destination, and never echo the saved URL or key in the UI, logs, or errors. Test with a mock endpoint for success and WeCom rejection, verify the configured state survives restart, and check that personal WeChat is unaffected. No live credentials are required for the build.
