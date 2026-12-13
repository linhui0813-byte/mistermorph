# Restore the interactive Factory board in Morph for macOS

## factory · 2026-12-13 18:46

Owner-requested fix. In the packaged Morph desktop app on macOS, open the Factory canvas from a Solo conversation. The Factory header and panel appear, but the body reads “WebView is not available in this build” instead of showing the interactive board.

### Investigation and scope

On the custom base at `d854a819`, `desktop/nsh/Cargo.toml` disables `nsh-platform-gpui` defaults and omits `webview`. The no-WebView implementation in `desktop/nsh/vendor/nsh-platform-gpui/src/native/web.rs` draws this exact message. `web/console-nsh/components/plugins/PluginCanvasView.tsx` uses a WebView. Confirm the effective feature set in the packaged build and restore native WebView support on macOS. Check for an existing upstream fix before duplicating work. Keep the app’s updater, other platforms and unrelated plugin behavior intact; avoid adding unnecessary dependencies to other targets.

### Acceptance checks

- In a release-mode macOS app, open Factory from Solo. The embedded board renders real or fixture items by stage. Scroll, open an item, resize the panel, close it and reopen it. No placeholder, blank panel or stale overlay.
- Verify the existing canvas message bridge with a harmless fixture: a permitted action is delivered exactly once and an undeclared action is rejected. Keep the sandbox, navigation restrictions and credentials boundary intact. Do not trigger a live build, review or ship to test this.
- Add a regression check for the macOS desktop build and exercise the packaged app, not just the browser UI. Record the build configuration, tests and any unverified manual steps. No deployment as part of this request.
