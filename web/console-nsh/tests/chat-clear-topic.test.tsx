import type { App, StubResponse } from "nsh/test";
import { expect, test } from "nsh/test";
import { openConsole, type ApiHandler, type ApiRequest } from "./harness";

const CHAT = "/e/default/chat/studio";
const COMPOSER = "id:chat-composer-input";
const SEND = "id:chat-composer-send";
const EMPTY = "No tasks in this topic yet.";
const NOTIFICATIONS = "/notifications/ws";
const CLEAR_PATH = "/topics/studio/clear";
const CLEAR_ROUTE = `POST /proxy:${CLEAR_PATH}`;
const CLEAR_CONFLICT = "The conversation has changed. Review the latest messages and try again.";
const historyRead = (topicID: string) => `GET /tasks?limit=100&topic_id=${topicID}`;
const at = (minute: number) => new Date(Date.UTC(2026, 10, 20, 10, minute)).toISOString();

function turn(id: string, task: string, output: string, minute: number, extra: Record<string, unknown> = {}) {
  return { id, task, topic_id: "studio", status: "done", created_at: at(minute), finished_at: at(minute), llm_profile: "chosen", result: { final: { output } }, ...extra };
}

function runtime(topicID = "studio", title = "Studio") {
  let generation = 0;
  let savedProfile = "chosen";
  let refuse = false;
  let tasks = [
    turn("old-reply", "Previous question", "Previous reply", 1),
    turn("old-command", "/help", "Previous command output", 2),
  ].map((task) => ({ ...task, topic_id: topicID }));
  const sends: ApiRequest[] = [];
  const clears: ApiRequest[] = [];
  const advance = () => {
    tasks = [];
    generation += 1;
    return { body: { id: topicID, title, generation, last_llm_profile: savedProfile } };
  };
  const clear = (request: ApiRequest) => {
    if (refuse) return { status: 503, body: { error: "The journal is unavailable." } };
    const observed = request.json?.topic_generation;
    if (!Number.isSafeInteger(observed) || observed < 0) {
      return { status: 400, body: { error: "A conversation generation is required." } };
    }
    if (observed !== generation) return { status: 409, body: { error: CLEAR_CONFLICT } };
    return advance();
  };
  const api: Record<string, ApiHandler> = {
    "GET /commands": { body: { items: [
      { value: "/clear", title: "/clear" },
      { value: "/models reset", title: "/models reset" },
    ] } },
    "GET /proxy:/topics": { body: { items: [
      { id: topicID, title, created_at: at(0), updated_at: at(3) },
      { id: "elsewhere", title: "Elsewhere", created_at: at(0), updated_at: at(2) },
    ] } },
    "GET /proxy:/llm/profiles": { body: { items: [{ name: "chosen", model: "chosen-model" }, { name: "new-profile", model: "new-model" }] } },
    "GET /proxy:/tasks": (request) => request.uri?.includes(`topic_id=${topicID}`)
      ? { body: { items: [...tasks].reverse(), topic_generation: generation, last_llm_profile: savedProfile } }
      : { body: { items: [turn("elsewhere", "Other topic question", "Other topic reply", 1, { topic_id: "elsewhere" })], topic_generation: 0 } },
    [`POST /proxy:/topics/${topicID}/clear`]: (request) => {
      clears.push(request);
      return clear(request);
    },
    "POST /proxy:/tasks": (request) => {
      sends.push(request);
      const id = tasks.some((task) => task.id === "fresh") ? "fresh-peer" : "fresh";
      const fresh = turn(id, request.json.task, "Fresh reply", 4, {
        topic_id: topicID, topic_generation: generation, llm_profile: request.json.llm_profile,
      });
      tasks.push(fresh);
      return { body: fresh };
    },
    "GET /proxy:/tasks/fresh": () => ({ body: tasks.find((task) => task.id === "fresh") }),
    "GET /proxy:/tasks/fresh-peer": () => ({ body: tasks.find((task) => task.id === "fresh-peer") }),
  };
  return {
    api,
    sends,
    clears,
    clear,
    advance,
    generation: () => generation,
    setSavedProfile: (profile: string) => { savedProfile = profile; },
    refuse: () => { refuse = true; },
    add: (task: ReturnType<typeof turn>) => tasks.push(task),
  };
}

async function send(app: App, text: string) {
  await app.type(COMPOSER, text);
  await app.press(SEND);
}

async function selectProfile(app: App, profile: string, current = "chosen") {
  await app.press(`label:LLM profile: ${current}`);
  await app.press(`text:${profile}`);
  await app.waitFor(`label:LLM profile: ${profile}`);
}

function socketReady(app: App, target: string) {
  return app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.socket-open" && String(item.data).includes(target)));
}

function responseHeld(app: App, key: string) {
  return app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === key));
}

function socketFrame(app: App, target: string, frame: object) {
  return app.host.send("morph.fixture.socket-frame", { target, frame });
}

async function clearFrame(app: App, generation: number) {
  await socketFrame(app, NOTIFICATIONS, { type: "topic_cleared", topic_id: "studio", generation });
}

for (const [command, initiator] of [
  ["/clear", "desktop"], ["/clear", "tablet"], ["/reset", "desktop"], ["/CLEAR", "desktop"], ["/ReSeT@Morph", "tablet"],
] as const) {
  test(`${command} from the ${initiator} removes the shared transcript and keeps its topic`, async () => {
    const r = runtime();
    const { app: desktop } = await openConsole({ location: CHAT, api: r.api, runtime: "desktop", clearTopicSockets: true });
    const { app: tablet } = await openConsole({ location: CHAT, api: r.api, platform: "ios", width: 820, height: 1180, clearTopicSockets: true });
    const from = initiator === "desktop" ? desktop : tablet;
    const peer = from === desktop ? tablet : desktop;
    for (const app of [from, peer]) {
      await app.waitFor("Previous command output");
      await socketReady(app, NOTIFICATIONS);
    }
    await send(from, command);
    await from.waitFor(EMPTY);
    expect(r.clears.map((request) => request.json)).toEqual([{ topic_generation: 0 }]);
    await clearFrame(peer, r.generation());
    await peer.waitFor(EMPTY, { timeout: 2000 });
    for (const app of [from, peer]) {
      expect(app.count("id:chat-item-user")).toBe(0);
      expect(app.count("id:chat-item-agent")).toBe(0);
      expect(app.shows("Previous reply")).toBe(false);
      expect(app.shows("Previous command output")).toBe(false);
      expect(app.value(COMPOSER)).toBe("");
    }
    expect(r.sends.length).toBe(0);
    await send(from, "First new turn");
    await from.waitFor("Fresh reply");
    expect(r.sends[0].json.topic_id).toBe("studio");
    expect(r.sends[0].json.topic_generation).toBe(1);

    await desktop.host.send("morph.pop", { location: "/e/default/chat/elsewhere" });
    await desktop.waitFor("Other topic reply");
  });
}

