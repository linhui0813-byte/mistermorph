// Hui's shell check and installer are native. Even a server advertising an APK can
// only affect the server row. Only a tap on the native offer can initiate an install.
import { type App, expect, test } from "nsh/test";
import { type ApiHandler, openConsole } from "./harness";

const CHECK = "id:settings-update-check";
const INSTALL = "id:settings-update-shell-install";
const ACTION = "Update Morph Hui to 0.3.190";
const OFFER = { status: "available", version: "0.3.190", token: "test-offer" };
const CHECK_ERROR = "Couldn’t check for Morph Hui updates. Please try again.";
const BUSY = "A Morph Hui update is already in progress. Check again later.";
const INSTALL_ERROR = "Android couldn’t install the Morph Hui update. Check for updates again.";
const SERVER = {
  current_version: "0.9.0",
  latest_version: "1.0.0",
  update_available: true,
  release_notes: "- Server changes",
  download: { status: "available", os: "android", url: "https://downloads.example/ordinary.apk" },
  installable: true,
};
const shellSays = (app: App, text: string) => app.shows(`id:settings-update-head >> text:${text}`);
const nativeCalls = (app: App, action: "check" | "install") => app.host.calls().filter((call) => call.name === `morph.hui.${action}`);

function noFallback(app: App) {
  expect(app.count("id:settings-update-shell-download")).toBe(0);
  expect(app.count("id:settings-update-shell-open-releases")).toBe(0);
  expect(app.count("id:settings-update-server-download")).toBe(0);
  expect(app.count("id:settings-update-server-open-releases")).toBe(0);
  expect(app.texts()).not.toContain("Download for Android");
  expect(app.openedUrls()).toEqual([]);
}

async function openHui(options: { enabled?: boolean; check?: unknown; install?: unknown; server?: ApiHandler; lookup?: ApiHandler } = {}) {
  const fixture = await openConsole({
    platform: "android",
    location: "/e/default/settings/system",
    host: {
      "morph.shell.info": { version: "0.3.180", build: "3180", huiUpdates: options.enabled ?? true },
      // The updater runs on a signed-in Hui phone with no saved pairing.
      "morph.device.support": { storage: true, trust: true },
      "morph.device.identity": { status: "none" },
      "morph.device.load": { status: "none" },
      "morph.device.save": true,
      "morph.hui.check": options.check ?? OFFER,
      "morph.hui.install": options.install ?? { status: "confirmation" },
    },
    api: {
      "GET /proxy:/todo/tasks": { body: { items: [] } },
      "GET /proxy:/tasks": { body: { items: [] } },
      "GET /proxy:/topics": { body: { items: [] } },
      "GET /settings/auto-update": options.lookup ?? { body: { current_version: "0.9.0" } },
      "POST /settings/auto-update/check": options.server ?? { body: SERVER },
    },
  });
  await fixture.app.waitFor("id:settings-update-shell-state >> text:v0.3.180");
  if (options.enabled !== false) expect(fixture.app.shows("id:settings-update-shell >> text:Android app")).toBe(true);
  return fixture;
}

test("Hui checks natively and hands off just the offer from the tapped button; the server keeps its own notes", async () => {
  const { app, calls } = await openHui();
  await app.waitFor("id:settings-update-server-state >> text:v0.9.0");
  expect(calls.filter((call) => call.path === "/settings/auto-update/check")).toHaveLength(0);
  expect(nativeCalls(app, "check")).toHaveLength(0);
  expect(app.count(INSTALL)).toBe(0);
  await app.press(CHECK);
  await app.waitFor(ACTION);
  await app.waitFor("Core · v1.0.0");
  expect(app.count("id:settings-update-note-entry")).toBe(1);
  expect(app.count("id:settings-update-all-releases")).toBe(1);
  expect(app.shows("id:settings-update-notes >> text:Server changes")).toBe(true);
  expect(app.shows("id:settings-update-shell-state >> text:→ v0.3.190")).toBe(true);
  expect(app.shows("id:settings-update-server-state >> text:→ v1.0.0")).toBe(true);
  expect(app.count(`label:${ACTION}`)).toBe(1);
  expect(nativeCalls(app, "check").map((call) => call.data)).toEqual([{}]);
  const requests = calls.filter((call) => call.path === "/settings/auto-update/check");
  expect(requests).toHaveLength(1);
  expect(requests[0].query.has("download_os")).toBe(false);
  expect(nativeCalls(app, "install")).toHaveLength(0);
  noFallback(app);
  await app.press(INSTALL);
  await app.waitUntil(() => shellSays(app, "Not checked yet"));
  expect(nativeCalls(app, "install").map((call) => call.data)).toEqual([{ token: OFFER.token }]);
  expect(app.count(INSTALL)).toBe(0);
  expect(app.shows("id:settings-update-shell-state >> text:v0.3.180")).toBe(true);
  noFallback(app);
});

test("Hui offers a higher build even when the upstream display version is unchanged", async () => {
  const { app } = await openHui({ check: { ...OFFER, version: "0.3.180" } });
  await app.press(CHECK);
  await app.waitFor("Update Morph Hui to 0.3.180");
  expect(app.count(INSTALL)).toBe(1);
  expect(nativeCalls(app, "install")).toHaveLength(0);
  await app.press(INSTALL);
  await app.waitUntil(() => shellSays(app, "Not checked yet"));
  expect(nativeCalls(app, "install").map((call) => call.data)).toEqual([{ token: OFFER.token }]);
  noFallback(app);
});

