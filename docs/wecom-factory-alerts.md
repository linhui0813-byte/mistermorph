# Private WeCom Factory alerts

For the current two-source controls, reply references, offline verification and
the pinned private Console overlay, see [Private WeCom notices](wecom-notices/README.md).

Harry can start a message in the existing paired private chat for new changes to
`linhui0813-byte/mistermorph` on `factory_board`, including the collector's Build,
Review and Ship changes. Alerts start off. They never grant job, heartbeat,
contact, tool, group or peer delivery. Ordinary replies and approvals keep their
own authorization, time limits and callback IDs.

## Before opting in

1. Keep the existing private pairing, Console authentication, Guard and output
   redaction active. On v0.3.182 the verified freshness and identity pilot in
   [WeCom V1](wecom-v1-pilot.md) is required. On the newer private path the
   hands-free owner must already have persistent Console access for this exact
   pairing. That access has broader consequences. Review its own disclosure
   separately before deciding whether to use it.
2. Leave `wecom.verified_factory_limit` at zero until an authorized operator has
   verified private `aibot_send_msg` support on the intended tenant, routing by
   paired user ID, Markdown byte limits, ACK format and delivery after inactivity.
   Check the intended device and verify that other accounts and groups receive
   nothing. These checks are still outstanding. A positive ACK means provider
   acceptance only.
3. Once verified, the operator can attest to private support by configuring
   that key with the verified byte limit (256–20480). The sender uses at most
   1024 bytes and one message per batch. Leave the general
   `wecom.verified_proactive_limit` unchanged. These limits are independent.
4. In signed-in **Settings → Channels → WeCom**, review the pairing and turn on
   **Private Factory alerts**. This records the current collector high-water
   mark. Earlier events stay local. A reconnect or restart retains consent for
   the same binding. Turning off, clearing the conversation, disabling the
   channel, changing credentials or replacing the pairing retires the grant.
   Revocation is available during a disconnect. A write already started may
   still reach the device.

## Collector and progress

The existing worker checks the local queue at most every 15 seconds when idle.
It does not run a collector or query a board. The only input is
`factory-alerts/monitor.sqlite` under the state directory, opened read-only in
a bounded transaction. Use a private collector directory, a regular database
without group or other write permission, and rollback-mode SQLite. Symlinks at
the state root, collector directory or database, WAL and active journal files
are rejected. The reader allows 64 MiB, 100,000 contiguous rows from 1 and
64 KiB per details object.

Schema v1 has exactly one source row with the fork, branch and integer version
1. The pending table uses 64 lowercase hexadecimal SHA-256 IDs as its primary
key. The reader checks the checkpoint row, ID and digest of the ordered ID
prefix. Refresh times, elapsed time, summaries and free text are never sent.
Only known changes, action cues, FT numbers, run names and a small list of
whole titles are rendered. Guard must allow the output unchanged.

A separate signed `wecom.revision.factory` file holds consent and progress
under the pairing lock and revision fence. A missing or invalid seal grants
nothing. The worker reads SQLite and prechecks output outside these locks. The
socket writer rechecks Guard, generation, current grant, pairing and byte limit
before recording a pending attempt and starting the native write. No Factory
payload enters generic resend, conversation history or the task queue.

## Recovery

- **Paused** — Restore the stated prerequisite. For a source error, inspect
  collector health, permissions, schema, IDs and the next batch locally.
  Preserve the original ordered history. Restore missing or replaced rows
  from trusted history. The reader checks again without advancing past the
  problem. Oversized messages are held whole.
- **Retrying** — The transport proved no write occurred. The worker retries
  only that same batch. A changed ID blocks the retry.
- **Waiting for acknowledgment** — A matching success for the original
  connection and request advances the checkpoint. After five seconds or
  connection loss, the attempt is uncertain. A matching late ACK may still
  settle it. A rejection or unresolved attempt stops subsequent delivery.
- **Uncertain or rejected** — Compare the private chat with local Factory
  history and account for any missing changes manually. After reconciliation,
  turn alerts off and back on to establish a fresh baseline. This skips all
  outstanding batches. Do not delete the collector or replay an uncertain
  message automatically.

## Historical FT273 integration and verification

The main changes target v0.3.182 at `d22f2e04`. For the private v0.3.190
export at `e07cefa5`, apply the supplied custom-path `docs/wecom-direct-followups.patch` from FT271 at `8675f468` **first**.
Then apply [the FT273 patch](wecom-factory-alerts-e07cefa5.patch) from that
tree's root. Do not apply the draft. The combined path preserves FT271's
stream gate and direct replies. The same Factory tests exercise both paths.

```sh
git apply --check --whitespace=error-all "$FT273_PATCH"
git apply --whitespace=error-all "$FT273_PATCH"
go test -race ./internal/wecom -run Factory
go test -race ./cmd/mistermorph/consolecmd -run WeComFactory
cd web/console-nsh
nsh check
nsh test --web-host tests/noHost.js tests/settings-wecom-factory.test.tsx
```

Use the matching release toolchain and an isolated test environment. The
fixtures use temporary databases and in-memory sockets. No tenant credentials,
device, collector installation or live message is required.
