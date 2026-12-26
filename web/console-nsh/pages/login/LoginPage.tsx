// The login page: the console's password, then on to setup or the page that sent us here.
// Without a password the console logs in by itself and this page only passes through, except after
// the user logged out by hand: then it stays until Log in is pressed, which needs no password there.
//
// The password field is there only for a console that asks for a password. One that says it has
// none (`GET /auth/config`, `password_required: false`, the same answer the automatic login goes
// by) has no field, no label and no line for it, only the server and Log in, and nothing says so.
// While the console is being asked (as the page opens, and again after the server is changed) the
// field is not there either, so a console without a password never shows one first. It is shown
// once the console answers anything but a plain no, when it could not be asked (it answered with an
// error, or nothing answered), and when a login without a password was refused: a console that
// does need a password is never left without a place to type it.
//
// A login that fails says so where its cause is (lib/core/request-error.js `classifyLoginFailure`,
// which goes by the error's type and never by its words): a password that is missing or was not
// taken marks the password field, with one line under it; everything else (the server's name does
// not resolve, nothing answers there, the connection is not trusted, the server answers with an
// error, or something not recognised) is told under the server's address, in written words, with
// the raw error folded away under Show details. A failed connection leaves the typed password as
// it is. Logging in again clears what was said, a changed server clears what was said of the
// server, and typing a password clears only the password's line.
//
// The card's spacing is this page's alone, in points: 8 from a label to what it names, 24 between
// the server box and the password, 6 from the password field to its line and 20 above the button
// (under the server when there is no password field). Nothing has a fixed height: an error expands
// the server box and pushes what follows down, the page scrolls, and the error is scrolled to when it appears.
import type { InputRef, ViewRef } from "nsh";
import { cleanup, effect, Image, reduceMotion, Scroll, signal, Text, untracked, View, windowSize } from "nsh";
import { Button as BaseButton } from "nsh/base";
// The brand's 128px drawing (design/brand/icons/aojashin/icon-circle-128.svg): the logo here is
// 48pt, 96 device pixels on most screens, where the app's 64px drawing looks coarse.
import loginLogo from "../../assets/images/app_logo_128.svg";
import { CONTINUOUS, CONTROL_CORNERS, cornersClass } from "../../components/corners";
import { LanguageSelector } from "../../components/LanguageSelector";
import { NetworkProxyEntry } from "../../components/settings/NetworkProxySetting";
import { Button, Icon, TextField, Toggle } from "../../components/ui";
import { ObserveSection } from "../../components/observe/parts";
import {
  ApiError,
  apiFetch,
  apiURL,
  authState,
  endpointState,
  ensureConsoleSession,
  fetchConsoleAuthConfig,
  loadEndpoints,
  markSessionBaseline,
  translate as t,
} from "../../lib/core/context.js";
import { endpointRoutePath } from "../../lib/core/endpoint-routes.js";
import { rootEntryEndpoint } from "../../lib/core/endpoints.js";
import { classifyLoginFailure, connectionDiagnosis, isTailscaleAddress } from "../../lib/core/request-error.js";
import { trustAvailable, trustedHere, trustedLogin, trustThisDevice } from "../../lib/deviceTrust";
import { consoleSetupTargetEndpointRef, resolveConsoleSetupStage, setupEntryStage, setupStagePath } from "../../lib/core/setup.js";
import {
  allowConsoleLogin, deviceCall, deviceGeneration, deviceLoginBlocked, deviceRetryNeeded,
  forgetDevice, invalidateDevice, localRemovalError, protectMobileSession, removalWarning,
  secureHui, trustEligible, warnRemoval,
} from "../../lib/deviceAccess";
import { textScale } from "../../lib/stores/fontSizeStore.js";
import { awaitingConnectionChoice, canChooseServer, diagnoseConnection, hasFeature, isMobile, loginDevice, origin, serverAddress } from "../../lib/platform";
import { currentRoute, locationOf, navigate, route } from "../../lib/router";
import { forgetSession } from "../../lib/logout";
import { ServerDialog } from "./ServerDialog";
import { REMOTE_SERVER_PATH } from "./RemoteServerPage";

/** A field's label on the card: mono caps, as the section's title. */
const FIELD_LABEL = "font-mono text-(--text-11) font-medium uppercase leading-(--leading-15-4) tracking-[0.12em] text-muted-foreground";