test("a missed notification is reconciled on reconnect, and a re-open reads the cleared generation", async () => {
  const r = runtime();
  const { app: offline } = await openConsole({ location: CHAT, api: r.api, clearTopicSockets: true, clock: true });
  await offline.waitFor("Previous reply");
  await socketReady(offline, NOTIFICATIONS);
  await offline.host.send("morph.fixture.socket-disconnect", {});
  const { app: online } = await openConsole({ location: CHAT, api: r.api });
  await online.waitFor("Previous reply");
  await send(online, "/clear");
  await online.waitFor(EMPTY);
  expect(offline.shows("Previous reply")).toBe(true);

  // The socket reconnects and asks for the authoritative page. No clear frame is replayed.
  await offline.clock!.runFor(3100);
  await offline.waitFor(EMPTY);
  const { app: reopened } = await openConsole({ location: CHAT, api: r.api });
  await reopened.waitFor(EMPTY);
  await reopened.waitFor("label:LLM profile: chosen");
  expect(reopened.shows("Previous reply")).toBe(false);
});

test("a topic reopened after a missed clear hides its cached transcript until history retry succeeds", async () => {
  const r = runtime();
  const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
  let failHistory = false;
  const { app } = await openConsole({ location: CHAT, clearTopicSockets: true, clock: true, api: {
    ...r.api,
    "GET /proxy:/tasks": (request) => failHistory && request.uri === historyRead("studio").slice(4)
      ? { status: 503, body: { error: "Topic history unavailable" } }
      : history(request),
  } });
  await app.waitFor("Previous command output");
  await app.host.send("morph.pop", { location: "/e/default/chat/elsewhere" });
  await app.waitFor("Other topic reply");
  r.advance();
  r.add(turn("current", "Current question", "Current reply", 4, { topic_generation: 1 }));

  const assertNoOldTranscript = () => {
    for (const text of ["Previous question", "Previous reply", "/help", "Previous command output"]) {
      expect(app.shows(`text:${text}`)).toBe(false);
    }
  };
  failHistory = true;
  await app.host.send("morph.fixture.hold-response", historyRead("studio"));
  await app.host.send("morph.pop", { location: CHAT });
  await responseHeld(app, historyRead("studio"));
  assertNoOldTranscript();
  expect(app.shows("Current reply")).toBe(false);
  await app.host.send("morph.fixture.release-response", historyRead("studio"));
  await app.waitFor("id:chat-load-error");
  await app.waitFor("Topic history unavailable");
  assertNoOldTranscript();

  failHistory = false;
  await app.clock!.runFor(2100);
  await app.waitFor("Current reply");
  assertNoOldTranscript();
  expect(app.shows("id:chat-load-error")).toBe(false);
  await app.host.send("morph.pop", { location: "/e/default/chat/elsewhere" });
  await app.waitFor("Other topic reply");
});

test("late stream frames, polls and a command response cannot put older messages back", async () => {
  const r = runtime();
  const active = turn("running", "Running turn", "", 3, { status: "running", finished_at: undefined, result: undefined });
  r.add(active);
  const oldPoll = "GET /tasks/running";
  const oldCommand = "POST /tasks";
  const held = (key: string) => () => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === key);
  const { app, calls } = await openConsole({ location: CHAT, clearTopicSockets: true, api: {
    ...r.api,
    "GET /proxy:/tasks/running": { body: { ...active, result: { final: { output: "Late poll from old task" } } } },
    "POST /proxy:/tasks": (request) => request.json.task === "/help"
      ? { body: { id: "late-command", status: "done", topic_id: "studio", steer_target_task_id: "running" } }
      : (r.api["POST /proxy:/tasks"] as (r: ApiRequest) => StubResponse)(request),
  } });
  await socketReady(app, "task_id=running");
  await socketFrame(app, "task_id=running", { text: "Old partial reply" });
  await app.waitFor("Old partial reply");
  await app.host.send("morph.fixture.hold-response", oldPoll);
  await app.waitUntil(held(oldPoll), { timeout: 4000 });
  await app.host.send("morph.fixture.hold-response", oldCommand);
  await send(app, "/help");
  await app.waitUntil(held(oldCommand), { timeout: 4000 });
  const oldPage = `GET ${calls.find((call) => call.uri?.startsWith("/tasks?") && call.uri.endsWith("topic_id=studio"))?.uri}`;
  await app.host.send("morph.fixture.hold-response", oldPage);
  await app.waitUntil(held(oldPage), { timeout: 7000 });

  r.advance();
  await clearFrame(app, r.generation());
  await app.waitFor(EMPTY, { timeout: 2000 });
  await socketFrame(app, "task_id=running", { text: "Late stream from old task", done: true });
  for (const key of [oldPoll, oldCommand, oldPage]) await app.host.send("morph.fixture.release-response", key);

  await send(app, "New after late output");
  await app.waitFor("Fresh reply");
  expect(app.count("id:chat-item-user")).toBe(1);
  expect(app.count("id:chat-item-agent")).toBe(1);
  expect(app.shows("Late stream from old task")).toBe(false);
  expect(app.shows("Late poll from old task")).toBe(false);
  expect(calls.some((call) => call.uri === "/tasks/late-command")).toBe(false);
});

test("empty topics can be cleared, and the slash menu still offers both commands", async () => {
  const r = runtime();
  r.advance();
  const { app, calls } = await openConsole({ location: CHAT, api: r.api });
  await app.waitFor(EMPTY);
  await app.type(COMPOSER, "/cle");
  await app.waitFor("id:chat-composer-suggestions >> text:/clear");
  await app.press("id:chat-composer-suggestions >> text:/clear");
  await app.press(SEND);
  await app.waitUntil(() => r.generation() === 2 && app.value(COMPOSER) === "");
  expect(calls.find((request) => request.uri === CLEAR_PATH)?.json).toEqual({ topic_generation: 1 });
  await app.type(COMPOSER, "/mode");
  await app.waitFor("id:chat-composer-suggestions >> text:/models reset");
});

test("a refused clear keeps history and a draft without an error bubble", async () => {
  const r = runtime();
  r.refuse();
  const { app } = await openConsole({ location: CHAT, api: r.api });
  await app.waitFor("Previous command output");
  const messages = app.count("id:chat-item-agent");
  await send(app, "/clear");
  await app.waitFor("The journal is unavailable.");
  expect(app.count("id:chat-item-agent")).toBe(messages);
  expect(app.shows("Previous reply")).toBe(true);
  expect(app.value(COMPOSER)).toBe("/clear");
});

for (const command of ["/clear", "/reset"]) {
  test(`a delayed ${command} keeps the newer turn and waits for an explicit retry`, async () => {
    const r = runtime();
    const { app, calls } = await openConsole({ location: CHAT, clearTopicSockets: true, clock: true, api: {
      ...r.api,
      [CLEAR_ROUTE]: (request) => {
        if (r.generation() === 0) {
          // The peer cleared and added a turn after this request was sent, before admission.
          r.advance();
          r.add(turn("current", "A turn in the newer conversation", "Newer reply", 4, { topic_generation: 1 }));
        }
        return r.clear(request);
      },
    } });
    const requests = () => calls.filter((request) => request.method === "POST" && request.uri === CLEAR_PATH);
    await app.waitFor("Previous reply");
    const refresh = historyRead("studio");
    await app.host.send("morph.fixture.hold-response", refresh);
    await send(app, command);
    await app.waitFor(CLEAR_CONFLICT);
    await responseHeld(app, refresh);
    expect(requests()[0].json).toEqual({ topic_generation: 0 });
    expect(app.shows("Previous reply")).toBe(true);
    expect(app.value(COMPOSER)).toBe(command);
    await app.host.send("morph.fixture.release-response", refresh);
    await app.waitFor("A turn in the newer conversation");
    expect(app.shows("Previous reply")).toBe(false);
    expect(app.value(COMPOSER)).toBe(command);
    expect(requests()).toHaveLength(1);
    expect(r.generation()).toBe(1);

    await app.press(SEND);
    await app.waitFor(EMPTY);
    expect(requests().map((request) => request.json)).toEqual([{ topic_generation: 0 }, { topic_generation: 1 }]);
    expect(r.sends).toHaveLength(0);
  });
}

