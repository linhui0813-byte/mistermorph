// This is the app-owned Android bridge, never the web/desktop host channel.
// No private key or password crosses this bridge. A device session is memory
// only: every process start requires a new proof to the pinned Console.
import { host, platform, signal, Storage } from "nsh";
import manifest from "../nsh.json";

let available = false;
let canTrust = false;
let huiPackage = false;
// A restored token is only a candidate until this process checks /auth/me.
export const verifiedAccess = signal("");
// A failed device check is not permission to use a different login method.
// Only a signed resume or completed local forget clears this latch.
export const deviceLoginBlocked = signal(false);
export const deviceRetryNeeded = signal(false);
// One non-secret bit shared across server changes. Neither a later local
// deletion nor an unrelated successful sign-in confirms an earlier removal.
const warningKey = "mistermorph_device_removal_unconfirmed_v1";
export const removalWarning = signal(false);
export const localRemovalError = "Could not clear this phone. Unlock it and try again.";
export async function acknowledgeRemoval() {
  await Storage.removeItem(warningKey);
  removalWarning.set(false);
}
export async function warnRemoval() {
  removalWarning.set(true);
  await Storage.setItem(warningKey, "1").catch(() => {});
}
let scope = "";
let revision = 0;
let flight: Promise<any> | null = null;
export const secureHui = () => available;
export const protectMobileSession = () => huiPackage || available;
export const deviceGeneration = () => revision;
export const trustEligible = () => available && canTrust && /^(https:\/\/|http:\/\/127\.0\.0\.1(?::\d+)?\/)/.test(scope);
export function bindDevice(api: string) {
  if (api !== scope) { scope = api; invalidateDevice(); }
}
export function invalidateDevice() { revision++; flight = null; }
export async function probeDevice(api: string, hui: boolean) {
  if (platform.os !== "android") return;
  // The Hui APK's build script sets this ID in the bundled manifest. A
  // failure of both native probes must not make it an ordinary Android app.
  huiPackage = hui || (manifest as { id: string }).id === "com.mistermorph.console.hui";
  removalWarning.set(await Storage.getItem(warningKey).catch(() => null) === "1");
  const support = await host.call("morph.device.support", {}).catch(() => null) as { storage?: boolean; trust?: boolean } | null;
  available = support?.storage === true;
  canTrust = support?.trust === true;
  bindDevice(api);
}
export async function deviceCall(action: string, data: Record<string, unknown> = {}): Promise<any> {
  if (!available) return { status: "none" };
  return host.call(`morph.device.${action}`, { ...data, api: scope }, { timeout: 40000 });
}
// Call at the request boundary too: direct login, logged-out restart and
// changing the phone's screen lock can all skip automatic proof. The native
// check examines only local state; no HTTP reply can assert an empty slot.
export async function allowConsoleLogin(api: string): Promise<boolean> {
  if (!protectMobileSession()) return true;
  if (deviceLoginBlocked()) return false;
  const before = revision;
  const reply = available && scope && api === scope ? await deviceCall("identity").catch(() => null) : null;
  if (before !== revision) return false;
  if (reply?.status !== "none") deviceLoginBlocked.set(true);
  return !deviceLoginBlocked();
}
export function resumeDevice() {
  if (flight) return flight;
  const run = deviceCall("resume").finally(() => { if (flight === run) flight = null; });
  flight = run;
  return run;
}
// "unconfirmed" means the native side has completed local deletion. A
// bridge failure gives no such guarantee: do not rebind or adopt new access.
export async function forgetDevice(remote: boolean): Promise<"confirmed" | "unconfirmed" | "blocked"> {
  invalidateDevice();
  if (!available && !huiPackage) return "confirmed";
  // Record intent before destructive work. If the Activity dies between
  // deleting a key and receiving its reply, the next launch still warns.
  const earlierWarning = removalWarning();
  if (!earlierWarning) await Storage.setItem(warningKey, "1").catch(() => {});
  const answer = available ? await deviceCall("forget", { remote }).catch(() => null) : null;
  if (answer?.status === "ok" || answer?.status === "none") {
    deviceLoginBlocked.set(false);
    if (!earlierWarning) await Storage.removeItem(warningKey).catch(() => {});
    return "confirmed";
  }
  await warnRemoval();
  if (answer?.status !== "unconfirmed") {
    deviceLoginBlocked.set(true);
    return "blocked";
  }
  deviceLoginBlocked.set(false);
  return "unconfirmed";
}
