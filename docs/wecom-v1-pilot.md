# WeCom V1 setup and pilot gates

WeCom is a managed private Intelligent Robot channel. It is disabled by default.
The Console owns one outbound TLS WebSocket to WeCom's public-cloud endpoint.

[Private Factory alerts](wecom-factory-alerts.md) are a separate exception to the
passive-only default. They require their own verified limit and signed-in
permission. The general proactive limit below does not enable them.

1. Configure a Console password and sign in. Open **Settings → Channels → WeCom**.
2. Save the dedicated robot's Bot ID and Bot Secret. The Console stores the
   secret in the OS secret store and does not reveal it. An installation can
   also manage the credentials through the corresponding
   `MISTER_MORPH_WECOM_BOT_ID` and `MISTER_MORPH_WECOM_BOT_SECRET` variables.
3. Enable **Run in Console** and save. The channel reports subscription and
   pairing status. After a credential rejection or displacement, correct the
   credentials or close the competing connection before choosing **Reconnect**.
4. Pairing requires a verified deployment. When the owner has authorized the
   pilot and checked freshness and bot-scoped identity, set
   `wecom.freshness_verified`. Create a pairing code, send it as a standalone
   text in the robot's private chat within five minutes, and verify the exact
   candidate in the Console before confirming. Send a fresh plain text message
   after confirmation. Group, quoted and media callbacks cannot establish a binding. The pilot
   also needs to verify how forwarded text is represented by the provider.
5. Disable the channel to stop new writes and actions. Revoke pairing to lose
   the binding and its private conversation history. Replacing either
   credential revokes the old binding. Pair again and explicitly retarget jobs
   after replacement.

The runtime keeps up to eight visible turns for 24 hours and admits each fresh
message once. It adds an assistant turn only after an unambiguous final ACK.
Console status distinguishes provider acceptance from an uncertain write.
The Console can stop an individual task or clear the binding's recent turns.
An uncertain part is held for late acknowledgment or one confirmed proactive
resend within its original window. A notification or acknowledgment can arrive
after the associated task is stopped, if the wire write already began.

## Follow-ups during private work

When the transport supports a separate receipt, a recognized monitor gets
one on the next socket tick. Other slow requests get one after a short grace
period. A quick answer can stand alone.
Ask `status` or `进度` for the oldest active task ID and its recorded state.
English and Chinese phrase matching is intentionally limited. Up to two
independent questions can use isolated text inference without tools or the
primary conversation history. Side questions stay out of later privileged
requests even after a stop. Ambiguous requests may be queued as work.
The release admits at most eight outstanding primary requests, including
the running one. It explicitly refuses conflicts when delayed replies are
unavailable or the queue is full. Queue time counts against the hour.

With verified delayed delivery, a receipt spends the passive callback and
the labeled final goes to the same eligible binding. Only an unattempted
final can change transport on reconnect. A one-shot passive writer reserves
the callback for a single finished answer, including for slow side questions.
The release passive cutoff is five seconds. A passive approval prompt can be
the finished reply. Resuming approved work still requires verified delayed
delivery. Review approval requests in Console.

The production socket can send a receipt, an optional decision notice and
one final on the original `req_id` and `stream.id`. Each unfinished update
waits for its ACK while other callbacks continue. After one second without
an ACK, only the final may proceed. Each later tick checks access and the
original deadline again. A rejected update or socket write failure closes
that ID. A callback ACK has no update sequence number, so a successful
streamed final remains `sent_unverified` even if another ACK arrives.

### Separate persistent Console integration

For split receipt stores, see the [FT276 replay add-on and offline
fixture](wecom-direct-replay/README.md). The single-store instructions
and quota below apply only to the original snapshot.

`docs/wecom-direct-followups.patch` targets only the custom snapshot
`5de10b8c`. Apply it once to a clean export of that snapshot with
`git apply` and run the following in the export.

```sh
go test -race ./internal/wecom ./cmd/mistermorph/consolecmd -run 'TestRequestGate|TestDirectFollow|TestConsoleDirectTopic|TestConsoleRevocation|TestWeComConsole'
```

This path keeps the one-use owner grant and per-topic runner. Conflicting
actions receive a refusal because the five-second start window cannot
safely span a queue wait. Side answers have no topic or action grant.
Direct progress and the final use the original stream on the live socket.
One-shot writers skip progress and approval updates. A separate status
question can still report an approval wait. Hands-free replies stay passive.
Disconnect or revocation suppresses outstanding replies. The direct path
reserves both message and callback fingerprints against its existing
8,192-entry receipt cap, including for refusals. It fails closed at the
cap without evicting prior receipts. The private question limit is 900 seconds. The primary
reserves five seconds for delivery within its one-hour grant. Confirm stream
lifetime, replacement behavior and receipt visibility in a controlled tenant
before relying on long passive streams.

## Controlled pilot features

Keep `wecom.verified_proactive_limit` at zero until the intended tenant has
verified private proactive delivery, the Markdown byte limit and receipt
after inactivity. With the limit unset, the release uses only the original
passive callback within five seconds. The SDK does not establish the
tenant's callback lifetime.

- To consult a peer, list exact `NAME=INSTANCE_ID` entries in
  `wecom.allowed_peers` and explicitly name the reviewer in the request. The
  existing Agent Link connection carries the question. An authenticated reply
  is saved before acceptance and only the continuation worker synthesizes the
  final. Unverified peer data is labeled. The peer cutoff is 45 minutes,
  within the 60-minute task budget.
- Workspace reads use the configured workspace. The optional
  `wecom.host_actions` setting offers foreground Bash only when Bash and
  Guard approvals are enabled and proactive delivery is available. Review the
  exact displayed action in the authenticated Console. An interrupted run or
  approval is held as interrupted after restart.
- In the WeCom settings panel, select an existing job by ID and explicitly
  attach the currently displayed destination. The job's saved content is the
  reminder text. The scheduler and run-now reserve separate occurrences.
  One-time cleanup follows the durable completion commit. Use the TODO editor
  to remove a target. Re-pairing does not move a job.
- Enable `wecom.heartbeat` to send summaries from the existing Console
  heartbeat. Its authorization is captured before the heartbeat runs. For a
  direct text via `contacts_send`, include both exact references displayed in
  WeCom settings in the authenticated owner's Console chat request. An
  unscoped live send or a file send cannot use the channel.

## Protocol evidence and release checks

The pinned reference is `@wecom/aibot-node-sdk` 1.0.6. Its integrity value and
the synthetic callback, subscription, acknowledgment, passive and proactive
fixtures are in `internal/wecom/testdata/sdk-1.0.6.json`. The SDK identifies
`from.userid` as the private proactive recipient. Its README describes
serialized passive updates on the same callback and stream, waiting for
each ACK and finishing once. The command can be absent in an acknowledgment.
The optional `create_time` field requires validation in the intended tenant.
An enter-chat event cannot establish a message's organization.

Before enabling an authorized tenant pilot, restrict robot visibility to a
dedicated test audience. Record sanitized evidence for private identity and
replay behavior across re-pairing, exact approval of one harmless action,
Unicode byte boundaries, callback lifetime, quotas and throttling,
reconnection and displacement, revocation, a scheduled reminder, and a
30-minute peer consultation with the client closed. Check actual private
receipt after both that consultation and longer inactivity. Record what
permissions the tenant needed. Keep prospective provider error codes terminal
until evidence establishes which are explicit transient non-acceptances.

The isolated build verifies protocol and selected runtime transitions with
synthetic inputs. The full pilot and acceptance race matrix still require
verification. Provider acknowledgment alone does not verify client visibility.
