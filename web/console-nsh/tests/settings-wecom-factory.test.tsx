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
  expect(app.texts().some((s) => s.includes("linhui0813-byte/mistermorph"))).toBe(true);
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