test("a clear before the composer knows the generation refreshes history and leaves the draft", async () => {
  const r = runtime();
  r.advance();
  r.add(turn("current", "Current question", "Current reply", 4, { topic_generation: 1 }));
  const { app } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, clock: true, api: r.api });
  const read = historyRead("studio");
  await app.host.send("morph.fixture.hold-response", read);
  await app.host.send("morph.pop", { location: CHAT });
  await responseHeld(app, read);

  await send(app, "/CLEAR");
  await app.waitFor("Could not clear this conversation.");
  expect(r.clears).toHaveLength(0);
  expect(app.value(COMPOSER)).toBe("/CLEAR");
  await app.host.send("morph.fixture.release-response", read);
  await app.waitFor("Current reply");
  expect(r.clears).toHaveLength(0);
  expect(app.value(COMPOSER)).toBe("/CLEAR");

  await app.press(SEND);
  await app.waitFor(EMPTY);
  expect(r.clears.map((request) => request.json)).toEqual([{ topic_generation: 1 }]);
  expect(r.sends).toHaveLength(0);
});

test("/clear in the new-topic draft leaves it a draft", async () => {
  const r = runtime();
  const { app, calls } = await openConsole({ location: "/e/default/chat", api: {
    ...r.api,
    "GET /proxy:/topics": { body: { items: [] } },
  } });
  await app.waitFor("Write something here to start a new chat.");
  await send(app, "/clear");
  await app.waitFor("Open an existing topic to use /clear.");
  expect(calls.some((request) => request.method === "POST" && request.uri?.startsWith("/topics"))).toBe(false);
  expect(r.sends.length).toBe(0);
  expect(app.count("id:chat-item-user")).toBe(0);
});

test("a first send without a generation does not authorize a clear at zero", async () => {
  const r = runtime();
  const first = turn("legacy-first", "Start a topic", "First reply", 4);
  const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
  let created = false;
  const { app } = await openConsole({ location: "/e/default/chat", clearTopicSockets: true, clock: true, api: {
    ...r.api,
    "GET /proxy:/topics": () => created ? (r.api["GET /proxy:/topics"] as StubResponse) : { body: { items: [] } },
    "POST /proxy:/tasks": () => {
      created = true;
      return { body: first };
    },
    "GET /proxy:/tasks/legacy-first": { body: first },
    "GET /proxy:/tasks": (request) => request.uri === historyRead("studio").slice(4) && r.generation() === 0
      ? { body: { items: [first] } }
      : history(request),
  } });
  await app.waitFor("Write something here to start a new chat.");
  await send(app, first.task);
  await app.waitFor("First reply");

  r.advance();
  r.add(turn("current", "A later question", "A later reply", 5, { topic_generation: 1 }));
  await send(app, "/reset");
  await app.waitFor("A later reply");
  expect(r.clears).toHaveLength(0);
  expect(app.value(COMPOSER)).toBe("/reset");
  await app.press(SEND);
  await app.waitFor(EMPTY);
  expect(r.clears.map((request) => request.json)).toEqual([{ topic_generation: 1 }]);
});

test("a peer can clear the new topic before the first send returns", async () => {
  const r = runtime();
  const old = turn("first-send", "First draft", "Cleared first reply", 4, { topic_generation: 0 });
  let created = false;
  const { app, calls } = await openConsole({ location: "/e/default/chat", clearTopicSockets: true, api: {
    ...r.api,
    "GET /proxy:/topics": () => created ? (r.api["GET /proxy:/topics"] as StubResponse) : { body: { items: [] } },
    "POST /proxy:/tasks": (request) => {
      if (request.json.task !== old.task) return (r.api["POST /proxy:/tasks"] as (r: ApiRequest) => StubResponse)(request);
      created = true;
      return { body: old };
    },
    "GET /proxy:/tasks/first-send": { body: old },
  } });
  await app.waitFor("Write something here to start a new chat.");
  await socketReady(app, NOTIFICATIONS);
  await app.host.send("morph.fixture.hold-response", "POST /tasks");
  await send(app, old.task);
  await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === "POST /tasks"));
  r.advance();
  await clearFrame(app, r.generation());
  await app.host.send("morph.fixture.release-response", "POST /tasks");
  await app.waitFor(EMPTY);
  expect(app.shows(old.task)).toBe(false);
  expect(app.shows("Cleared first reply")).toBe(false);
  expect(calls.some((call) => call.uri === "/tasks/first-send")).toBe(false);
  expect(app.host.posts().some((item) => item.name === "morph.fixture.socket-open" && String(item.data).includes("task_id=first-send"))).toBe(false);
  await send(app, "New after the peer clear");
  await app.waitFor("Fresh reply");
  expect(r.sends[0].json.topic_id).toBe("studio");
  expect(r.sends[0].json.topic_generation).toBe(1);
});

for (const firstSend of [false, true]) {
  for (const delayedEvent of [false, true]) {
    test(`a held ${firstSend ? "first" : "existing-topic"} send checks the server with a ${delayedEvent ? "delayed" : "missing"} clear event`, async () => {
      const r = runtime();
      const old = turn("held-send", "Held turn", "Archived hold reply", 4, { topic_generation: 0 });
      let created = !firstSend;
      const { app, calls } = await openConsole({ location: firstSend ? "/e/default/chat" : CHAT, clearTopicSockets: true, api: {
        ...r.api,
        "GET /proxy:/topics": () => created ? (r.api["GET /proxy:/topics"] as StubResponse) : { body: { items: [] } },
        "POST /proxy:/tasks": (request) => {
          if (request.json.task !== old.task) return (r.api["POST /proxy:/tasks"] as (r: ApiRequest) => StubResponse)(request);
          created = true;
          return { body: old };
        },
        "GET /proxy:/tasks/held-send": { body: old },
      } });
      await app.waitFor(firstSend ? "Write something here to start a new chat." : "Previous reply");
      await socketReady(app, NOTIFICATIONS);
      await app.host.send("morph.fixture.hold-response", "POST /tasks");
      await send(app, old.task);
      await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === "POST /tasks"));
      r.advance();
      await app.host.send("morph.fixture.release-response", "POST /tasks");
      // A periodic refresh would take five seconds.
      await app.waitFor(EMPTY, { timeout: 2000 });
      if (delayedEvent) await clearFrame(app, r.generation());
      expect(app.shows(old.task)).toBe(false);
      expect(app.shows("Archived hold reply")).toBe(false);
      expect(calls.some((call) => call.uri === "/tasks/held-send")).toBe(false);
      expect(app.host.posts().some((item) => item.name === "morph.fixture.socket-open" && String(item.data).includes("task_id=held-send"))).toBe(false);
      await send(app, "New after the held send");
      await app.waitFor("Fresh reply");
      expect(r.sends[0].json.topic_id).toBe("studio");
      expect(r.sends[0].json.topic_generation).toBe(1);
    });
  }
}

