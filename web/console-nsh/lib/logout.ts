import { forgetDevice, secureHui } from "./deviceAccess";
// Logging out of the console, from wherever a page offers it (Settings › General, the UI component
// gallery's header): the console ends the session, and this device forgets it and what it was
// shown, then shows the login page in place of the page it left. Only the session and the router:
// a page that offers it does not load another page's state to do so.
import { forgetTrustHere } from "./deviceTrust";
import { signal } from "nsh";
import { apiFetch, authState, beginSessionLogout, endSessionLogout, markSessionBaseline } from "./core/context.js";
import { invalidateResource } from "./core/resources.js";
import { forgetKeptComposerDrafts } from "./composerDrafts";
import { clearPluginLogoCache } from "../components/plugins/PluginLogo";
import { useContactsStore } from "./stores/contactsStore.js";
import { usePersonaStore } from "./stores/personaStore.js";
import { navigate, sessionCovered } from "./router";

/**
 * The session is over (logged out, or the phone app pointed at another server): nothing it was
 * shown or wrote stays on the device for the next one. The answers kept, the lists every page
 * shares (the contacts, the persona) and the composer's drafts.
 */
export function forgetSession() {
  invalidateResource();
  useContactsStore().forget();
  usePersonaStore().forget();
  forgetKeptComposerDrafts();
  clearPluginLogoCache();
}

/**
 * Logs out: `POST /auth/logout`, then, whether or not the console answered, forgets the session and
 * the kept answers here and replaces the current place with `/login` (no leave guard asked: the
 * session is gone either way), so going back does not show the page again without a login. The
 * login page then stays until Log in is pressed, also for a console without a password, and also
 * after the app is opened again.
 */
export async function logOut(): Promise<void> {
  beginSessionLogout();
  authState.markLoggedOut();
  const wasTrusted = authState.device;
  const forgetting = forgetDevice(wasTrusted);
  const logout = wasTrusted ? null : apiFetch("/auth/logout", { method: "POST", noAuth: true, headers: { Authorization: `Bearer ${authState.token}` } });
  if (secureHui()) { sessionCovered.set(true); authState.clear(); }
  try {
    // An ordinary Android login may also have a screen-lock key. Remove it even
    // offline, but never send a second logout for a signed Hui removal.
    await Promise.allSettled([forgetTrustHere(), logout]);
  } finally {
    const blocked = (await forgetting) === "blocked";
    authState.clear();
    markSessionBaseline("");
    // Logged out by hand: the login page stays, even for a console without a password.
    authState.markLoggedOut();
    endSessionLogout();
    // Logged out: nothing this account was shown stays on the device.
    forgetSession();
    await navigate(blocked ? "/login?clearFailed=1" : "/login", { replace: true, force: true });
  }
}

/**
 * A log-out control's own state: `busy` while the logout runs (the control is disabled then), and
 * `run`, which does nothing while one runs. `logout` is what runs (`logOut`; tests give their own).
 */
export function createLogout(logout: () => Promise<void> = logOut) {
  const busy = signal(false);
  async function run() {
    if (busy()) return;
    busy.set(true);
    try {
      await logout();
    } finally {
      busy.set(false);
    }
  }
  return { busy: () => busy(), run };
}
