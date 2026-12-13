---
branch: factory/FT269-desktop-factory-webview
round: 1
---
# Restore the interactive Factory board in Morph for macOS

## factory · 2026-12-13 18:46

Owner-requested fix. In the packaged Morph desktop app on macOS, open the Factory canvas from a Solo conversation. The Factory header and panel appear, but the body reads “WebView is not available in this build” instead of showing the interactive board.

### Investigation and scope

On the custom base at `d854a819`, `desktop/nsh/Cargo.toml` disables `nsh-platform-gpui` defaults and omits `webview`. The no-WebView implementation in `desktop/nsh/vendor/nsh-platform-gpui/src/native/web.rs` draws this exact message. `web/console-nsh/components/plugins/PluginCanvasView.tsx` uses a WebView. Confirm the effective feature set in the packaged build and restore native WebView support on macOS. Check for an existing upstream fix before duplicating work. Keep the app’s updater, other platforms and unrelated plugin behavior intact; avoid adding unnecessary dependencies to other targets.

### Acceptance checks

- In a release-mode macOS app, open Factory from Solo. The embedded board renders real or fixture items by stage. Scroll, open an item, resize the panel, close it and reopen it. No placeholder, blank panel or stale overlay.
- Verify the existing canvas message bridge with a harmless fixture: a permitted action is delivered exactly once and an undeclared action is rejected. Keep the sandbox, navigation restrictions and credentials boundary intact. Do not trigger a live build, review or ship to test this.
- Add a regression check for the macOS desktop build and exercise the packaged app, not just the browser UI. Record the build configuration, tests and any unverified manual steps. No deployment as part of this request.

## factory · plan · 2026-12-13 19:02

**Behaviour.** On first open in macOS Solo, the existing canvas should render its isolated HTML, receive initial state (including an empty queue), and scroll and resize as a native view. A declared action goes through the existing confirmation and dispatch exactly once. Undeclared messages do not reach the plugin. Keep existing loading, error/retry, navigation policy and session cleanup when the panel closes and reopens.

**Scope.** Enable the vendored nsh native WebView for macOS release and test builds. Refresh the desktop lockfile minimally, correct the feature regression test and any directly misleading desktop documentation. No change to the Console bridge, permissions, updater, other targets' effective features or plugin actions. No deployment.

**Decisions.** The current release and upstream master (1771ad6e) still omit the feature. Use a macOS-only Cargo dependency feature with defaults off, not a global toggle or a new browser stack. Keep the pinned nsh and GPUI versions. Check the resolved graph, not just manifest text.

**Checking.** Run the desktop feature regression test, inspect normal dependencies on macOS, Windows and Linux, and run the existing isolated canvas fixture tests and required Go checks against the build and clean base. Build and check a release macOS bundle. Exercise a harmless staged board and message bridge in isolation where safe; record what still needs hands-on checks for scroll, detail, resize, close/reopen and overlays. No real Factory actions.

## factory · 2026-12-13 19:16

**Round 1.** Built on `release/hui-v0.3.182` at `d854a819`, pushed `2f95ebc2` and `d37356a92141b800ef33f3080cd7112d84ffde03`. Added only `webview` to the macOS-specific vendored nsh-platform-gpui 0.8.0 dependency with defaults off, kept shared runtime coverage and the app's own updater, and updated the desktop regression check and README. No changes to the bridge, plugin, Console, policies, credentials, protected files or release branch. Checked upstream master `1771ad6e` and found no matching fix. The manager committed the coder's work because the sandbox denied index writes.

**Native checks.** `cargo tree --locked` shows WebView and lb-wry on arm64 and x86_64 macOS only, not x86_64 Windows or Linux. No GPUI updater or GTK on any of the four. The normal release build stopped at `xcrun: error: unable to find utility "metal", not a developer tool or in PATH`. For local verification only, used `cargo build --release --locked --features gpui_platform/runtime_shaders` on macOS arm64. The final `nsh_features` release regression passed (1/1). Built the no-embed Go backend and ad-hoc signed and verified the app using the bundle portion of the macOS packaging script. The Console app binary links WebKit, contains WKWebView and the message bridge, and has no fallback placeholder string.