for (const transport of ["poll", "stream"]) {
  test(`a task ${transport} rejects archived output without a clear notification`, async () => {
    const r = runtime();
    const active = turn("active", "Running turn", "", 3, { status: "running", finished_at: undefined, result: undefined });
    r.add(active);
    const { app, calls } = await openConsole({ location: CHAT, clearTopicSockets: true, clock: true, api: {
      ...r.api,
      "GET /proxy:/tasks/active": () => ({ body: r.generation() === 0 ? active : {
        ...turn("active", active.task, "Archived poll reply", 4),
        current_topic_generation: r.generation(),
      } }),
    } });
    await socketReady(app, "task_id=active");
    await app.waitFor("Running turn");
    r.advance();
    if (transport === "stream") {
      await socketFrame(app, "task_id=active", {
        topic_id: "studio", current_topic_generation: 1, done: true, text: "Archived stream reply",
      });
    } else {
      await app.clock!.runFor(2200);
      expect(calls.some((call) => call.uri === "/tasks/active")).toBe(true);
    }
    await app.waitFor(EMPTY, { timeout: 2000 });
    expect(app.shows("Archived poll reply")).toBe(false);
    expect(app.shows("Archived stream reply")).toBe(false);
  });
}

test("a poll buffered before a missed clear checks fresh history before showing its reply", async () => {
  const r = runtime();
  const active = turn("active", "Running turn", "", 3, { status: "running", finished_at: undefined, result: undefined });
  r.add(active);
  const poll = "GET /tasks/active";
  const { app, calls } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, api: {
    ...r.api,
    "GET /proxy:/tasks/active": () => ({ body: {
      ...turn("active", active.task, "Archived buffered poll", 4),
      topic_generation: 0, current_topic_generation: 0,
    } }),
  } });
  await app.host.send("morph.fixture.hold-response", poll);
  await app.host.send("morph.pop", { location: CHAT });
  await responseHeld(app, poll);
  r.advance();

  const verification = "GET /tasks?limit=1&topic_id=studio";
  await app.host.send("morph.fixture.hold-response", verification);
  // Keep the normal post-poll refresh from hiding a reply the poll rendered prematurely.
  await app.host.send("morph.fixture.hold-response", historyRead("studio"));
  await app.host.send("morph.fixture.release-response", poll);
  await app.waitUntil(() => app.shows("Archived buffered poll") ||
    app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === verification));
  expect(app.shows("Archived buffered poll")).toBe(false);
  expect(calls.some((call) => call.uri === verification.slice(4))).toBe(true);
  await app.host.send("morph.fixture.release-response", verification);
  await app.waitFor(EMPTY);
  await app.host.send("morph.fixture.release-response", historyRead("studio"));
  expect(app.shows("Archived buffered poll")).toBe(false);
  await send(app, "First turn after the missed clear");
  await app.waitFor("Fresh reply");
  expect(r.sends[0].json).toMatchObject({ topic_id: "studio", topic_generation: 1, llm_profile: "chosen" });
});

test("a buffered stream stamped before a missed clear checks fresh history before showing its reply", async () => {
  const r = runtime();
  r.add(turn("active", "Running turn", "", 3, { status: "running", finished_at: undefined, result: undefined }));
  const { app } = await openConsole({ location: CHAT, clearTopicSockets: true, api: r.api });
  const target = "task_id=active";
  await socketReady(app, target);
  r.advance();
  await socketFrame(app, target, {
    topic_id: "studio", topic_generation: 0, current_topic_generation: 0, done: true, text: "Archived buffered stream",
  });
  await app.waitUntil(() => app.shows("Archived buffered stream") || app.shows(EMPTY));
  expect(app.shows("Archived buffered stream")).toBe(false);
  expect(app.shows(EMPTY)).toBe(true);
});

test("buffered stream frames are verified in order and a newer batch cannot borrow an older read", async () => {
  const r = runtime();
  const active = turn("active", "Running turn", "", 3, { status: "running", finished_at: undefined, result: undefined });
  r.add(active);
  const { app, calls } = await openConsole({ location: CHAT, clearTopicSockets: true, clock: true, api: {
    ...r.api,
    "GET /proxy:/tasks/active": () => ({ body: active }),
  } });
  const target = "task_id=active";
  await socketReady(app, target);
  const verification = "GET /tasks?limit=1&topic_id=studio";
  const stamped = { topic_id: "studio", topic_generation: 0, current_topic_generation: 0 };
  await app.host.send("morph.fixture.hold-response", verification);
  await socketFrame(app, target, { ...stamped, text: "Live partial reply" });
  await socketFrame(app, target, { ...stamped, text: "Live current reply" });
  await app.clock!.runFor(200);
  await responseHeld(app, verification);
  expect(app.shows("Live partial reply")).toBe(false);
  expect(app.shows("Live current reply")).toBe(false);
  await app.host.send("morph.fixture.release-response", verification);
  await app.waitFor("Live current reply");
  expect(app.shows("Live partial reply")).toBe(false);
  expect(calls.filter((call) => call.uri === verification.slice(4))).toHaveLength(1);

  // Leave a successful read on the wire while the next frames arrive.
  await app.host.send("morph.fixture.hold-response", verification);
  await socketFrame(app, target, { ...stamped, text: "Live current reply" });
  await app.clock!.runFor(200);
  await app.waitUntil(() => app.host.posts().filter((item) =>
    item.name === "morph.fixture.response-held" && item.data === verification).length === 2);

  // The clear was missed and both frames were stamped before it.
  r.advance();
  await socketFrame(app, target, { ...stamped, text: "Archived buffered partial" });
  await socketFrame(app, target, { ...stamped, done: true, text: "Archived buffered done" });
  await app.host.send("morph.fixture.release-response", verification);
  await app.clock!.runFor(200);
  await app.waitUntil(() => calls.filter((call) => call.uri === verification.slice(4)).length === 3);
  expect(app.shows("Archived buffered partial")).toBe(false);
  expect(app.shows("Archived buffered done")).toBe(false);
  await app.waitFor(EMPTY);
  expect(app.shows("Archived buffered partial")).toBe(false);
  expect(app.shows("Archived buffered done")).toBe(false);
});

for (const reconnect of [false, true]) {
  test(`an open peer sends with the saved ${reconnect ? "Default after reconnect" : "profile after a clear event"}`, async () => {
    const r = runtime();
    const { app } = await openConsole({ location: CHAT, api: r.api, clearTopicSockets: true, clock: true });
    await app.waitFor("label:LLM profile: chosen");
    await socketReady(app, NOTIFICATIONS);
    if (reconnect) await app.host.send("morph.fixture.socket-disconnect", {});
    r.setSavedProfile(reconnect ? "default" : "new-profile");
    r.advance();
    if (reconnect) await app.clock!.runFor(3100);
    else await clearFrame(app, r.generation());
    await app.waitFor(EMPTY);
    await send(app, "Use the restored profile");
    await app.waitFor("Fresh reply");
    expect(r.sends[0].json.topic_generation).toBe(1);
    expect(r.sends[0].json.llm_profile).toBe(reconnect ? "default" : "new-profile");
  });
}

