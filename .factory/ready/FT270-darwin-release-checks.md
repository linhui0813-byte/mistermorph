---
branch: factory/FT270-darwin-release-checks
round: 1
---
# Fix macOS Keychain vet and portable installer checks

## factory · 2026-12-13 20:57

The owner asked for a separate fix for the pre-existing Go checks that blocked FT268. Restore the required checks on the custom release base without changing WeCom, the release checks, user settings or the permissions of existing installations. Keep the previously reviewed item separate.

## factory · plan · 2026-12-13 20:58

- Behaviour: Keep the macOS password buffer typed from lookup to release, copying its exact length before freeing it and returning on a failed lookup as before. Test with fake bytes, not a real Keychain entry. Test platform-specific warnings without leaking backend details on a failed install.
- Scope: Fix the macOS binding and installer test assumptions, not WeCom, the release configuration, deployment or existing skill permissions.
- Decisions: Preserve the existing directory mode for updates, check the explicit clean-install mode and count actual filenames instead of probing a case alias. Keep independent checks for Linux messages.
- Checking: Run formatting, vet and all Go tests with an isolated home; test strict and standard permission masks, and verify compatibility with the reviewed WeCom commit in a temporary merge.

## factory · 2026-12-13 21:11

Built 4aa00aab35543a1dd3ee23a802a99caa95e95234 on release/hui-v0.3.182 at 599bbb40. The macOS Keychain binding now passes the returned buffer as a byte pointer through copying and release, without a uintptr round trip. The regression test clears a fake buffer on release and verifies the binary copy and single free. Setup warning tests check host behaviour and exercise platform-specific hints separately. Skill tests check the existing mode on update, 0755 on clean replacement, and one actual SKILL.md entry even on a case-insensitive disk. No installer runtime policy or release check was changed.

Reproduced all four blockers on the earlier clean base d854a819. On the current base plus FT270, gofmt, go vet ./... and go test ./... passed (178 packages). Focused tests passed with umask 077 and 022. A temporary local merge with the independently reviewed FT268 at 7bc8a00c passed the same required command (179 packages, including internal/wecom). The merge was not pushed. Go 1.25.5 and Node 22.20.0 were temporary, no persistent installs. The local coding CLI was unavailable; the same four-file patch was applied by the coding fallback and its commit and checks completed locally. No live Keychain, Console, or WeCom pilot testing in this fix. No changes to FT268 or release branches. Independent review is pending.

## factory · review · 2026-12-13 22:50
head: 4aa00aab35543a1dd3ee23a802a99caa95e95234
verdict: pass
notes:
- Required command passed with temporary Go 1.25.5: gofmt, go vet ./..., and go test ./... (178 packages). The changed packages also passed with umask 022 and 077.
- The Keychain lookup keeps the returned buffer as a byte pointer, copies its exact length, then frees that same pointer. The new test uses a fake buffer and does not open the login keychain.
- Installer behavior is unchanged. Tests now expect the existing directory mode on update, 0755 after a clean replacement, and one real SKILL.md name.
- Not run: a live Keychain lookup. Console sources did not change, so nsh check was not run. FT270 and the reviewed FT268 branch change no common files.