**Packaged fixture passed.** A separate ad-hoc `.app` used the same release shell and runtime shader option, a temporary bundled fixture using the unchanged `openCanvasSession`, incognito WebView, canvas navigation allowlist and restrictive CSP, a fresh home and a mock loopback endpoint. The native page reported staged items, opened the fixture detail, scrolled 1,177 px, resized from 450 to 580, closed and reopened at 580. The stub counted one confirmation and one harmless `inspect` dispatch; an undeclared action was rejected on both mounts. No real Factory action. Not a visual check of the real Solo panel: still check it by hand for drag, overlay cleanup, confirmation visibility, blank frames and real Factory data in a standard Metal-toolchain build. No DMG, notarization, installation or deployment.

**Non-green checks.** Headless plugin canvas: 16/17 passed, including action validation and dispatch. The plugin load/unload and panel drag test timed out again on its own on this branch and the clean base. The browser fixture could not run without a supported browser. Formatting passed. The required Go command failed again on retry at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate `go test ./...` outside the coder sandbox failed only in `TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails`, `TestRemoteSkillInstallMovesTheFetchedFilesIn` and `TestRemoteSkillReviewCannotReplaceSkillFile`. Identical vet output and three test names on a clean base snapshot; unrelated failures left unchanged for review.

**Tooling.** Temporary isolated Node 22.20.0, mise 2026.12.7, Rust 1.99.1, Go 1.25.5, nsh 0.8.0. No persistent installs. Cargo added 91 lockfile package versions for the feature including lb-wry 0.53.3 and objc2-web-kit 0.3.2 and cross-target optional dependencies, without replacing previous locked versions. No new packages linked into the checked Windows or Linux graphs for WebView.

## factory · review · 2026-12-13 20:06
head: d37356a92141b800ef33f3080cd7112d84ffde03
verdict: pass
notes:
- `gofmt -l .` is clean. `go vet ./...` and `go test ./...` fail here and on `release/hui-v0.3.182` at `d854a819` with the same pre-existing results: `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`, plus `TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails`, `TestRemoteSkillInstallMovesTheFetchedFilesIn` and `TestRemoteSkillReviewCannotReplaceSkillFile`.
- The desktop feature regression passed, 1/1, compiled with `gpui_platform/runtime_shaders` because this machine has no Metal compiler. `cargo tree --locked` shows `lb-wry` on the host target and not on Linux or Windows. A normal release build and hands-on Solo checks were not repeated.

## factory · 2026-12-13 20:58

**Shipped on the fork.** Owner-approved FT269 only. Merged reviewed head `d37356a92141b800ef33f3080cd7112d84ffde03` into `release/hui-v0.3.182` at `599bbb4090ba28e6a949b3ab6d7bb39fc6496c2e` and verified the pushed ref. The merge tree is identical to the reviewed head. Upstream `v0.3.182` (`ff6925cf`) still omits WebView; the fork's custom behavior is preserved. No tag specified in the fork settings, no linked issues or PRs to close, and the feature branch was retained. No deployment or app installation.

**Desktop.** Release-mode Cargo tests passed on the merge and re-merge: 150 passed including the `nsh_features` regression, 5 ignored. Locked dependency graphs enable WebView and lb-wry on arm64 and x86_64 macOS only, not Windows or Linux. Used `gpui_platform/runtime_shaders` because the Metal compiler is unavailable. The temporary Rust toolchain warned that debug information could not be stripped; tests ran successfully. No standard Metal build, packaging or hands-on Solo retest in this ship run. Temporary tools only: Go 1.25.5, Rust 1.99.1, Node 22.20.0, mise 2026.12.7 and nsh 0.8.0.

**Existing Go failures.** Formatting passed. The configured suite stopped at `internal/secref/os_store_darwin.go:198:52: possible misuse of unsafe.Pointer`. A separate `go test ./...` failed only in `TestProtectInstallSetupSecretsFallsBackToConfigWhenStoreFails`, `TestRemoteSkillInstallMovesTheFetchedFilesIn` and `TestRemoteSkillReviewCannotReplaceSkillFile`. Verified identical vet output, package results and failure details on both merges and clean base `d854a819e1283c15c76f25ce15b8f362a22ace85`. No new failure; unrelated baseline issues left unchanged.