test("pending, current, failed or disabled Hui checks never offer the server's APK", async () => {
  let reply: unknown = OFFER;
  const { app } = await openHui({ check: () => reply });
  await app.press(CHECK);
  await app.waitFor(ACTION);
  const cases: [unknown, string][] = [
    [{ status: "pending" }, "New upstream version available — Morph Hui update pending"],
    [{ status: "current" }, "You’re up to date"],
    [{ error: "busy" }, BUSY],
    [{ error: "check" }, CHECK_ERROR],
    [{ status: "available", version: "0.3.191" }, CHECK_ERROR],
    [{ ...OFFER, token: " " }, CHECK_ERROR],
    [{ ...OFFER, version: "not a version" }, CHECK_ERROR],
    [{ status: "current", error: "check" }, CHECK_ERROR],
    [null, CHECK_ERROR],
  ];
  for (const [answer, text] of cases) {
    reply = answer;
    await app.press(CHECK);
    await app.waitUntil(() => shellSays(app, text) && app.enabled(CHECK));
    expect(app.count(INSTALL)).toBe(0);
    noFallback(app);
  }
  expect(nativeCalls(app, "check")).toHaveLength(1 + cases.length);
  expect(nativeCalls(app, "install")).toHaveLength(0);

  const disabled = await openHui({ enabled: false });
  await disabled.app.waitFor("id:settings-update-server-state >> text:v0.9.0");
  await disabled.app.press(CHECK);
  await disabled.app.waitFor("Core · v1.0.0");
  expect(shellSays(disabled.app, "Update checks aren't available for this app.")).toBe(true);
  expect(nativeCalls(disabled.app, "check")).toHaveLength(0);
  expect(disabled.calls.some((call) => call.query.has("download_os"))).toBe(false);
  expect(disabled.app.count(INSTALL)).toBe(0);
  noFallback(disabled.app);
});

test("an install failure or cancellation consumes the offer; only a fresh check can retry", async () => {
  let attempt = 0;
  let reply: unknown;
  const { app } = await openHui({
    check: () => ({ ...OFFER, token: `offer-${++attempt}` }),
    install: () => reply,
    server: { status: 502, body: { error: "server unreachable" } },
  });
  const cases: [unknown, string][] = [
    [{ error: "invalid" }, "Couldn’t verify this Morph Hui update. Check for updates again."],
    [{ error: "download" }, "Couldn’t download the Morph Hui update. Check for updates again."],
    [{ error: "permission" }, "In Android settings, allow Morph Hui to install apps from this source, then check for updates again."],
    [{ error: "installer" }, INSTALL_ERROR],
    [{ error: "busy" }, BUSY],
    [{ error: "check" }, CHECK_ERROR],
    [{ status: "unknown" }, INSTALL_ERROR],
    [{ status: "cancelled" }, "Not checked yet"],
  ];
  for (const [answer, text] of cases) {
    reply = answer;
    await app.press(CHECK);
    await app.waitFor(ACTION);
    await app.press(INSTALL);
    await app.waitUntil(() => shellSays(app, text));
    expect(app.count(INSTALL)).toBe(0);
    noFallback(app);
  }
  expect(nativeCalls(app, "install").map((call) => call.data)).toEqual(cases.map((_, index) => ({ token: `offer-${index + 1}` })));
  await app.waitFor("Couldn't check for updates: server unreachable");
});

test("native exceptions show retryable messages without leaking the host's diagnostic", async () => {
  let fail = true;
  const reject = () => { throw new Error("native diagnostic"); };
  const { app } = await openHui({ check: () => (fail ? reject() : OFFER), install: reject });
  await app.press(CHECK);
  await app.waitFor(CHECK_ERROR);
  fail = false;
  await app.press(CHECK);
  await app.waitFor(ACTION);
  await app.press(INSTALL);
  await app.waitFor(INSTALL_ERROR);
  expect(app.texts().some((text) => text.includes("native diagnostic"))).toBe(false);
  expect(app.count(INSTALL)).toBe(0);
  noFallback(app);
});

test("two taps on one offer can only request one install, even when Android cancels", async () => {
  const { app } = await openHui({ install: { status: "cancelled" } });
  await app.press(CHECK);
  await app.waitFor(ACTION);
  // The second press may already see the button gone.
  await Promise.all([app.press(INSTALL), app.press(INSTALL).catch(() => {})]);
  await app.waitUntil(() => shellSays(app, "Not checked yet"));
  expect(app.enabled(CHECK)).toBe(true);
  expect(app.count(INSTALL)).toBe(0);
  expect(nativeCalls(app, "check")).toHaveLength(1);
  expect(nativeCalls(app, "install")).toHaveLength(1);
});

test("a slow server lookup or check cannot block Hui retries or overwrite the newer server result", async () => {
  let reply: unknown = { error: "check" };
  const { app, calls } = await openHui({
    lookup: { body: { current_version: "0.8.0", build_channel: "pro" }, delay: 1500 },
    server: { body: SERVER, delay: 800 },
    check: () => reply,
  });
  void app.press(CHECK).catch(() => {});
  await app.waitFor(CHECK_ERROR);
  reply = OFFER;
  await app.press(CHECK);
  await app.waitFor(ACTION);
  expect(calls.filter((call) => call.path === "/settings/auto-update/check")).toHaveLength(1);
  await app.waitFor("id:settings-update-server-state >> text:v0.9.0");
  await app.waitFor("id:settings-update-server-state >> text:v0.9.0 · Pro");
  expect(app.count(INSTALL)).toBe(1);
  noFallback(app);
});
