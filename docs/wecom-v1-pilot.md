# WeCom V1 protocol evidence and pilot gates

The native protocol components are based on the reviewed
`@wecom/aibot-node-sdk` 1.0.6. The integrity value and synthetic request and
callback examples are in `internal/wecom/testdata/sdk-1.0.6.json`.

The SDK describes `from.userid` as the private recipient address for proactive
Markdown, a finished stream body for passive replies, and acknowledgments that
can omit the command. It describes message `create_time` as optional. Its
message sender declaration contains `userid`. Its separate event sender
declaration can include organization information. An enter-chat event cannot
establish the organization of a message.

The 20,480-byte passive cap and five-second acknowledgment budget are local V1
constraints. The SDK evidence alone does not establish actual private receipt,
the tenant's permissions, the recipient's identity scope, replay-safe
freshness across pairing epochs, callback lifetime, proactive quotas, or the
separate proactive size limit. The current components have no managed runtime
entry point.

A separately authorized pilot requires a dedicated visibility-restricted
robot and an authenticated owner. Record sanitized outcomes for private
identity and replay behavior, one harmless approved action, one finished
passive frame at Unicode byte boundaries, and a proactive reply after a
30-minute peer wait with the client closed. Verify longer inactivity,
reminders, quota behavior, reconnect, displacement and revocation. Confirm
actual receipt in the intended chat independently of provider acceptance.

For an authorized pilot, keep credentials in the write-only secret store and
limit robot visibility before subscribing. After displacement, identify and
close the competing connection before explicitly reconnecting. For secret
rotation, revoke the binding and stop the socket before changing credentials.
Confirm a fresh binding and retarget jobs explicitly. To halt a pilot, disable
the channel first and revoke the robot credential if rollback requires
removing access. Keep proactive replies and reminders unavailable until the
tenant checks pass.
