# Morph Factory cleanup

These rules apply to every item on `linhui0813-byte/mistermorph`, including
fix rounds, repeat reviews and individual items in a batch ship.

## If a folder is busy, skip cleanup

Before either cleanup stage, check all folders needed for that item (build
and review before Ready; build, review and ship after a verified Ship).
If any is in use, locked by another run, or cannot be confirmed idle, skip
**the entire cleanup for that item** immediately. This also applies to manual
cleanup requests. Do not wait, poll, retry, take over locks or delete files.
Report `skipped — busy` and name the affected folder. A run's own lock alone
is not a sign of other activity; its task processes must still be finished.

A recorded busy skip does not block an otherwise passing review or change a
verified Ship result. It is not a completed cleanup. All other review and
Ship requirements still apply.

## Before every move to Ready

- Once the task's processes have stopped, the builder and reviewer each remove
  unused files and caches from their own task directories. Examples include
  throwaway test homes, scratch files, redundant logs and stale build outputs.
- Keep dependencies, caches and diagnostics still needed for fixes or retests.
- Before moving the item from `review/` to `ready/`, the reviewer records the
  busy skip above or verifies and records both cleanup results in the review
  notes. “Nothing to remove” is a valid result. If either check is incomplete
  for any other reason, leave the item in `review/` and report the blocker.

## After each successful Ship

- The ship manager checks each item separately. Verify that its merge is on
  `origin/<base>` (use `base` from `factory.toml`) and that its file is in
  `.factory/done/` on `origin/factory_board`. Do not perform final cleanup for
  failed, skipped or unverified items. Keep their diagnostics for the retry.
- Once verified, remove leftover temporary files, caches, intermediate builds
  and dependency copies used only by that task across build, review and ship.
  Remove an item worktree only if it is idle, clean and fully merged, with no
  deliverables or other files to keep. Report what was removed and list any
  skips or failures separately from the ship result.

## At both stages

Only remove disposable files proven to belong to the task. Keep deliverables
and test evidence outside scratch directories. Preserve existing files, user
and runtime data, credentials, shared caches, installed tools and all branches.
Never follow links outside the task, touch another run's files or sweep system
temporary directories. If ownership or use is uncertain, leave it and report
why. This policy does not authorize a ship or the branch-deleting `clean` action.
