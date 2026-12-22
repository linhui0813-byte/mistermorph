import { expect, test } from "nsh/test";
import { type ApiHandler, openConsole } from "./harness";

const toggle = "id:settings-wecom-factory-alerts-switch";
const refresh = "id:settings-wecom-factory-refresh";
const paired = {
  connection: "ready", bound: true,
};
const available = { enabled: false, reason: "ready", revision: "first" };

async function openFactory(get: ApiHandler, post: ApiHandler = { status: 409, body: {} }) {
  const { app, calls } = await openConsole({
    location: "/e/default/settings/channels",
    api: {
      "GET /settings/console": { body: {
        config_revision: "rev-1", managed_runtimes: ["wecom"], config_values: {},
        field_states: { "wecom.bot_id": { configured: true }, "wecom.bot_secret": { configured: true } },
      } },
      "GET /settings/wecom": get,
      "POST /settings/wecom": post,
    },
  });
  await app.waitFor("id:settings-channel-wecom");
  await app.press("id:settings-channel-wecom");
  await app.waitFor(toggle);
  return { app, posts: () => calls.filter((c) => c.method === "POST" && c.path === "/settings/wecom").map((c) => c.json) };
}

test("WeCom Factory alerts require explicit consent and can be revoked while paused", async () => {
  let view: object = { ...paired, factory_alerts: available };
  const { app, posts } = await openFactory(() => ({ body: view }), (request) => {
    view = request.json.action === "enable_factory_alerts"
      ? { ...paired, connection: "reconnecting", factory_alerts: { enabled: true, revision: "second", reason: "uncertain" } }
      : { connection: "unpaired", bound: false };
    return { body: {} };
  });
  await app.waitFor("Delivery available");
  expect(app.texts().some((s) => s.includes("Factory changes for MisterMorph"))).toBe(true);
  expect(posts()).toEqual([]);
  await app.press(toggle);
  await app.waitFor("id:settings-wecom-factory-recovery");
  expect(app.shows("Delivery uncertain. Check the chat before taking action.")).toBe(true);
  expect(app.enabled(toggle)).toBe(true);
  await app.press(toggle);
  await app.waitFor("Pair this private chat first.");
  expect(app.enabled(toggle)).toBe(false);
  expect(posts()).toEqual([
    { action: "enable_factory_alerts", factory_revision: "first" },
    { action: "disable_factory_alerts", factory_revision: "second" },
  ]);
});

test("WeCom Factory alerts fail closed on missing prerequisites and refresh after a stale choice", async () => {
  let state: object = { ...paired, factory_alerts: { ...available, reason: "transport" } };
  let offline = false;
  const { app, posts } = await openFactory(
    () => offline ? { status: 503, body: {} } : { body: state },
    () => {
      state = { ...paired, factory_alerts: { ...available, revision: "new", reason: "source" } };
      return { status: 409, body: {} };
    },
  );
  await app.waitFor("text:/aibot_send_msg/");
  expect(app.enabled(toggle)).toBe(false);
  state = { ...paired, factory_alerts: { ...available, revision: "" } };
  await app.press(refresh);
  await app.waitFor("Alert status unavailable. Refresh before changing alerts.");
  expect(app.enabled(toggle)).toBe(false);
  state = { ...paired, factory_alerts: available };
  await app.press(refresh);
  await app.waitFor("Delivery available");
  offline = true;
  await app.press(refresh);
  await app.waitFor("id:settings-wecom-error");
  expect(app.enabled(toggle)).toBe(false);
  offline = false;
  state = { ...paired, factory_alerts: { ...available, revision: "current" } };
  await app.press(refresh);
  await app.waitFor("Delivery available");
  await app.press(toggle);
  await app.waitFor("text:/Check the private collector/");
  expect(app.enabled(toggle)).toBe(false);
  expect(posts()).toEqual([{ action: "enable_factory_alerts", factory_revision: "current" }]);
});

test("Private task outcomes use their own opt-in and can be revoked independently", async () => {
  const task = "id:settings-wecom-task-alerts-switch";
  let tasks = { ...available, revision: "tasks-only" };
  const { app, posts } = await openFactory(
    () => ({ body: { ...paired, factory_alerts: available, task_alerts: tasks } }),
    () => {
      tasks = { enabled: !tasks.enabled, revision: "tasks-next", reason: tasks.enabled ? "ready" : "full" };
      return { body: {} };
    },
  );
  await app.waitFor("Private Console task completions");
  expect(posts()).toEqual([]);
  await app.press(task);
  await app.waitFor("id:settings-wecom-task-recovery");
  expect(app.enabled(toggle)).toBe(true);
  await app.press(task);
  await app.waitFor("Delivery available");
  expect(posts()).toEqual([
    { action: "enable_task_alerts", task_revision: "tasks-only" },
    { action: "disable_task_alerts", task_revision: "tasks-next" },
  ]);
});