/** Why a login failed at the password: none typed, or not taken (401). Nothing else marks the field. */
type PasswordReason = "required" | "rejected";
/** Why a login failed at the server (lib/core/request-error.js). */
type ServerReason = "dns" | "timeout" | "refused" | "tls" | "unreachable" | "config_unavailable" | "server_error" | "unknown";
/** A failed login: the field its cause is at, why, and for the server the raw error (the details). */
export type LoginFault =
  | { field: "password"; reason: PasswordReason }
  | { field: "server"; reason: ServerReason; status: number; detail: string };

const PASSWORD_LINES: Record<PasswordReason, string> = {
  required: "login_required_password",
  rejected: "login_password_rejected",
};
/** A server failure's title and the line that says what to do. */
const SERVER_WORDS: Record<ServerReason, { title: string; hint: string }> = {
  dns: { title: "login_error_dns_title", hint: "login_error_dns_hint" },
  timeout: { title: "login_error_timeout_title", hint: "login_error_timeout_hint" },
  refused: { title: "login_error_refused_title", hint: "login_error_refused_hint" },
  tls: { title: "login_error_tls_title", hint: "login_error_tls_hint" },
  unreachable: { title: "login_error_unreachable_title", hint: "login_error_unreachable_hint" },
  config_unavailable: { title: "login_error_config_title", hint: "login_error_config_hint" },
  server_error: { title: "login_error_server_title", hint: "login_error_server_hint" },
  unknown: { title: "login_error_unknown_title", hint: "login_error_unknown_hint" },
};
/** The failures a Tailscale name (`*.ts.net`) most often has because Tailscale is not connected. */
const TAILSCALE_REASONS: ServerReason[] = ["dns", "timeout", "refused", "unreachable"];
/** The most of a raw error the details show: a proxy's error page is not read to its end. */
const DETAIL_LIMIT = 2000;

/** What a server failure says: its title and what to do, for the address it was at. */
export function serverFaultWords(fault: { reason: ServerReason; status: number }, address: string): { title: string; hint: string } {
  const words = SERVER_WORDS[fault.reason] ?? SERVER_WORDS.unknown;
  const tailscale = TAILSCALE_REASONS.includes(fault.reason) && isTailscaleAddress(address);
  return { title: t(words.title), hint: tailscale ? t("login_error_tailscale_hint") : t(words.hint, { status: fault.status }) };
}

type Frame = { origin: { x: number; y: number }; size: { width: number; height: number } };
let loginWatcher: ((part: string, frame: Frame) => void) | null = null;

/**
 * For tests: the frames of the card's parts, each in its parent, as they are laid out
 * ("column", "server", "server.head", "server.change", "server.address", "server.error",
 * "server.details", "password", "password.box", "password.end", "password.reveal",
 * "password.error", "submit", "foot", "proxy", "language").
 * Read as the page is made; null stops it.
 */
export function watchLoginLayout(watcher: ((part: string, frame: Frame) => void) | null) {
  loginWatcher = watcher;
}

