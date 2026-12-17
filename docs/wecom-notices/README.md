# Private WeCom notices

Signed-in **Settings → Channels → WeCom** offers two independent choices. Both
start off. The pairing, an authenticated Console, Guard with redaction, and
verified private transport are prerequisites. The private build also requires
the existing persistent owner Console session and its separate memory consent.
Review those permissions independently. A notice grants no access to tools,
jobs, other contacts, groups or general proactive delivery.

Keep `wecom.verified_factory_limit` at zero until the private transport has
been verified. This existing operator attestation covers both sources on
the same private Markdown route. It accepts 256–20480 bytes. The writer
caps each final message at the lesser of the attested value and 1024 bytes.
The general proactive limit cannot substitute for it.

- **Private Factory alerts** starts after the high-water mark of the
  [existing collector](../wecom-factory-alerts.md). Only validated changes
  from the configured fork and board appear. An unchanged queue stays quiet.
- **Private Console task completions** reports a new success or failure and
  UTC finish minute for an owner-submitted topic task. It sends no title,
  task ID, prompt, error or result. Legacy or unknown triggers, agent and
  WeCom jobs, schedules, manual TODO runs, steers, cancellations, quiet
  results, incognito topics and work threads are excluded.

The only destination is the user on the existing single-chat binding. A
message ends with an opaque reference and a reply hint. For example, with two
notices outstanding, ask “What changed in #N-31CA97B8E210?” or “What happened
with that Console task?”. A source-specific question works if exactly one
acknowledged event matches. “What was that notice?” asks for clarification
when both could match. A missing, expired, unknown, multiple or unacknowledged
reference cannot select an event. Include the reference in plain text. Quoted
provider payloads are ignored.

The answer repeats only validated facts and confirms that no action was
taken. It never enters the model, task queue, tools, approvals, history or
memory. Ordinary questions, controls and active-task status retain their
routes. Each source retains at most eight acknowledged summaries for 24
hours. Disabling one source discards that source's queue, receipts and
summaries. Clearing the conversation, changing the identity or credentials,
disabling the channel or revoking the private session retires both choices.
A write that already started can still reach the device.

## Delivery and recovery

The existing worker reads Factory and drains a nonblocking handoff from
`OnTaskUpdate`. The callback fingerprints the task identity and offers an
outcome and time to the current grant. The worker verifies topic metadata
outside channel locks. A process exit before this handoff is committed can
lose a notification. There is no scan of old tasks or second poller.
The Console remains the record of task results.

The handoff and sealed task FIFO each hold up to 32 entries. The grant keeps
up to 1024 event fingerprints, independent of summary expiry. Overflow
stops new admissions without displacing replay protection. Accepted work
can drain. Reconcile any gaps in Console before resetting the affected
choice. Factory keeps its ordered prefix digest and one outstanding batch.
Its [source validation and recovery rules](../wecom-factory-alerts.md) still apply.

The existing revision-fenced sidecar authenticates both grants, queues,
attempts and summaries against the installation, credential, epoch, binding
and pairing revision. On the private build it also covers the consent token
and Console topic. The sole socket writer rechecks the active grant, current
session, generation, byte limit and Guard on the complete rendered output.
It persists the attempt before I/O. A definite non-write permits a retry of
the same event and facts with a new request ID. A timeout, disconnect or
ambiguous write leaves that source waiting for its original request and
connection. A matching late positive ACK can settle it. Rejection stops the
source. A positive ACK proves provider acceptance only. For unresolved
attempts compare the device with the local source, then disable and re-enable
that choice to skip pending work. Generic resend cannot replay these notices.

## Reproduce offline

Use the Factory tree based on `898da757`, local Git objects, an isolated
test environment with preseeded dependencies, Go 1.25.5 and nsh 0.8.0.
Inspect the patches, test fixture and shared file list before use. Run each
block from the Factory tree root with its own disposable HOME. The private
snapshot uses a newer database schema. Keep GOMODCACHE pointed at the
supplied module cache. Use writable scratch caches for Go and preseeded
offline nsh, Cargo and TypeScript caches for the Console. The sandbox run
omits Chrome because the browser needs local sockets and a shorter temporary
path. Omit `WEB_TESTS=0` in a browser-capable test environment.

```sh
(
  source "$TMPDIR/factory/test-env" || exit 1
  set -e
  HOME=$(mktemp -d "$TMPDIR/notices-factory.XXXXXXXX")
  export HOME
  export XDG_CONFIG_HOME="$HOME/config" XDG_DATA_HOME="$HOME/data" XDG_STATE_HOME="$HOME/state" GOCACHE="$HOME/go-build"
  test -z "$(gofmt -l .)" && go vet ./... && go test ./...
  go test -race -count=1 ./internal/wecom
  go test -race -count=1 ./cmd/mistermorph/consolecmd -run '^Test(WeCom|TopicTaskCompletion|ConsoleNotificationHub)'
  (cd web/console-nsh && nsh check)
  WEB_TESTS=0 web/console-nsh/scripts/test.sh
)
```

