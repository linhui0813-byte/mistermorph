// Offers the real Console controllable sockets for notifications and task streams.
import { host } from "nsh";
import "../App";

const sockets: TestSocket[] = [];

class TestSocket {
  static OPEN = 1;
  readyState = 0;
  onopen?: () => void;
  onclose?: () => void;
  onmessage?: (message: { data: string }) => void;

  constructor(readonly url: string) {
    sockets.push(this);
    setTimeout(() => {
      if (this.readyState !== 0) return;
      this.readyState = TestSocket.OPEN;
      this.onopen?.();
      host.post("morph.fixture.socket-open", url);
    }, 0);
  }

  close() {
    if (this.readyState === 3) return;
    this.readyState = 3;
    this.onclose?.();
  }
}

Object.defineProperty(globalThis, "WebSocket", { value: TestSocket, configurable: true });
host.on("morph.fixture.socket-frame", (payload: unknown) => {
  const { target, frame } = payload as { target: string; frame: object };
  for (const socket of sockets) {
    if (socket.url.includes(target)) {
      // Even a frame queued before close can be delivered by the test.
      socket.onmessage?.({ data: JSON.stringify(frame) });
    }
  }
});
host.on("morph.fixture.socket-disconnect", () => {
  for (const socket of sockets) socket.close();
});

// Hold selected responses in the app after the test server has answered them.
const nativeFetch = fetch;
const holds = new Set<string>();
const replies = new Map<string, (() => void)[]>();
Object.defineProperty(globalThis, "fetch", {
  configurable: true,
  value: async (...args: Parameters<typeof fetch>) => {
    const uri = new URL(String(args[0])).searchParams.get("uri");
    const key = `${args[1]?.method ?? "GET"} ${uri}`;
    const pause = holds.has(key);
    const response = await nativeFetch(...args);
    if (pause && holds.has(key)) {
      await new Promise<void>((resolve) => {
        const waiting = replies.get(key) ?? [];
        waiting.push(resolve);
        replies.set(key, waiting);
        host.post("morph.fixture.response-held", key);
      });
    }
    return response;
  },
});
host.on("morph.fixture.hold-response", (key: unknown) => holds.add(String(key)));
host.on("morph.fixture.release-response", (value: unknown) => {
  const key = String(value);
  holds.delete(key);
  for (const resolve of replies.get(key) ?? []) resolve();
  replies.delete(key);
});