export function LoginPage() {
  const password = signal("");
  // One opt-in per server: Hui's pinned pairing or Android's screen lock, never both.
  const trustOffered = signal<"hui" | "screen" | null>(null);
  const trustWanted = signal(false);
  function resetTrust() {
    trustOffered.set(null);
    trustWanted.set(false);
  }
  const retry = deviceRetryNeeded;
  const message = signal(currentRoute().query.clearFailed ? localRemovalError : "");
  async function reconnect() {
    const generation = deviceGeneration();
    if (busy() || serverOpen() || !currentLogin(generation)) return;
    busy.set(true);
    try {
      if (deviceLoginBlocked() && authState.loggedOut()) {
        // User-initiated retry after rejection. Never clear the logout marker
        // until a fresh signed proof actually succeeds.
        if (!(await ensureConsoleSession({ checkTrusted: true })) || !currentLogin(generation)) return;
      }
      await navigate(currentRoute().query.redirect || "/", { replace: true, force: true });
    } catch {
      if (currentLogin(generation)) retry.set(true);
    } finally { busy.set(false); }
  }
  async function forgetHere() {
    if (busy()) return;
    busy.set(true);
    authState.markLoggedOut(); authState.clear();
    forgetSession();
    password.set(""); showPassword.set(false); clearFault();
    const forgetting = forgetDevice(true);
    const generation = deviceGeneration(); // forgetDevice invalidates prior work synchronously.
    const removal = await forgetting;
    if (!currentLogin(generation)) { busy.set(false); return; }
    resetTrust(); retry.set(false);
    if (removal !== "blocked") void learnPassword();
    message.set(removal === "blocked" ? localRemovalError : removalWarning() ? "Removed from this phone only." : "Device forgotten.");
    busy.set(false);
  }
  const busy = signal(false);
  // What the last login failed of, until it is cleared (see the top of the file).
  const fault = signal<LoginFault | null>(null);
  const passwordFault = () => {
    const now = fault();
    return now?.field === "password" ? now : null;
  };
  const serverFault = () => {
    const now = fault();
    return now?.field === "server" ? now : null;
  };
  // The raw error under the server's message: folded away until asked for.
  const detailsOpen = signal(false);
  const showPassword = signal(false);
  // Whether the password field is shown: not while the console is being asked whether it has a
  // password, and not once it said it has none (see the top of the file).
  const passwordRequired = signal(false);
  let passwordAsked = 0;
  let passwordInput: InputRef | undefined;
  let serverError: ViewRef | undefined;
  const hostOf = () => {
    try {
      return new URL(origin()).host;
    } catch {
      return "";
    }
  };
  // The console's address as the page shows it: the phone app's as saved (its path too), the
  // browser's own origin, and in the desktop app the remote server's as saved, or "" for its own
  // local core (shown as This computer).
  const serverOf = () => (isMobile() || canChooseServer() ? serverAddress() : origin() || hostOf());
  const server = signal(serverOf());
  // During an exit slide currentRoute() still describes this page. Check
  // the live route and server generation before adopting any async result.
  const currentLogin = (generation: number) =>
    generation === deviceGeneration() && route()?.page === "login" && server() === serverOf();
  // The phone app has no server of its own, and the desktop app may use a remote one instead of its
  // own: the user chooses it in a dialog.
  const serverOpen = signal(false);
  let delay = 2500;
  // Only retry validation. Never resubmit a password or a previous user action.
  effect(() => {
    if (!secureHui() || !retry() || busy() || password() || serverOpen() || authState.loggedOut() || route()?.page !== "login") return;
    const timer = setTimeout(() => {
      delay = Math.min(delay * 2, 30000);
      void reconnect();
    }, delay);
    cleanup(() => clearTimeout(timer));
  });

  // The desktop app while it chooses where to connect (ConnectionChoicePage.tsx), or the phone app
  // without a server: there is no server to log in to. Onboarding's Remote server page takes the
  // address (RemoteServerPage.tsx), and the login page sends it there.
  const choosing = () => awaitingConnectionChoice();
  const needsServer = () => (isMobile() && !serverAddress()) || choosing();
  const enterServer = () => void navigate(REMOTE_SERVER_PATH, { replace: true });
  const localCore = () => !isMobile() && canChooseServer() && !server() && !choosing();
  // /login?stay skips the automatic session check and redirect, e.g. to preview this page.
  const stay = () => {
    const value = currentRoute().query.stay;
    return value !== undefined && !["0", "false"].includes(String(value).toLowerCase());
  };

  const focusPassword = () =>
    queueMicrotask(() => {
      if (passwordRequired() && !deviceLoginBlocked() && !serverOpen()) passwordInput?.focus();
    });

  /**
   * Asks the console whether it has a password, for the field, which is away until it answers.
   * Not answered, or answered with anything but a plain no: the field is shown. Only the last
   * asking counts (the server may have been changed meanwhile, or a login refused: needPassword).
   */
  async function learnPassword() {
    const asked = awaitPassword();
    const generation = deviceGeneration();
    const config = await fetchConsoleAuthConfig().catch(() => null);
    if (asked !== passwordAsked || !currentLogin(generation) || deviceLoginBlocked()) return;
    // Unknown means show the field but never offer either form of trust.
    passwordRequired.set(config?.password_required !== false);
    if (!passwordRequired()) {
      // Nothing typed earlier (for another server) is sent from a field that is not there.
      password.set("");
      showPassword.set(false);
      if (passwordFault()) clearFault();
    }
    if (config?.password_required !== true || config?.config_unavailable === true) return;
    if (protectMobileSession()) {
      if (trustEligible() && config.device_trust === true) trustOffered.set("hui");
    } else if (!trustedHere() && (await trustAvailable())) {
      if (asked === passwordAsked && currentLogin(generation) && !deviceLoginBlocked()) trustOffered.set("screen");
    }
  }
  /**
   * The console is about to be asked (again): the field is away until it answers, whatever the
   * last console said. An answer still on its way to an earlier asking no longer counts.
   */
  function awaitPassword(): number {
    resetTrust();
    passwordRequired.set(false);
    return ++passwordAsked;
  }
  /** The console turned out to ask for a password after all: the field is back, and stays. */
  function needPassword() {
    passwordAsked++;
    passwordRequired.set(true);
  }

  function clearFault() {
    fault.set(null);
    detailsOpen.set(false);
  }

  /**
   * Says what a login failed of. A connection that failed is first asked about where a host can
   * tell why (the Android app's native part): the typed password stays as it is meanwhile and after.
   */
  async function failed(error: unknown, generation: number) {
    if (!currentLogin(generation)) return;
    const offline = error instanceof ApiError && error.kind === "network";
    const diagnosis = offline ? connectionDiagnosis(await diagnoseConnection(apiURL("/auth/config"))) : null;
    if (!currentLogin(generation)) return;
    const found = classifyLoginFailure(error, diagnosis);
    if (secureHui() && found.field !== "password") {
      // Detailed server/proxy text can reflect submitted credentials.
      found.detail = "";
    }
    detailsOpen.set(false);
    if (found.field === "password") {
      needPassword();
      fault.set({ field: "password", reason: found.reason as PasswordReason });
      focusPassword();
      return;
    }
    fault.set({ field: "server", reason: found.reason as ServerReason, status: found.status || 0, detail: String(found.detail || "").slice(0, DETAIL_LIMIT) });
  }

  async function finishLogin(generation: number) {
    const signedIn = authState.token;
    const current = () => currentLogin(generation) && signedIn && signedIn === authState.token;
    if (!current()) return;
    // Even a passwordless manual login must pass the router's /auth/me check before loading data.
    if (protectMobileSession()) {
      await navigate(currentRoute().query.redirect || "/", { replace: true, force: true });
      return;
    }
    await loadEndpoints();
    if (!current()) return;
    const setupState = await resolveConsoleSetupStage(endpointState.items);
    if (!current()) return;
    const redirect = currentRoute().query.redirect || "/overview";
    if (setupState.stage !== "ready") {
      const keep = redirect && redirect !== "/overview" && redirect !== "/";
      await navigate(locationOf(setupStagePath(setupEntryStage(setupState.stage)), keep ? { redirect } : {}), { replace: true });
      return;
    }
    if (redirect && redirect !== "/overview" && redirect !== "/") {
      await navigate(redirect, { replace: true });
      return;
    }
    // The Console's own endpoint's chat first, however many endpoints there are (as "/" opens);
    // without it, Setup's target endpoint, then the overview.
    const targetRef = rootEntryEndpoint(endpointState.items)?.endpoint_ref || consoleSetupTargetEndpointRef(setupState.setup);
    if (targetRef) {
      await navigate(endpointRoutePath(targetRef, "/chat"), { replace: true });
      return;
    }
    await navigate("/overview", { replace: true });
  }

  async function submit() {
    if (busy() || serverOpen() || deviceLoginBlocked() || !currentLogin(deviceGeneration())) return;
    if (needsServer()) {
      enterServer();
      return;
    }
    // Nothing is sent from a field that is not there: what was typed for a console is not given
    // to another one that has not said yet whether it has a password.
    if (!passwordRequired()) password.set("");
    if (!password().trim()) {
      const generation = deviceGeneration();
      // A console without a password needs none: pressing Log in is enough, also after a logout.
      busy.set(true);
      clearFault();
      try {
        if (await ensureConsoleSession({ manual: true })) {
          await finishLogin(generation);
          return;
        }
      } catch (e) {
        if (!deviceLoginBlocked()) await failed(e, generation);
        return;
      } finally {
        busy.set(false);
      }
      if (!currentLogin(generation) || deviceLoginBlocked()) return;
      // Also where the field was not shown: the console did not log in without a password.
      needPassword();
      fault.set({ field: "password", reason: "required" });
      focusPassword();
      return;
    }
    busy.set(true);
    clearFault();
    invalidateDevice();
    let generation = deviceGeneration();
    try {
      const submitted = password();
      const wanted = trustWanted() ? trustOffered() : null;
      const enroll = wanted === "hui" && trustEligible();
      const prepared = enroll ? await deviceCall("prepare") : null;
      const key = prepared?.key;
      if (!currentLogin(generation) || deviceLoginBlocked()) return;
      if (prepared?.status === "existing") deviceLoginBlocked.set(true);
      if (enroll && !key) {
        message.set("Could not prepare a secure key. Forget the previous device or sign in without trust.");
        return;
      }
      const extra = enroll ? { device_key: key, device_scope: apiURL("") } : loginDevice();
      const body = await apiFetch("/auth/login", { method: "POST", body: { password: submitted, ...extra }, noAuth: true });
      if (!currentLogin(generation) || deviceLoginBlocked()) return;
      password.set("");
      if (!body.access_token || (body.account && body.account !== "console")) throw new Error("Unexpected login response");
      if (enroll) {
        const committed = body.account === "console" && body.device_id && body.server_key &&
          await deviceCall("commit", { key, id: body.device_id, pin: body.server_key }).catch(() => false) === true;
        if (!currentLogin(generation) || deviceLoginBlocked()) return;
        if (!committed) {
          authState.markLoggedOut(); authState.clear();
          const logout = await apiFetch("/auth/logout", { method: "POST", noAuth: true, headers: { Authorization: `Bearer ${body.access_token}` } }).catch(() => null);
          if (!logout?.ok) await warnRemoval();
          if (!currentLogin(generation)) return;
          await forgetDevice(false);
          message.set("Could not save device trust. Please sign in again.");
          return;
        }
      } else if (protectMobileSession()) {
        // The request guard already required an empty pairing slot. Clear
        // residual ordinary credentials before adopting the new session.
        authState.markLoggedOut(); authState.clear();
        const forgetting = forgetDevice(true);
        generation = deviceGeneration(); // This removal starts a new generation.
        const removal = await forgetting;
        if (!currentLogin(generation)) return;
        if (removal === "blocked") {
          await apiFetch("/auth/logout", { method: "POST", noAuth: true, headers: { Authorization: `Bearer ${body.access_token}` } }).catch(() => {});
          message.set(localRemovalError);
          return;
        }
      }
      authState.device = enroll;
      authState.token = body.access_token || "";
      authState.expiresAt = body.expires_at || "";
      authState.account = "console";
      authState.save();
      markSessionBaseline(authState.token);
      // Android enrollment uses this login's password and newly saved session.
      // It is optional; unlike a Hui pairing, a refusal leaves the login intact.
      if (wanted === "screen") {
        await trustThisDevice(submitted);
        if (!currentLogin(generation) || authState.token !== body.access_token) return;
      }
      await finishLogin(generation);
    } catch (e) {
      if (deviceLoginBlocked()) password.set("");
      else await failed(e, generation);
    } finally {
      busy.set(false);
    }
  }

  // Once, after the page's elements exist: log in by itself when the console has no password.
  effect(() => untracked(() => void start()));
  async function start() {
    if (needsServer()) {
      enterServer();
      return;
    }
    // Hide the field and withdraw any consent before checking this server,
    // including while an automatic login is in flight.
    awaitPassword();
    const generation = deviceGeneration();
    if (deviceLoginBlocked()) return;
    busy.set(true);
    try {
      if (retry() || stay() || authState.loggedOut()) {
        if (protectMobileSession() && !(await allowConsoleLogin(apiURL("")))) return;
      } else if (await ensureConsoleSession()) {
        await finishLogin(generation);
        return;
      }
    } catch {
      if (currentLogin(generation)) retry.set(true);
    } finally {
      busy.set(false);
    }
    if (!currentLogin(generation) || deviceLoginBlocked()) return;
    // A saved screen-lock login belongs only to the ordinary Android app. Do not
    // start another login while retrying validation or previewing this page.
    if (!authState.token && !authState.loggedOut() && !stay() && !retry() && trustedHere() && (await logInTrusted())) return;
    if (!currentLogin(generation)) return;
    // The page stays (a console with a password, or after a logout by hand): with the field or not.
    await learnPassword();
    focusPassword();
  }

  /** Logs in with this phone's key; false leaves the page to the password. */
  async function logInTrusted(): Promise<boolean> {
    busy.set(true);
    try {
      const generation = deviceGeneration();
      const done = await trustedLogin({ title: t("login_trust_prompt_title"), subtitle: server() });
      if (done.result !== "ok" || !currentLogin(generation) || authState.loggedOut() || authState.token) return false;
      authState.token = done.session.access_token;
      authState.expiresAt = done.session.expires_at;
      authState.account = "console";
      authState.save();
      markSessionBaseline(authState.token);
      await finishLogin(generation);
      return true;
    } catch (e) {
      console.warn("trusted login failed", (e as Error)?.message);
      return false;
    } finally {
      busy.set(false);
    }
  }

  // Vue: centred, 24/16 padding and 10vh under it; on phones (<=480) it sits 12vh from the top.
  const phone = () => windowSize().width <= 480;
  const probe = loginWatcher;
  const words = () => {
    const now = serverFault();
    return now ? serverFaultWords(now, server()) : { title: "", hint: "" };
  };
  return (
    // The page scrolls: enlarged text, a long address or an error may make the card taller than the
    // window (or than what the keyboard leaves of it).
    <Scroll class="flex-1" contentClass="grow" testID="login-scroll">
      <View
        class={`grow items-center px-4 ${phone() ? "" : "justify-center"}`}
        style={phone() ? { paddingTop: windowSize().height * 0.12, paddingBottom: 24 } : { paddingTop: 24, paddingBottom: windowSize().height * 0.1 }}
      >
        <View class="w-full gap-4" style={{ maxWidth: 400 }} onLayout={probe ? (event) => probe("column", event.bounds) : undefined}>
          {/* The brand: the mark, and under it the product's name, the page's title. */}
          <View class="items-center gap-2 pb-2">
            <Image class="overflow-hidden" src={loginLogo} testID="login-logo" style={{ width: 48, height: 48 }} />
            <Text role="header" class="text-center text-lg text-(--text-lg) font-semibold leading-(--leading-24) text-foreground" testID="login-title">
              Mister Morph
            </Text>
          </View>
          {/* On the card's fill, as the settings panels are, not the page's paper. Where the server
              can be chosen (the phone app and the desktop app), an outlined icon button at the end of
              the Console head opens the server dialog. */}
          <ObserveSection
            variant="boxed"
            class="bg-card"
            title={t("login_subtitle")}
            gap={0}
            actions={
              canChooseServer() ? (
                <Button
                  variant="outlined"
                  size="xs"
                  icon="PhPlugsConnected"
                  label={t(server() || localCore() ? "login_server_change" : "login_server_set")}
                  disabled={busy()}
                  class="mr-1.5"
                  testID="login-server-open"
                  onLayout={probe ? (event) => probe("server.change", event.bounds) : undefined}
                  onPress={() => serverOpen.set(true)}
                />
              ) : undefined
            }
          >
            {/* The section's own 16pt padding, no more: the labels start on the title's edge, and the
                body has as much room under it as above. The spaces between the parts are set here,
                one by one (see the top of the file), not by a gap. */}
            <View>
              {/* The console this password is for: its address in full (This computer for the desktop
                  app's own local core) inside a full-width readout box; when a login fails at the
                  server, the same box frames the status and the diagnostic together. */}
              <View testID="login-server" onLayout={probe ? (event) => probe("server", event.bounds) : undefined}>
                <View class="flex-row items-center" onLayout={probe ? (event) => probe("server.head", event.bounds) : undefined}>
                  <Text class={`min-w-0 shrink ${FIELD_LABEL}`}>{t("login_server_label")}</Text>
                </View>
                <View
                  class={`mt-2 overflow-hidden ${CONTROL_CORNERS} border ${
                    serverFault() ? "border-danger/45 bg-card" : "border-line-soft bg-paper"
                  }`}
                  testID="login-server-box"
                  onLayout={probe ? (event) => probe("server.box", event.bounds) : undefined}
                >
                  <View
                    class={`min-h-9.5 flex-row items-center justify-between gap-2 px-3 py-2 ${
                      serverFault() ? "border-b border-danger/35 bg-danger/6" : ""
                    }`}
                  >
                    <Text
                      class={`min-w-0 flex-1 text-xs text-(--text-xs) leading-(--leading-17-4) ${localCore() ? "" : "font-mono"} ${
                        server() || localCore() ? "text-foreground" : "text-muted-foreground"
                      }`}
                      testID="login-server-address"
                      onLayout={probe ? (event) => probe("server.address", event.bounds) : undefined}
                    >
                      {localCore() ? t("login_server_local") : server() || t("login_server_none")}
                    </Text>
                    <If when={(serverFault()?.status ?? 0) > 0}>
                      <View class={`shrink-0 rounded-(--radius) ${CONTINUOUS} bg-danger/12 px-1.5 py-0.5`} testID="login-server-error-status">
                        <Text class="font-mono text-(--text-10-5) font-semibold leading-(--leading-15) text-danger">
                          {String(serverFault()?.status)}
                        </Text>
                      </View>
                    </If>
                  </View>
                  <If when={serverFault()}>
                    <View
                      role="alert"
                      class="flex-row items-start gap-2 px-3 py-2.5"
                      testID="login-server-error"
                      ref={(node: ViewRef) => (serverError = node)}
                      onLayout={(event) => {
                        probe?.("server.error", event.bounds);
                        // Into view, under the keyboard's edge or the window's.
                        serverError?.reveal({ vertical: "nearest", animated: !reduceMotion() });
                      }}
                    >
                      {/* Centred on the title's first line: 18pt, more with enlarged text. */}
                      <View class="shrink-0 items-center justify-center" style={{ height: 18 * textScale() }}>
                        <Icon name="PhWarningCircle" size={15} color="danger" />
                      </View>
                      <View class="min-w-0 flex-1">
                        <Text class="text-(--text-13) font-semibold leading-(--leading-18) text-foreground" testID="login-server-error-title">
                          {words().title}
                        </Text>
                        <Text class="mt-0.5 text-xs text-(--text-xs) leading-(--leading-17-4) text-muted-foreground" testID="login-server-error-hint">
                          {words().hint}
                        </Text>
                        <If when={serverFault()?.detail}>
                          <View class="mt-1.5 flex-row">
                            <BaseButton
                              accessibilityLabel={t(detailsOpen() ? "login_error_details_hide" : "login_error_details_show")}
                              hitSlop={8}
                              class={`group -ml-1.5 min-h-6 flex-row items-center gap-1 ${cornersClass(5)} px-1.5 py-0.5 hover:bg-hover active:bg-press`}
                              testID="login-server-error-details"
                              onLayout={probe ? (event) => probe("server.details", event.bounds) : undefined}
                              onPress={() => detailsOpen.update((open) => !open)}
                            >
                              <Icon name={detailsOpen() ? "PhCaretDown" : "PhCaretRight"} size={12} color="muted-foreground" />
                              <Text class="text-xs text-(--text-xs) font-medium leading-(--leading-16) text-subtle group-hover:text-foreground">
                                {t(detailsOpen() ? "login_error_details_hide" : "login_error_details_show")}
                              </Text>
                            </BaseButton>
                          </View>
                          <If when={detailsOpen()}>
                            <View
                              selectable
                              class={`mt-2 ${cornersClass(5)} border border-line-faint bg-paper px-2.5 py-2`}
                              testID="login-server-error-raw"
                            >
                              <Text class="font-mono text-(--text-11-5) leading-(--leading-16-8) text-muted-foreground">
                                {serverFault()?.detail}
                              </Text>
                            </View>
                          </If>
                        </If>
                      </View>
                    </View>
                  </If>
                </View>
              </View>
              {/* A blocked identity skips config. Keep the fallback field as for
                  unknown config, but neither keyboard nor button can submit it. */}
              <If when={passwordRequired() || deviceLoginBlocked()}>
                <View class="mt-6" onLayout={probe ? (event) => probe("password", event.bounds) : undefined}>
                  <Text class={`mb-2 ${FIELD_LABEL}`}>{t("login_password_label")}</Text>
                  <TextField
                    value={password()}
                    onChange={(value) => {
                      password.set(value);
                      // Only the password's own line: what was said of the server stays.
                      if (passwordFault()) clearFault();
                    }}
                    onSubmit={() => void submit()}
                    // No placeholder: the label above already says Password, the card's title Console.
                    accessibilityLabel={t("login_password_label")}
                    masked={!showPassword()}
                    disabled={busy()}
                    invalid={Boolean(passwordFault())}
                    testID="login-password"
                    inputRef={(node) => (passwordInput = node)}
                    onBoxLayout={probe ? (event) => probe("password.box", event.bounds) : undefined}
                    trailing={
                      // The eye sits inside the field's end as far from its edge as from its top and
                      // bottom (a 32pt button in the 44pt box), so it is centred in its corner; the
                      // typed text ends before it, and showing the password moves nothing.
                      <View
                        class="shrink-0 flex-row items-center pr-[5px]"
                        onLayout={probe ? (event) => probe("password.end", event.bounds) : undefined}
                      >
                        <Button
                          variant="plain"
                          size="xs"
                          iconOnly
                          icon={showPassword() ? "PhEyeSlash" : "PhEye"}
                          title={t(showPassword() ? "login_hide_password" : "login_show_password")}
                          disabled={busy()}
                          selected={showPassword()}
                          // A 44pt target round the 32pt button.
                          hitSlop={6}
                          testID="login-password-reveal"
                          onLayout={probe ? (event) => probe("password.reveal", event.bounds) : undefined}
                          onPress={() => showPassword.update((v) => !v)}
                        />
                      </View>
                    }
                  />
                  <If when={passwordFault()}>
                    {/* One line, with a sign and in a heavier weight than a hint's. */}
                    <View
                      role="alert"
                      class="mt-1.5 flex-row items-start gap-1.5"
                      testID="login-password-error"
                      onLayout={probe ? (event) => probe("password.error", event.bounds) : undefined}
                    >
                      <View class="shrink-0 items-center justify-center" style={{ height: 17.4 * textScale() }}>
                        <Icon name="PhWarningCircle" size={14} color="danger" />
                      </View>
                      <Text class="min-w-0 flex-1 text-xs text-(--text-xs) font-medium leading-(--leading-17-4) text-danger">
                        {t(PASSWORD_LINES[passwordFault()!.reason])}
                      </Text>
                    </View>
                  </If>
                </View>
              </If>
              <If when={deviceLoginBlocked() && !retry()}>
                <View class="mt-3 gap-2" testID="device-server-mismatch">
                  <Text role="alert" class="text-sm text-(--text-sm) text-danger">Can’t verify the trusted Console. Password sign-in is blocked. Check the tunnel and retry, or forget this device before signing in again.</Text>
                  <Button variant="outlined" label="Check trusted server" testID="device-check-server" disabled={busy()} onPress={() => void reconnect()} />
                </View>
              </If>
              <If when={retry()}>
                <View class="mt-3 gap-2">
                  <Text role="alert" class="text-sm text-(--text-sm) text-subtle">{deviceLoginBlocked() ? "Can’t verify the trusted Console. Password sign-in is blocked. Check the connection and retry." : "Can’t verify your session. Check the connection and retry."}</Text>
                  <Button variant="outlined" label="Retry connection" testID="session-retry" disabled={busy()} onPress={() => void reconnect()} />
                </View>
              </If>
              <If when={passwordRequired() && trustOffered() === "hui" && !deviceLoginBlocked()}>
                <View class="mt-3 gap-2">
                  <Button variant="outlined" label={trustWanted() ? "✓ Trust this device" : "Trust this device"} disabled={busy()} testID="trust-device" onPress={() => trustWanted.set(!trustWanted())} />
                  <Text class="text-xs text-(--text-xs) text-subtle">{trustWanted() ? "On · Anyone who unlocks this phone can sign in. Log out to forget it." : "Off · Only turn on for your personal phone."}</Text>
                </View>
              </If>
              <If when={secureHui() && (retry() || Boolean(message()) || removalWarning() || deviceLoginBlocked())}>
                <Button variant="plain" label="Forget this device" testID="device-forget" disabled={busy()} onPress={() => void forgetHere()} />
              </If>
              <If when={message()}><Text class="text-sm text-(--text-sm) text-subtle">{message()}</Text></If>
              {/* Only where this phone can be trusted and is not yet. */}
              <If when={passwordRequired() && trustOffered() === "screen"}>
                <View class="mt-4">
                  <Toggle
                    checked={trustWanted()}
                    onChange={(checked) => trustWanted.set(checked)}
                    label={t("login_trust_label")}
                    hint={t("login_trust_hint")}
                    disabled={busy()}
                    testID="login-trust"
                  />
                </View>
              </If>
              <View class="mt-5" onLayout={probe ? (event) => probe("submit", event.bounds) : undefined}>
                <Button variant="primary" size="md" block label={t("login_button")} loading={busy()} disabled={deviceLoginBlocked()} testID="login-submit" onPress={() => void submit()} />
              </View>
            </View>
          </ObserveSection>
          {/* Outside the card and centred under it: the language, and before it in the desktop app
              its network proxy (nothing there in a browser or the phone app): a proxy may be what
              reaching the console needs, so it is set before logging in. */}
          <View
            class="flex-row flex-wrap items-center justify-center gap-2"
            testID="login-foot"
            onLayout={probe ? (event) => probe("foot", event.bounds) : undefined}
          >
            {/* Only where there is one: an empty slot and the row's gap would push the language off centre. */}
            <If when={hasFeature("networkProxy")}>
              <View class="shrink-0" onLayout={probe ? (event) => probe("proxy", event.bounds) : undefined}>
                <NetworkProxyEntry />
              </View>
            </If>
            <View class="shrink-0" onLayout={probe ? (event) => probe("language", event.bounds) : undefined}>
              <LanguageSelector />
            </View>
          </View>
        </View>
      </View>
      <If when={canChooseServer()}>
        <ServerDialog
          open={serverOpen()}
          onClose={() => serverOpen.set(false)}
          onSaved={() => {
            serverOpen.set(false);
            if (server() !== serverOf()) {
              password.set(""); showPassword.set(false); clearFault();
              retry.set(false); message.set("");
            }
            server.set(serverOf());
            // Another server (or the same one, looked at again): what was said of the last one is over.
            if (serverFault()) clearFault();
            // A console without a password logs in by itself; one that stays is asked again whether
            // it has a password.
            void start();
          }}
        />
      </If>
    </Scroll>
  );
}