The pinned private source declares Go 1.26.0. The offline compatibility run
below uses the Factory module graph and its vendored ultraviolet replacement
via a scratch module file. The exported Go sources and original module files
stay intact. An exact dependency-graph run requires a separately provisioned
Go 1.26 environment and matching cache. For that run omit the alternate
module file and its setup.

The first two patches stand alone. FT271 applies directly. The independent
[split receipt adaptation](split-receipts.patch) uses FT276's pair reservation
and original regression tests from `fe447b0a`. The pinned snapshot also calls
the single-message helper for non-Console confirmations, so it retains that
helper and restricts pair reservation to the full Console branch. This step
requires no notices. The private overlay then copies the listed shared
sources and tests and applies [the integration diff](private.patch). It
already includes the necessary FT273 wiring. Do not apply the older FT273
export on this snapshot.

```sh
(
  source "$TMPDIR/factory/test-env" || exit 1
  set -e
  root=$PWD
  work=$(mktemp -d "$TMPDIR/wecom-notices.XXXXXXXX")
  export HOME="$work/home"
  mkdir "$HOME"
  export XDG_CONFIG_HOME="$HOME/config" XDG_DATA_HOME="$HOME/data" XDG_STATE_HOME="$HOME/state" GOCACHE="$HOME/go-build"
  dest="$work/private"
  mkdir "$dest"
  git archive 1fe1e341608dc27a86c454ba8681f43eb734f2ed | tar -xf - -C "$dest"
  git show fe447b0a734c7b24499caa2d251344303abdc4f3:docs/wecom-direct-replay/replay_test.go.txt > "$dest/internal/wecom/direct_replay_test.go"
  git show 898da757:go.mod > "$work/factory.mod"
  git show 898da757:go.sum > "$work/factory.sum"
  git archive 898da757 third_party/ultraviolet | tar -xf - -C "$work"
  go mod edit -modfile="$work/factory.mod" -replace="github.com/charmbracelet/ultraviolet=$work/third_party/ultraviolet"
  cd "$dest"
  for patch in "$root/docs/wecom-direct-followups.patch" "$root/docs/wecom-notices/split-receipts.patch"
  do
    git apply --check --whitespace=error-all "$patch"
    git apply --whitespace=error-all "$patch"
  done
  go test -modfile="$work/factory.mod" ./internal/wecom -run '^Test(DirectReplay|DirectFollow|RequestGate|ConsolePauseDuringReceive)'
  while read -r file
  do
    test ! -e "$file"
    cp "$root/$file" "$file"
  done < "$root/docs/wecom-notices/shared-files.txt"
  patch="$root/docs/wecom-notices/private.patch"
  git apply --check --whitespace=error-all "$patch"
  git apply --whitespace=error-all "$patch"
  go vet -modfile="$work/factory.mod" ./internal/wecom ./cmd/mistermorph/consolecmd
  go test -race -count=1 -modfile="$work/factory.mod" ./internal/wecom
  go test -race -count=1 -modfile="$work/factory.mod" ./cmd/mistermorph/consolecmd -run '^TestWeCom(Factory|OwnerCompletion|CompletionTopic|Console|ChatHasNoTools|GuardAuditSink|OwnerAccess)'
  (cd web/console-nsh && nsh check)
  web/console-nsh/scripts/test.sh tests/settings-wecom-factory.test.tsx
)
```

`TestNoticesTwoSourcesSocket` uses a temporary SQLite database and an
in-memory socket. It exercises both unsolicited writes, reversed ACK order,
a wrong sender, duplicate callbacks, ambiguity, explicit questions, a
source-specific follow-up, revocation and normal chat. The private test
`TestNoticesDirectBusyAndSplitReplay` holds a monitor open, checks the
original final and status, then replays both partners after restart.

## Independent device review

These checks need separate authorization. No tenant check or activation is
part of the offline build.

- Confirm authenticated private sender identity, exact paired-user routing,
  and absence of messages on other accounts or in groups.
- Verify native private Markdown support, byte counting with multibyte text,
  documented boundary behavior and display of the reference and reply hint.
- Check successful, rejected, missing and late ACKs, request correlation,
  inactivity limits and reconnect behavior. Confirm no blind resend.
- Check both choices independently, baseline, disable, clear and re-pair.
  Verify short questions with two visible events, expired references, and
  private display on the intended device.
- Verify FT271 status, approval display and one final on the original stream
  while a notice arrives. Confirm no notice text appears in task or memory
  views. Review audit entries for redaction and source attribution.
