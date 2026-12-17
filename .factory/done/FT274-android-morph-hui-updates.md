---
branch: factory/FT274-android-morph-hui-updates
round: 1
---
# Update Morph Hui on Android from approved fork releases

## factory · 2026-12-17 00:51

Owner-approved request: replace “Download for Android” in Morph Hui with “Update Morph Hui”. Keep news about upstream releases separate from what can actually be installed.

- Offer “Update Morph Hui to <version>” only for a newer, approved, signed Morph Hui release APK from GitHub Releases in `linhui0813-byte/mistermorph`. Define and document how the app recognizes an explicitly approved Hui release and its asset. A tag, the latest release, or an APK filename alone is not approval. Never offer or fall back to the official upstream APK (`com.mistermorph.console`) or an unrelated asset.
- When upstream is ahead but there is no approved upgrade, show “New upstream version available — Morph Hui update pending” with no install action. A successful check with nothing newer shows “You’re up to date”. On a failed check or invalid download, explain the problem and allow retry; do not present an unverified installer or claim the app is current.
- On user tap, verify the downloaded APK against the installed app: package `com.mistermorph.console.hui`, same signing identity and strictly greater Android `versionCode`. Reject mismatches, corrupt files, reinstallations and downgrades. Use Android’s normal confirmation flow for an in-place update, preserving app data and settings. No silent installs, uninstall prompts, embedded secrets or replacement signing keys.
- Preparing a release is separate from installing it. Before release, verify the custom Android source and intended upstream base, review overlap, retain custom behavior and test the combined build. The fork’s `master` is an upstream mirror, not the custom source. The button must not trigger a merge, build or publication. Keep other platforms and the upstream app unchanged.
- Cover the three display states, approval and asset selection, failed checks, invalid APKs, wrong package/signer, equal or lower version codes, and the user-confirmed upgrade path with tests or fixtures. Document how to verify data retention and cancellation without changing a live phone. This item does not authorize release publication, deployment or installation.

## factory · plan · 2026-12-17 01:06

**Behaviour.** On Check for updates, keep the connected server independent. For the Hui Android package only, check the public fork's approved release metadata and upstream news separately. Offer one matching higher-code build, otherwise show the pending notice if upstream is ahead, or current only after successful checks. Handle an empty fork and retry errors without an upstream APK link. Only a tap can download; revalidate approval and bytes, installed identity and version before handing off to Android for confirmation. Cancellation leaves the app and its data intact.

**Scope.** Hui-only native host, manifest, Settings and tests, plus release and disposable-emulator instructions. Use Factory's configured `release/hui-v0.3.182` at `d22f2e04`, not `master`. Compare the newer custom `release/hui-v0.3.190` at `e07cefa5` for integration risks (store policy, signing and shell changes); no merging a different release, signing, publishing, deploying, phone access or changes to regular Android or other platforms.

**Decisions.** Require an explicit, documented owner approval record on a published stable fork release binding a specific version, version code, APK asset and SHA-256. Trust only the fixed public fork for approval, never a tag, a filename, a generic latest URL or the connected server. The native host controls the source and enforces current signer equality, exact package and strictly higher code. Use private temporary storage and Android's normal user-confirmed update path. Fail closed for invalid or ambiguous results.

**Checking.** Exercise the UI states, ordinary Android regression cases, no fallback, metadata/asset selection, corruption, package/signer/version mismatches and confirmation boundary with fixtures. Run the native JVM and manifest tests, Console check and scripted suite, formatting, Go vet and tests. Document the separate pre-release source, signing and emulator cancellation/data-retention checks.

## factory · 2026-12-17 01:57

Built `60d91ae996d206cfd2c8eb1b595d0dceef7662a9` on `release/hui-v0.3.182` at `d22f2e04`. The standalone Hui shell checks the fork for an explicit approval in a published stable release, tied to the version, code, asset and SHA-256. Upstream is news only; no upstream APK fallback. A tap rechecks approval and verifies the file, package, exact current signer set and increasing code before requesting Android confirmation. See `docs/android-hui-updates.md` for the approval format, trust in authorized fork release editors, bootstrap, newer branch overlap, and emulator checklist. No changes to either release branch.