for (const profile of ["new-profile", "Default"]) {
  test(`the window that clears keeps its explicit ${profile} while its peer sends with the saved profile`, async () => {
    const r = runtime();
    const { app: desktop } = await openConsole({ location: CHAT, api: r.api, runtime: "desktop", clearTopicSockets: true, clock: true });
    const { app: tablet } = await openConsole({ location: CHAT, api: r.api, platform: "ios", width: 820, height: 1180, clearTopicSockets: true, clock: true });
    const from = profile === "Default" ? tablet : desktop;
    const peer = from === tablet ? desktop : tablet;
    for (const app of [from, peer]) {
      await app.waitFor("Previous reply");
      await app.waitFor("label:LLM profile: chosen");
      await socketReady(app, NOTIFICATIONS);
    }
    await selectProfile(from, profile);
    await send(from, "/clear");
    await from.waitFor(EMPTY);
    await clearFrame(peer, r.generation());
    await peer.waitFor(EMPTY);

    await send(from, "Send from the window that cleared");
    await from.waitFor("Fresh reply");
    await send(peer, "Send from the peer window");
    await peer.waitFor("Fresh reply");
    expect(r.sends.length).toBe(2);
    expect(r.sends[0].json.topic_generation).toBe(1);
    expect(r.sends[0].json.llm_profile).toBe(profile === "Default" ? "default" : profile);
    expect(r.sends[1].json.topic_generation).toBe(1);
    expect(r.sends[1].json.llm_profile).toBe("chosen");
  });
}

for (const manual of ["", "new-profile", "Default"]) {
  test(`reselecting an empty cleared topic posts the ${manual || "saved profile"}`, async () => {
    const r = runtime();
    const { app, calls } = await openConsole({ location: CHAT, api: r.api });
    await app.waitFor("Previous reply");
    await app.waitFor("label:LLM profile: chosen");
    if (manual) await selectProfile(app, manual);
    await send(app, "/clear");
    await app.waitFor(EMPTY);

    const reads = () => calls.filter((call) => call.uri === historyRead("studio").slice(4)).length;
    const before = reads();
    await app.press("id:chat-topic-studio");
    await app.waitUntil(() => reads() > before);
    await app.waitFor(EMPTY);
    await send(app, "First turn after selecting the cleared topic again");
    await app.waitFor("Fresh reply");
    expect(r.sends).toHaveLength(1);
    expect(r.sends[0].json).toMatchObject({
      topic_id: "studio", topic_generation: 1, llm_profile: manual === "Default" ? "default" : manual || "chosen",
    });
  });
}

test("a peer keeps its local choice when a late send response reveals the clear", async () => {
  const r = runtime();
  const old = turn("old-send", "Sent before clear", "Archived reply", 4, { topic_generation: 0 });
  const { app, calls } = await openConsole({ location: CHAT, clearTopicSockets: true, api: {
    ...r.api,
    "POST /proxy:/tasks": (request) => {
      if (request.json.task !== old.task) return (r.api["POST /proxy:/tasks"] as (r: ApiRequest) => StubResponse)(request);
      r.sends.push(request);
      return { body: old };
    },
  } });
  await app.waitFor("Previous reply");
  await app.waitFor("label:LLM profile: chosen");
  await selectProfile(app, "new-profile");
  await app.host.send("morph.fixture.hold-response", "POST /tasks");
  await send(app, old.task);
  await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === "POST /tasks"));
  r.advance();
  await app.host.send("morph.fixture.release-response", "POST /tasks");
  await app.waitFor(EMPTY, { timeout: 2000 });
  await send(app, "Send after the late response");
  await app.waitFor("Fresh reply");
  expect(calls.some((call) => call.uri === "/tasks/old-send")).toBe(false);
  expect(app.shows("Archived reply")).toBe(false);
  expect(r.sends.map((request) => request.json.llm_profile)).toEqual(["new-profile", "new-profile"]);
  expect(r.sends[1].json.topic_generation).toBe(1);
});

for (const modelTurn of [false, true]) {
  test(`reopening with /help ${modelTurn ? "keeps an explicit Default model turn" : "restores the saved profile"}`, async () => {
    const r = runtime();
    r.advance();
    if (modelTurn) r.add(turn("default", "/update", "Guide updated", 4, { llm_profile: undefined }));
    r.add(turn("help", "/help", "Help output", 5, { llm_profile: undefined }));
    const { app } = await openConsole({ location: CHAT, api: r.api });
    await app.waitFor("Help output");
    if (!modelTurn) {
      await app.waitFor("label:LLM profile: chosen");
    } else {
      await app.waitFor("Guide updated");
      await send(app, "Use the default model");
      await app.waitFor("Fresh reply");
      expect(r.sends[0].json.llm_profile).toBe(undefined);
    }
  });
}

test("a peer that reopens a cleared Solo topic with a thread card sends with the saved profile", async () => {
  const topicID = "_solo";
  const location = `/e/default/chat/${topicID}`;
  const r = runtime(topicID, "Solo");
  const { app: desktop } = await openConsole({ location, api: r.api, runtime: "desktop" });
  await desktop.waitFor("Previous reply");
  await send(desktop, "/clear");
  await desktop.waitFor(EMPTY);
  r.add(turn("solothread_work", "", "Work thread started", 3, {
    topic_id: topicID,
    topic_generation: r.generation(),
    llm_profile: undefined,
    result: { solo_thread: { kind: "card", topic_id: "thread-1", task_id: "work", title: "Build report", state: "done" } },
  }));

  const { app: peer } = await openConsole({ location, api: r.api, runtime: "desktop" });
  await peer.waitFor("id:chat-solo-thread.card.done");
  await send(peer, "Start a fresh Solo turn");
  await peer.waitFor("Fresh reply");
  expect(r.sends).toHaveLength(1);
  expect(r.sends[0].json.topic_id).toBe(topicID);
  expect(r.sends[0].json.topic_generation).toBe(1);
  expect(r.sends[0].json.llm_profile).toBe("chosen");
});

for (const failure of [false, true]) {
  test(`a peer holds the first send while its model catalog ${failure ? "fails and is retried" : "is loading"}`, async () => {
    const r = runtime();
    r.advance();
    const catalog = r.api["GET /proxy:/llm/profiles"] as StubResponse;
    let catalogRequests = 0;
    const { app } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, api: {
      ...r.api,
      "GET /proxy:/llm/profiles": () => ++catalogRequests === 1 && failure
        ? { status: 503, body: { error: "Model catalog unavailable" } }
        : catalog,
    } });
    await app.host.send("morph.fixture.hold-response", "GET /llm/profiles");
    await app.host.send("morph.pop", { location: CHAT });
    await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === "GET /llm/profiles"));
    await app.waitFor(EMPTY);
    expect(catalogRequests).toBe(1);
    await send(app, "Use the saved model");
    await app.wait(100);
    expect(r.sends).toHaveLength(0);
    expect(app.value(COMPOSER)).toBe("Use the saved model");
    await app.host.send("morph.fixture.release-response", "GET /llm/profiles");
    if (failure) {
      await app.waitFor("Model catalog unavailable");
      expect(r.sends).toHaveLength(0);
      expect(app.value(COMPOSER)).toBe("Use the saved model");
      await app.press(SEND);
    }
    await app.waitFor("Fresh reply");
    expect(catalogRequests).toBe(failure ? 2 : 1);
    expect(r.sends).toHaveLength(1);
    expect(r.sends[0].json).toMatchObject({ task: "Use the saved model", topic_id: "studio", topic_generation: 1, llm_profile: "chosen" });
  });
}

