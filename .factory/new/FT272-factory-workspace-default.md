# Open Factory on the current thread’s workspace board

## factory · 2026-12-16 21:51

Owner-requested Morph UI fix. Opening Factory from the top-right plugin button currently restores the last board viewed elsewhere, even when the active thread has a different workspace with its own board.

- On each open, default to the board matching the active thread’s workspace, ahead of the remembered selection. Use the workspace’s repository identity, not the thread title or hardcoded names.
- Keep the dropdown. A manual switch should stick while the panel is open, including across refreshes, without overriding the default on a subsequent open in another workspace.
- Preserve the existing fallback if no workspace or no unambiguous matching board is available.
- Verify both directions: after viewing `mistermorph`, opening Factory in a GymCoach thread selects `gym-coach`; after viewing `gym-coach`, opening it in a Morph thread selects `mistermorph`. Cover manual switching and the no-match case in regression tests.

Scope: Morph’s Factory panel only. These are example boards; no Gym Coach application or board configuration changes.