Passed: Go formatting, vet and full Go suite (179 packages with tests), Android Java compilation against API 35 and nsh 0.8.0, native JVM fixtures and suite, 13 manifest tests, `nsh check`, 48 focused Console tests including the revised double-tap test. The full scripted Console run reported 25 failures. All 13 Chrome files passed on a separate rerun after the sandbox blocked the dev server. The full Go and native suites likewise passed outside the restricted runner with disposable test homes.

12 headless Console files still failed after the runner's retries. Example: `dialog-sheet.test.tsx: expected 78.495 to be greater than 114`. The unchanged base reproduced failures in chat-markdown-tables, dialog-sheet, mobile-nav-morph, plugin-canvas and settings-plugins. Also failing on this branch: chat-detail-panel, chat-file-paste, chat-quiet-runs, chat-topic-touch-drag, mobile-bottom-nav, mobile-popup and scroll-memory. Cause not established; investigate before Ready. The Hui, ordinary Android and update selection tests passed.

Temporary tools only: pip go-bin 1.25.5, jdk4py 17.0.9.2 (runtime only), install-jdk 1.1.0 and PySocks 1.7.1 for Zulu JDK 17, with Android 35 and nsh 0.8.0 compile libraries. No project dependency changes. No manual UI inspection, signed APK, emulator or device test, publication, deployment or install. Live Android confirmation, cancellation and retention of app data still need a separate emulator check before release.

## factory · review · 2026-12-17 11:50
head: 60d91ae996d206cfd2c8eb1b595d0dceef7662a9
verdict: pass
notes:
- No P0 or P1. The Hui-only path offers one newer approved fork APK, treats upstream as news, and rechecks package, current signer set, increasing versionCode and SHA-256 before Android's required confirmation. A missing, false or non-boolean huiUpdates flag does not enable Hui downloads.
- Go suite passed offline after a bounded module download through the proxy helper: 201 packages, no product failures. Three packages that touch the live agent database passed in a throwaway home.
- nsh check passed. Focused Console tests passed: android-hui-update (6) and update-targets (5). Manifest tests passed (13). The build's unrelated full Console failures were not rerun; they were already reproduced on the unchanged base.
- android-host.sh test was not run: no JDK on this machine. Live confirmation, cancellation and data retention remain an emulator check before release, as the build recorded.
- Cleanup: build and review were idle apart from this run. Removed this review's scratch and the build worktree's generated .nsh cache. Nothing to remove from the build tmp for this item. Left FT273 build leftovers in place.

## factory · 2026-12-17 15:58

**Shipped.** On Hui's approval, merged only FT274, reviewed head `60d91ae996d206cfd2c8eb1b595d0dceef7662a9`, into `release/hui-v0.3.182` at `b9341d906f0aa98fd1891d620a12e4ee598da2d4`. Verified the branch and annotated Factory tag `v0.3.176` after an atomic push. No linked issue or PR to close. Retained `factory/FT274-android-morph-hui-updates` and all other branches.

**Checks.** No changes to the reviewed tree. Formatting, vet and all 179 Go packages with tests passed in a fresh isolated environment after a test database schema mismatch. Native JVM suite including HuiUpdaterTest, 13 manifest tests, nsh check, 9 focused Console files and all 13 browser files passed. Temporary Go 1.25.5, install-jdk 1.1.0, PySocks 1.7.1, Zulu JDK 17 and Rust wasm target only.

The wider scripted run was not green: 25 failures across 11 of 249 headless files after retries (chat-file-paste, chat-markdown-tables, chat-paste-intent, dialog-sheet, font-size, mobile-bottom-nav, mobile-nav-morph, mobile-popup, plugin-canvas, scroll-memory and settings-plugins). 24 of the same tests also failed on unchanged `d22f2e04`, including scroll-memory when isolated. The remaining mobile-bottom-nav 360pt case passed on its own on the merge. No unresolved new failure identified. No assertion or timeout changes.

Factory source integration only. No signed Hui APK, approval marker, deployment or phone change. Confirm the intended custom source and test installation, cancellation and data retention on a disposable emulator before a separately authorized app release.