for (const failure of [false, true]) {
  test(`reopened Solo waits for authoritative history that ${failure ? "fails and is retried" : "is held"} and its catalog`, async () => {
    const r = runtime("_solo", "Solo");
    r.advance();
    const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
    let historyRequests = 0;
    const { app } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, api: {
      ...r.api,
      "GET /proxy:/tasks": (request) => request.uri === historyRead("_solo").slice(4) && ++historyRequests === 1 && failure
        ? { status: 503, body: { error: "Topic history unavailable" } }
        : history(request),
    } });
    await app.host.send("morph.fixture.hold-response", historyRead("_solo"));
    await app.host.send("morph.fixture.hold-response", "GET /llm/profiles");
    await app.host.send("morph.pop", { location: "/e/default/chat/_solo" });
    await responseHeld(app, historyRead("_solo"));
    await responseHeld(app, "GET /llm/profiles");

    await send(app, "First Solo message after reopening");
    await app.wait(100);
    expect(r.sends).toHaveLength(0);
    expect(app.value(COMPOSER)).toBe("First Solo message after reopening");
    expect(historyRequests).toBe(1);
    await app.host.send("morph.fixture.release-response", historyRead("_solo"));
    if (failure) {
      await app.waitFor("Topic history unavailable");
      expect(r.sends).toHaveLength(0);
      expect(app.value(COMPOSER)).toBe("First Solo message after reopening");
      await app.press(SEND);
      await app.waitUntil(() => historyRequests === 2);
    } else {
      await app.waitFor(EMPTY);
    }
    expect(r.sends).toHaveLength(0);
    await app.host.send("morph.fixture.release-response", "GET /llm/profiles");
    await app.waitFor("Fresh reply");
    expect(r.sends).toHaveLength(1);
    expect(r.sends[0].json).toMatchObject({
      task: "First Solo message after reopening", topic_id: "_solo", topic_generation: 1, llm_profile: "chosen",
    });
    expect(app.shows("Previous reply")).toBe(false);
  });
}

test("the first Solo send uses the authoritative profile even when the latest model turn is on an older page", async () => {
  const r = runtime("_solo", "Solo");
  r.advance();
  r.add(turn("solothread_work", "Newer thread card", "Work card", 3, { topic_id: "_solo", topic_generation: 1 }));
  const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
  const { app } = await openConsole({ location: "/e/default/chat/_solo", api: {
    ...r.api,
    "GET /proxy:/tasks": (request) => {
      const page = history(request);
      return request.uri?.includes("topic_id=_solo")
        ? { ...page, body: { ...(page.body as object), next_cursor: "older-model-turn", current_llm_profile: "new-profile" } }
        : page;
    },
  } });
  await app.waitFor("Newer thread card");
  await send(app, "Use the model from older history");
  await app.waitFor("Fresh reply");
  expect(r.sends[0].json).toMatchObject({ topic_id: "_solo", topic_generation: 1, llm_profile: "new-profile" });
});

test("legacy Solo history preserves the last model after a rejected steer", async () => {
  const r = runtime("_solo", "Solo");
  r.advance();
  r.add(turn("latest-model", "Model turn", "Model reply", 1, {
    topic_id: "_solo", topic_generation: 1, llm_profile: "new-profile",
  }));
  r.add(turn("rejected-steer", "Unaccepted follow-up", "The running task could not take this follow-up", 2, {
    topic_id: "_solo", topic_generation: 1, llm_profile: undefined,
    result: { final: { output: "The running task could not take this follow-up" }, steer_reply_status: "not_queued" },
  }));
  const { app } = await openConsole({ location: "/e/default/chat/_solo", api: r.api });
  await app.waitFor("The running task could not take this follow-up");
  await send(app, "Use the last real model");
  await app.waitFor("Fresh reply");
  expect(r.sends[0].json).toMatchObject({ topic_id: "_solo", topic_generation: 1, llm_profile: "new-profile" });
});

for (const items of [[], [{ name: "new-profile", model: "new-model" }]]) {
  test(`a cleared peer sends with Default when its saved profile is missing ${items.length ? "from a named catalog" : "from a Default-only catalog"}`, async () => {
    const r = runtime();
    r.advance();
    const { app } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, api: {
      ...r.api,
      "GET /proxy:/llm/profiles": { body: { items } },
    } });
    const catalog = "GET /llm/profiles";
    await app.host.send("morph.fixture.hold-response", catalog);
    await app.host.send("morph.pop", { location: CHAT });
    await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === catalog));
    await app.waitFor(EMPTY);

    await send(app, "Use Default for the missing profile");
    await app.wait(100);
    expect(r.sends).toHaveLength(0);
    await app.host.send("morph.fixture.release-response", catalog);
    await app.waitFor("Fresh reply");
    expect(r.sends).toHaveLength(1);
    expect(r.sends[0].json).toMatchObject({ task: "Use Default for the missing profile", topic_id: "studio", topic_generation: 1 });
    expect(r.sends[0].json.llm_profile).toBe("default");
  });
}

test("an empty saved selection leaves the task profile unspecified", async () => {
  const r = runtime();
  r.setSavedProfile("");
  r.advance();
  const { app } = await openConsole({ location: CHAT, api: r.api });
  await app.waitFor(EMPTY);
  await send(app, "Inherit the runtime selection");
  await app.waitFor("Fresh reply");
  expect(r.sends[0].json.llm_profile).toBe(undefined);
});

test("/models reset sends while profile resolution is pending and a late catalog cannot restore the saved profile", async () => {
  const r = runtime();
  r.advance();
  const { app } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, api: r.api });
  const catalog = "GET /llm/profiles";
  await app.host.send("morph.fixture.hold-response", catalog);
  await app.host.send("morph.pop", { location: CHAT });
  await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === catalog));
  await app.waitFor(EMPTY);

  await send(app, "/models reset");
  await app.waitFor("Fresh reply");
  expect(r.sends).toHaveLength(1);
  expect(r.sends[0].json).toMatchObject({ task: "/models reset", topic_id: "studio", topic_generation: 1 });
  expect(r.sends[0].json.llm_profile).toBe(undefined);

  await app.host.send("morph.fixture.release-response", catalog);
  await app.waitFor("label:LLM profile: Default");
  await send(app, "Use Default after reset");
  await app.waitUntil(() => r.sends.length === 2);
  expect(r.sends[1].json).toMatchObject({ task: "Use Default after reset", topic_id: "studio", topic_generation: 1, llm_profile: "default" });
});

