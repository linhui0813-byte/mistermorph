// The Usage page's Coding agents button, in its toolbar pill (components/shared/ToolbarPill.tsx): it opens the Coding agents page (pages/coders), the
// subscription quota of each local coding CLI the coder tool runs (Codex, Claude Code, the
// Antigravity CLI, Grok Build). It is in the bar only for the coders installed where the agent runs or
// that reported a quota or recorded Grok usage. Agents built before the quota routes answer 404.
import { effect, signal, untracked } from "nsh";
import { endpointState, runtimeApiFetchForEndpoint } from "../../lib/core/context.js";
import { endpointRoutePath } from "../../lib/core/endpoint-routes.js";
import { navigate } from "../../lib/router";
import { ToolbarPillButton } from "../shared/ToolbarPill";
import { normalizeCoderQuota, shownCoders, type CoderQuotaPayload } from "./coder-quota";
import { t } from "./parts";

const EMPTY: CoderQuotaPayload = { quotas: [], available: {}, errors: {}, notes: {} };

export function CoderQuotaButton() {
  const payload = signal<CoderQuotaPayload>(EMPTY);
  let request = 0;

  effect(() => {
    const ref = String(endpointState.selectedRef || "").trim();
    const id = ++request;
    untracked(() => {
      payload.set(EMPTY);
      if (!ref) return;
      const selected = () => id === request && ref === endpointState.selectedRef.trim();
      runtimeApiFetchForEndpoint(ref, "/stats/coder/quota")
        .then((data: unknown) => {
          if (selected()) payload.set(normalizeCoderQuota(data));
        })
        .catch((e: any) => {
          if (!selected()) return;
          // Agents built before the quota routes answer 404: no button. Anything else still
          // offers the page, which says what went wrong.
          if (e?.status === 404) payload.set(EMPTY);
          else {
            console.warn("coder quota:", e?.message || e);
            payload.set({ ...EMPTY, errors: { "": String(e?.message || "") } });
          }
        });
    });
  });

  const shown = () => shownCoders(payload()).length > 0 || Object.keys(payload().errors).includes("");

  return (
    <If when={shown()}>
      <ToolbarPillButton
        icon="PhTerminalWindow"
        label={t("stats_coders_title")}
        onPress={() => void navigate(endpointRoutePath(endpointState.selectedRef, "/coders"))}
        testID="stats-coders-open"
      />
    </If>
  );
}