test("One private receipt does not subscribe to boards or Console tasks", async () => {
  const sample = "id:settings-wecom-board-sample-project-switch";
  const morph = "id:settings-wecom-board-mistermorph-switch";
  let phase = "test";
  let subscribed = false;
  const { app, calls } = await openConsole({
    location: "/e/default/settings/channels",
    api: {
      "GET /settings/console": { body: { config_revision: "rev-1", managed_runtimes: ["wecom"], config_values: {},
        field_states: { "wecom.bot_id": { configured: true }, "wecom.bot_secret": { configured: true } } } },
      "GET /settings/wecom": () => ({ body: { ...paired,
        delivery_check: { state: phase, revision: "verification-" + phase },
        factory_boards: [
          { ...available, repo: "example/mistermorph", label: "MisterMorph", revision: "mm" },
          { ...available, repo: "example/sample-project", label: "Sample Project", revision: subscribed ? "ex2" : "ex1", enabled: subscribed },
        ], task_alerts: { ...available, revision: "task-only" },
      } }),
      "POST /settings/wecom": (request) => {
        if (request.json.action === "check_private_delivery") phase = "confirm";
        if (request.json.action === "confirm_private_delivery") phase = "verified";
        if (request.json.action === "enable_board_alerts") subscribed = true;
        return { body: {} };
      },
    },
  });
  await app.waitFor("id:settings-channel-wecom");
  await app.press("id:settings-channel-wecom");
  await app.waitFor(sample);
  expect(app.enabled(sample)).toBe(false);
  expect(app.enabled(morph)).toBe(false);
  await app.press("id:settings-wecom-check-send");
  await app.waitFor("id:settings-wecom-check-code");
  await app.type("id:settings-wecom-check-code", "123456");
  await app.press("id:settings-wecom-check-confirm");
  await app.waitFor("Private delivery verified");
  expect(app.enabled(sample)).toBe(true);
  expect(app.enabled(morph)).toBe(true);
  await app.press(sample);
  await app.waitFor(sample);
  await app.press(sample);
  expect(calls.filter(c => c.method === "POST" && c.path === "/settings/wecom").map(c => c.json)).toEqual([
    { action: "check_private_delivery", factory_revision: "verification-test" },
    { action: "confirm_private_delivery", factory_revision: "verification-confirm", check_code: "123456" },
    { action: "enable_board_alerts", board_repo: "example/sample-project", factory_revision: "ex1" },
    { action: "disable_board_alerts", board_repo: "example/sample-project", factory_revision: "ex2" },
  ]);
});

test("An unsent check allows a fresh request; uncertain sends never auto-retry", async () => {
  let phase = "test";
  let revision = "a";
  const send = "id:settings-wecom-check-send";
  const { app, calls } = await openConsole({
    location: "/e/default/settings/channels",
    api: {
      "GET /settings/console": { body: { config_revision: "rev-1", managed_runtimes: ["wecom"], config_values: {},
        field_states: { "wecom.bot_id": { configured: true }, "wecom.bot_secret": { configured: true } } } },
      "GET /settings/wecom": () => ({ body: { ...paired, delivery_check: { state: phase, revision }, factory_boards: [] } }),
      "POST /settings/wecom": () => { phase = revision === "a" ? "awaiting" : "uncertain"; return { body: {} }; },
    },
  });
  await app.waitFor("id:settings-channel-wecom");
  await app.press("id:settings-channel-wecom");
  await app.waitFor(send);
  await app.press(send);
  await app.waitFor("Waiting for WeCom acknowledgment");
  revision = "b";
  phase = "test";
  await app.press(refresh);
  await app.waitFor(send);
  expect(app.enabled(send)).toBe(true);
  await app.press(send);
  await app.waitFor("Delivery uncertain. Check the chat before taking action.");
  await app.press(refresh);
  expect(app.shows(send)).toBe(false);
  expect(calls.filter(c => c.method === "POST" && c.path === "/settings/wecom").map(c => c.json)).toEqual([
    { action: "check_private_delivery", factory_revision: "a" },
    { action: "check_private_delivery", factory_revision: "b" },
  ]);
});

test("A source error explains recovery only for the affected board and allows revocation", async () => {
  const sample = "id:settings-wecom-board-sample-project-switch";
  const recovery = "id:settings-wecom-board-recovery-sample-project";
  let subscribed = true;
  const { app, calls } = await openConsole({
    location: "/e/default/settings/channels",
    api: {
      "GET /settings/console": { body: { config_revision: "rev-1", managed_runtimes: ["wecom"], config_values: {},
        field_states: { "wecom.bot_id": { configured: true }, "wecom.bot_secret": { configured: true } } } },
      "GET /settings/wecom": () => ({ body: { ...paired,
        delivery_check: { state: "verified", revision: "verified" },
        factory_boards: [
          { ...available, repo: "example/mistermorph", label: "MisterMorph", enabled: true },
          { ...available, repo: "example/sample-project", label: "Sample Project", revision: subscribed ? "ex1" : "ex2", enabled: subscribed, reason: subscribed ? "source" : "ready" },
        ],
      } }),
      "POST /settings/wecom": () => { subscribed = false; return { body: {} }; },
    },
  });
  await app.waitFor("id:settings-channel-wecom");
  await app.press("id:settings-channel-wecom");
  await app.waitFor(recovery);
  expect(app.texts().some(s => s.includes("compare the chat with Factory history"))).toBe(true);
  expect(app.shows("id:settings-wecom-board-recovery-mistermorph")).toBe(false);
  expect(app.enabled(sample)).toBe(true);
  await app.press(sample);
  await app.waitFor(sample);
  expect(app.shows(recovery)).toBe(false);
  expect(calls.filter(c => c.method === "POST" && c.path === "/settings/wecom").map(c => c.json)).toEqual([
    { action: "disable_board_alerts", board_repo: "example/sample-project", factory_revision: "ex1" },
  ]);
});