for (const failed of [false, true]) {
  test(`the first message after /clear uses ${failed ? "the named profile after a failed reset" : "Default after a confirmed reset"}`, async () => {
    const r = runtime();
    const submit = r.api["POST /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
    const output = failed ? "error: Default model unavailable" : "LLM profile selection reset.\nCurrent LLM selection: auto";
    const { app } = await openConsole({ location: CHAT, api: {
      ...r.api,
      "POST /proxy:/tasks": (request) => {
        if (request.json.task !== "/models reset") return submit(request);
        r.sends.push(request);
        const reset = turn("reset", request.json.task, output, 3, { topic_generation: 0, llm_profile: undefined });
        r.add(reset);
        if (!failed) r.setSavedProfile("default");
        return { body: { ...reset, model_profile_reset: !failed } };
      },
      "GET /proxy:/tasks/reset": { body: turn("reset", "/models reset", output, 3, { topic_generation: 0, llm_profile: undefined }) },
    } });
    await app.waitFor("label:LLM profile: chosen");
    await send(app, "/models reset");
    await app.waitFor(`text:${output.replace("\n", " ")}`);
    await app.waitFor(`label:LLM profile: ${failed ? "chosen" : "Default"}`);
    expect(r.sends).toHaveLength(1);
    await send(app, "/clear");
    await app.waitFor(EMPTY);
    await send(app, "First message after reset and clear");
    await app.waitFor("Fresh reply");
    expect(r.sends).toHaveLength(2);
    expect(r.sends[1].json).toMatchObject({ task: "First message after reset and clear", topic_id: "studio", topic_generation: 1 });
    expect(r.sends[1].json.llm_profile).toBe(failed ? "chosen" : "default");
  });
}

function runtimeWithModelSet() {
  const r = runtime();
  r.setSavedProfile("default");
  const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
  const submit = r.api["POST /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
  r.api["GET /proxy:/tasks"] = (request) => {
    const page = history(request);
    const body = page.body as { last_llm_profile?: string };
    return { ...page, body: { ...body, current_llm_profile: body.last_llm_profile } };
  };
  r.api["GET /proxy:/llm/profiles"] = { body: { items: [
    { name: "Named", model: "named-model" }, { name: "new-profile", model: "new-model" },
  ] } };
  let setResult: ReturnType<typeof turn> | undefined;
  r.api["GET /proxy:/tasks/set"] = () => ({ body: setResult });
  r.api["POST /proxy:/tasks"] = (request) => {
    const command = String(request.json.task);
    if (!/^\/models(?:@\S*)?\s+set\s/i.test(command)) return submit(request);
    const succeeded = command.endsWith(" Named");
    const output = succeeded ? "Named selection confirmed" : "error: unknown profile";
    const result = turn("set", command, output, 3, {
      topic_generation: r.generation(), llm_profile: succeeded ? "Named" : undefined,
    });
    r.sends.push(request);
    r.add(result);
    setResult = result;
    if (succeeded) r.setSavedProfile("Named");
    return { body: { ...result, model_profile_set: succeeded ? "Named" : undefined } };
  };
  return r;
}

for (const afterClear of [false, true]) {
  test(`a confirmed /models set supersedes reset ${afterClear ? "after clear and reopen" : "in the open composer"}`, async () => {
    const r = runtimeWithModelSet();
    const { app } = await openConsole({ location: CHAT, api: r.api });
    await app.waitFor("label:LLM profile: Default");
    if (!afterClear) await selectProfile(app, "new-profile", "Default");
    await send(app, "/MoDeLs@Console SET Named");
    await app.waitFor("Named selection confirmed");
    expect(r.sends[0].json).toMatchObject({ topic_id: "studio", topic_generation: 0 });
    let sender = app;
    if (afterClear) {
      await send(app, "/clear");
      await app.waitFor(EMPTY);
      sender = (await openConsole({ location: CHAT, api: r.api })).app;
      await sender.waitFor(EMPTY);
    }
    await send(sender, "Use the confirmed named profile");
    await sender.waitFor("Fresh reply");
    expect(r.sends[1].json).toMatchObject({
      topic_id: "studio", topic_generation: afterClear ? 1 : 0, llm_profile: "Named",
    });
  });
}

test("a manual pick made before /models set is confirmed wins over the late confirmation", async () => {
  const r = runtimeWithModelSet();
  const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
  const read = historyRead("studio");
  let refused = false;
  const { app } = await openConsole({ location: CHAT, clearTopicSockets: true, api: {
    ...r.api,
    "GET /proxy:/tasks": (request) => {
      if (r.sends.length === 1 && request.uri === read.slice(4)) {
        if (!refused) {
          refused = true;
          return { status: 503, body: { error: "Topic history unavailable" } };
        }
        const page = history(request);
        return { ...page, body: { ...(page.body as object), current_llm_profile: "default" } };
      }
      return history(request);
    },
  } });
  await app.waitFor("label:LLM profile: Default");
  await send(app, "/models set Named");
  await app.waitFor("Named selection confirmed");
  expect(refused).toBe(true);
  await selectProfile(app, "new-profile", "Default");

  await app.host.send("morph.fixture.hold-response", read);
  await send(app, "Keep the newer manual choice");
  await responseHeld(app, read);
  expect(r.sends).toHaveLength(1);
  await app.host.send("morph.fixture.release-response", read);
  await app.waitFor("Fresh reply");
  expect(r.sends[1].json).toMatchObject({ topic_id: "studio", topic_generation: 0, llm_profile: "new-profile" });
});

test("a failed /models set leaves Default selected", async () => {
  const r = runtimeWithModelSet();
  const { app } = await openConsole({ location: CHAT, api: r.api });
  await app.waitFor("label:LLM profile: Default");
  await send(app, "/models set Missing");
  await app.waitFor("text:error: unknown profile");
  await send(app, "Keep the previous selection");
  await app.waitFor("Fresh reply");
  expect(r.sends[1].json).toMatchObject({ topic_id: "studio", topic_generation: 0, llm_profile: "default" });
});

for (const notified of [true, false]) {
  test(`a held /models set stays archived ${notified ? "after a clear notification" : "when that notification is missed"}`, async () => {
    const r = runtimeWithModelSet();
    const { app } = await openConsole({ location: CHAT, api: r.api, clearTopicSockets: true });
    await app.waitFor("label:LLM profile: Default");
    await socketReady(app, NOTIFICATIONS);
    const post = "POST /tasks";
    await app.host.send("morph.fixture.hold-response", post);
    await send(app, "/models set Named");
    await responseHeld(app, post);
    r.setSavedProfile("new-profile");
    r.advance();
    if (notified) {
      await clearFrame(app, r.generation());
      await app.waitFor(EMPTY);
    }
    await app.host.send("morph.fixture.release-response", post);
    await app.waitFor(EMPTY);
    await app.waitFor("label:LLM profile: new-profile");
    expect(app.shows("Named selection confirmed")).toBe(false);
    await send(app, "Use the newer generation's profile");
    await app.waitFor("Fresh reply");
    expect(r.sends[1].json).toMatchObject({ topic_id: "studio", topic_generation: 1, llm_profile: "new-profile" });
  });
}

test("/models reset can run before initial Solo history and a late read cannot undo it", async () => {
  const r = runtime("_solo", "Solo");
  r.advance();
  const { app } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, api: r.api });
  await app.host.send("morph.fixture.hold-response", historyRead("_solo"));
  await app.host.send("morph.fixture.hold-response", "GET /llm/profiles");
  await app.host.send("morph.pop", { location: "/e/default/chat/_solo" });
  await responseHeld(app, historyRead("_solo"));
  await responseHeld(app, "GET /llm/profiles");

  await send(app, "/models reset");
  await app.waitUntil(() => r.sends.length === 1);
  expect(r.sends[0].json).toMatchObject({ task: "/models reset", topic_id: "_solo" });
  expect(r.sends[0].json.topic_generation).toBe(undefined);
  expect(r.sends[0].json.llm_profile).toBe(undefined);
  await app.host.send("morph.fixture.release-response", "GET /llm/profiles");
  await app.host.send("morph.fixture.release-response", historyRead("_solo"));
  await app.waitFor("Fresh reply");

  await send(app, "Use Default after the early reset");
  await app.waitUntil(() => r.sends.length === 2);
  expect(r.sends[1].json).toMatchObject({ task: "Use Default after the early reset", topic_id: "_solo", topic_generation: 1, llm_profile: "default" });
});

for (const generation of [0, 1]) {
  test(`/models reset sends observed generation ${generation} while reopened history is held`, async () => {
    const r = runtime();
    if (generation > 0) r.advance();
    const submit = r.api["POST /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
    const resets: ApiRequest[] = [];
    const { app } = await openConsole({ location: CHAT, clearTopicSockets: true, api: {
      ...r.api,
      "POST /proxy:/tasks": (request) => {
        if (request.json.task !== "/models reset") return submit(request);
        resets.push(request);
        // A peer clears after the composer made its request, before the runtime admits it.
        r.advance();
        const expected = request.json.topic_generation;
        return expected !== undefined && expected !== r.generation()
          ? { status: 400, body: { error: "The conversation has been cleared" } }
          : submit(request);
      },
    } });
    await app.waitFor(generation === 0 ? "Previous reply" : EMPTY);
    await app.waitFor("label:LLM profile: chosen");
    await app.host.send("morph.pop", { location: "/e/default/chat/elsewhere" });
    await app.waitFor("Other topic reply");
    await app.host.send("morph.fixture.hold-response", historyRead("studio"));
    await app.host.send("morph.pop", { location: CHAT });
    await responseHeld(app, historyRead("studio"));

    await send(app, "/models reset");
    await app.waitUntil(() => resets.length === 1);
    expect(resets[0].json).toMatchObject({ topic_id: "studio", topic_generation: generation });
    await app.waitFor("The conversation has been cleared");
    expect(r.sends).toHaveLength(0);
  });
}

for (const cleared of [false, true]) {
  test(`a normal draft waits for a failed reset validation and ${cleared ? "uses the newer generation after a missed clear" : "uses Default after retry"}`, async () => {
    const r = runtime();
    r.advance();
    const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
    let validationReads = 0;
    let failReads = false;
    const { app } = await openConsole({ location: CHAT, clearTopicSockets: true, api: {
      ...r.api,
      "GET /proxy:/tasks": (request) => {
        if (r.sends.length === 1 && request.uri?.includes("topic_id=studio")) {
          validationReads += 1;
          if (validationReads === 1 || failReads) {
            return { status: 503, body: { error: "Topic history unavailable" } };
          }
        }
        return history(request);
      },
    } });
    await app.waitFor(EMPTY);
    await app.waitFor("label:LLM profile: chosen");
    if (!cleared) await selectProfile(app, "new-profile");
    await send(app, "/models reset");
    // The transcript reload succeeds but still reports the pre-reset profile. The reset is
    // a command, so its recorded output does not count as a model turn in history.
    await app.waitFor("Fresh reply");
    expect(r.sends[0].json).toMatchObject({ task: "/models reset", topic_id: "studio", topic_generation: 1 });
    const readsBeforeRetry = validationReads;
    failReads = true;
    const draft = "Keep this draft until history can confirm";
    await send(app, draft);
    await app.waitUntil(() => r.sends.length > 1 || validationReads > readsBeforeRetry);
    expect(r.sends).toHaveLength(1);
    await app.waitFor("Load failed");
    expect(app.value(COMPOSER)).toBe(draft);

    if (cleared) {
      r.setSavedProfile("new-profile");
      r.advance();
    }
    failReads = false;
    await app.press(SEND);
    await app.waitUntil(() => r.sends.length === 2);
    expect(r.sends[1].json).toMatchObject({ task: draft, topic_id: "studio", topic_generation: cleared ? 2 : 1 });
    expect(r.sends[1].json.llm_profile).toBe(cleared ? "new-profile" : "default");
  });
}

test("a late reset response cannot discard the saved profile of a newer generation", async () => {
  const r = runtime();
  r.advance();
  const { app } = await openConsole({ location: "/e/default/settings/general", clearTopicSockets: true, api: r.api });
  const catalog = "GET /llm/profiles";
  const reset = "POST /tasks";
  await app.host.send("morph.fixture.hold-response", catalog);
  await app.host.send("morph.fixture.hold-response", reset);
  await app.host.send("morph.pop", { location: CHAT });
  await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === catalog));
  await socketReady(app, NOTIFICATIONS);
  await app.waitFor(EMPTY);

  await send(app, "/models reset");
  await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === reset));
  expect(r.sends[0].json).toMatchObject({ task: "/models reset", topic_generation: 1 });
  r.setSavedProfile("new-profile");
  r.advance();
  await clearFrame(app, r.generation());
  await app.waitFor(EMPTY);
  await app.host.send("morph.fixture.release-response", reset);
  await app.host.send("morph.fixture.release-response", catalog);

  await app.waitFor("label:LLM profile: new-profile");
  expect(app.shows("/models reset")).toBe(false);
  await send(app, "Use the newer generation's saved profile");
  await app.waitFor("Fresh reply");
  expect(r.sends).toHaveLength(2);
  expect(r.sends[1].json).toMatchObject({
    task: "Use the newer generation's saved profile", topic_id: "studio", topic_generation: 2, llm_profile: "new-profile",
  });
});

for (const failure of [false, true]) {
  test(`a held edit stays archived after a missed clear${failure ? " and a failed validation read" : ""}`, async () => {
    const r = runtime();
    const history = r.api["GET /proxy:/tasks"] as (request: ApiRequest) => StubResponse;
    const edit = { ...turn("held-edit", "Pre-clear edit text", "Archived edit reply", 4), topic_generation: 0 };
    const path = "/tasks/old-reply/replace";
    let failHistory = failure;
    let checkedAfterClear = 0;
    const { app, calls } = await openConsole({ location: CHAT, clearTopicSockets: true, api: {
      ...r.api,
      "GET /proxy:/tasks": (request) => {
        if (r.generation() > 0 && request.uri?.includes("topic_id=studio")) {
          checkedAfterClear += 1;
          if (failHistory) {
            failHistory = false;
            return { status: 503, body: { error: "History temporarily unavailable" } };
          }
        }
        return history(request);
      },
      [`POST /proxy:${path}`]: () => {
        r.add(edit);
        return { body: { id: edit.id, status: "queued", topic_id: "studio", topic_generation: edit.topic_generation } };
      },
      "GET /proxy:/tasks/held-edit": { body: edit },
    } });
    await app.waitFor("Previous reply");
    await socketReady(app, NOTIFICATIONS);
    await app.host.send("morph.fixture.hold-response", `POST ${path}`);
    await app.press("id:chat-edit");
    await app.waitFor("id:chat-composer-edit-quote");
    await app.clear(COMPOSER);
    await send(app, edit.task);
    await app.waitUntil(() => app.host.posts().some((item) => item.name === "morph.fixture.response-held" && item.data === `POST ${path}`));
    r.advance();
    await app.host.send("morph.fixture.release-response", `POST ${path}`);
    await app.waitFor(EMPTY, { timeout: 2000 });
    expect(checkedAfterClear).toBeGreaterThanOrEqual(failure ? 2 : 1);
    expect(calls.filter((call) => call.method === "POST" && call.uri === path)).toHaveLength(1);
    expect(calls.some((call) => call.uri === "/tasks/held-edit")).toBe(false);
    expect(app.host.posts().some((item) => item.name === "morph.fixture.socket-open" && String(item.data).includes("task_id=held-edit"))).toBe(false);
    expect(app.shows(edit.task)).toBe(false);
    expect(app.shows("Archived edit reply")).toBe(false);
    expect(app.shows("Previous reply")).toBe(false);
    await send(app, "New after the held edit");
    await app.waitFor("Fresh reply");
    expect(r.sends[0].json).toMatchObject({ topic_id: "studio", topic_generation: 1, llm_profile: "chosen" });
  });
}
