// Coding agents: the subscription quota of each local coding CLI the coder tool runs (Codex,
// Claude Code, the Antigravity CLI, Grok Build), from GET /stats/coder/quota (internal/coderusage).
//
// A panel per coder: its maker's mark, its name and its plan; a tank of water per window
// (5 hours, 7 days, a model's own week; the Antigravity CLI's per model group), the water the
// share of the window left (components/observe/QuotaTank.tsx). Under each tank that share, in
// amber or red near the limit, and when the window starts again.
//
// Opening the page shows the saved quotas at once and reads every installed coder's now (Codex's
// app server, Claude Code's and the Antigravity CLI's /usage, `grok usage --json`: no quota used);
// the panels say
// "Reading…" meanwhile, and the water moves to the new levels when the read answers. A coder run
// saves its coder's quota too. Grok Build's card also labels saved quota as last reported and
// shows prompt activity from the same agent's usage history.
//
// It opens from Usage (its bar's Coding agents button) and goes back there.
import { batch, effect, signal, Text, untracked, View } from "nsh";
import { endpointState, runtimeApiFetchForEndpoint } from "../../lib/core/context.js";
import { endpointRoutePath } from "../../lib/core/endpoint-routes.js";
import { useScrollMemory } from "../../lib/scrollMemory";
import { onSystemBack, openParentPage } from "../../lib/systemBack";
import { BackButton, Page, ProgressBar } from "../../components/ui";
import { InlineNotice } from "../../components/settings/DialogShell";
import { LogoMark } from "../../components/shared/LogoMark";
import { t } from "../../components/observe/parts";
import { CARD_CORNERS } from "../../components/corners";
import { QuotaTank } from "../../components/observe/QuotaTank";
import {
  CODERS,
  normalizeCoderQuota,
  runsOutAt,
  shownCoders,
  untilText,
  windowExpired,
  windowLabel,
  windowTone,
  type CoderQuotaPayload,
  type GrokActivity as GrokActivityData,
  type QuotaWindow,
} from "../../components/observe/coder-quota";
import claudeLogo from "../../assets/model-vendors/claude.svg";
import geminiLogo from "../../assets/model-vendors/gemini.png";
import openaiLogo from "../../assets/model-vendors/openai.svg";
import xaiLogo from "../../assets/model-vendors/xai.svg";

const EMPTY: CoderQuotaPayload = { quotas: [], available: {}, errors: {}, notes: {} };

/** Each coder's maker's mark. */
const LOGOS: Record<string, any> = { codex: openaiLogo, claude: claudeLogo, agy: geminiLogo, grok: xaiLogo };

/** A tank's least width, its gap to the next, and a panel's padding and gap to the next (points). */
const TANK_MIN = 112;
const TANK_GAP = 12;
const PANEL_PAD = 16;
const PANEL_GAP = 14;
const GROK_PANEL_MIN = 180;

/** The width a panel of `tanks` tanks needs. */
const panelNeeds = (tanks: number) => Math.max(1, tanks) * TANK_MIN + Math.max(0, tanks - 1) * TANK_GAP + PANEL_PAD * 2 + 2;

export function CodersPage() {
  const payload = signal<CoderQuotaPayload>(EMPTY);
  const loaded = signal(false);
  const reading = signal(false);
  const err = signal("");

  const back = () => void openParentPage(endpointRoutePath(endpointState.selectedRef, "/stats"));
  onSystemBack(() => true, back);

  let request = 0;
  effect(() => {
    const ref = endpointState.selectedRef.trim();
    const id = ++request;
    untracked(() => {
      batch(() => {
        payload.set(EMPTY);
        err.set("");
        reading.set(false);
        loaded.set(false);
      });
      if (ref) void load(ref, id);
    });
  });

  async function load(ref: string, id: number) {
    const selected = () => id === request && ref === endpointState.selectedRef.trim();
    try {
      const saved = normalizeCoderQuota(await runtimeApiFetchForEndpoint(ref, "/stats/coder/quota"));
      if (!selected()) return;
      const installed = CODERS.some((coder) => saved.available[coder.backend]);
      batch(() => {
        payload.set(saved);
        loaded.set(true);
        reading.set(installed);
      });
      if (installed) {
        const live = normalizeCoderQuota(await runtimeApiFetchForEndpoint(ref, "/stats/coder/quota/refresh", { method: "POST" }));
        if (selected()) payload.set(live);
      }
    } catch (e: any) {
      if (selected()) err.set(e?.message || t("msg_load_failed"));
    } finally {
      if (selected()) {
        batch(() => {
          reading.set(false);
          loaded.set(true);
        });
      }
    }
  }

  const memory = useScrollMemory({ column: 2, area: "body", ready: () => loaded() });
  return (
    <Page
      title={t("stats_coders_title")}
      back={<BackButton title={t("nav_stats")} onPress={back} testID="coders-back" />}
      error={err()}
      memory={memory}
      testID="coders-page"
    >
      <If when={!loaded()}>
        <ProgressBar indeterminate label={t("runtime_loading")} />
      </If>
      <If when={loaded() && shownCoders(payload()).length === 0 && !err()}>
        <Text class="text-sm text-(--text-sm) text-subtle" testID="coders-none">
          {t("stats_coders_empty")}
        </Text>
      </If>
      <CodersBoard payload={payload()} reading={reading()} />
    </Page>
  );
}

/**
 * The page's content: a panel per coder shown, a tank per window. It asks nothing of the console
 * (a fixture mounts it with quotas of its own).
 */
export function CodersBoard(props: { payload: CoderQuotaPayload; reading: boolean }) {
  const width = signal(0);
  const coders = () => shownCoders(props.payload);
  // A phone's width (or a column as narrow): shorter tanks, smaller text, tighter gaps.
  const phone = () => !wide() && width() > 0 && width() < 560;
  // Side by side while every panel's tanks fit at their least width; stacked otherwise.
  const needs = (coder: ReturnType<typeof coders>[number]) =>
    coder.backend === "grok" ? GROK_PANEL_MIN : panelNeeds(coder.quota?.windows.length ?? 1);
  const wide = () => coders().length > 0 && width() >= coders().reduce((sum, coder) => sum + needs(coder), 0) + PANEL_GAP * (coders().length - 1);
  const look = (): Look => ({
    tankHeight: wide() ? 300 : phone() ? 112 : 160,
    tankGap: phone() ? 10 : TANK_GAP,
    small: phone(),
  });
  const pad = () => (phone() ? 12 : PANEL_PAD);
  return (
    <View
      class={wide() ? "flex-row items-stretch" : ""}
      style={{ gap: phone() ? 8 : PANEL_GAP }}
      onLayout={(event) => width.set(event.bounds.size.width)}
    >
      <Each of={coders()} key={(coder) => coder.backend}>
        {(coder, index) => (
          <View
            class={`${CARD_CORNERS} border border-line-soft bg-card`}
            style={{ padding: pad(), rowGap: pad() === 12 ? 12 : 16, ...(wide() ? { flexGrow: needs(coder()), flexShrink: 1, flexBasis: 0, minWidth: 0 } : {}) }}
            testID={`stats-coder-${coder().backend}`}
          >
            {/* Its maker's mark (on the plate every brand mark has: docs/console/logo-marks.md), its
                name, and its plan; while it is read, that it is. */}
            <View class="min-h-[22px] flex-row items-center gap-2">
              <LogoMark src={LOGOS[coder().backend]} shape="square" size={20} />
              <Text role="header" class="line-clamp-1 min-w-0 flex-1 text-(--text-15) font-medium text-foreground">
                {coder().title}
              </Text>
              <Text class="shrink-0 font-mono text-xs text-(--text-xs) text-muted-foreground">
                {props.reading && coder().available ? t("stats_coders_reading") : planName(coder().quota?.plan)}
              </Text>
            </View>
            <If
              when={coder().backend === "grok"}
              else={
                <If
                  when={(coder().quota?.windows.length ?? 0) > 0}
                  else={
                    // Nothing saved yet: a scanning line while it is read; after, why not (its note
                    // says it, when it has one).
                    <If
                      when={props.reading && coder().available}
                      else={
                        <If when={!coder().note}>
                          <Text class="text-sm text-(--text-sm) text-muted-foreground" testID={`stats-coder-${coder().backend}-empty`}>
                            {t("stats_coders_empty")}
                          </Text>
                        </If>
                      }
                    >
                      <View testID={`stats-coder-${coder().backend}-loading`}>
                        <ProgressBar indeterminate label={t("stats_coders_reading")} />
                      </View>
                    </If>
                  }
                >
                  <View class="flex-row" style={{ gap: look().tankGap }}>
                    <Each of={coder().quota?.windows ?? []} key={(w) => w.kind}>
                      {(w, tankIndex) => (
                        <WindowTank
                          window={w()}
                          look={look()}
                          delay={index() * 180 + tankIndex() * 120}
                          testID={`stats-coder-${coder().backend}-${w().kind}`}
                        />
                      )}
                    </Each>
                  </View>
                </If>
              }
            >
              <GrokQuota
                window={coder().quota?.windows[0]}
                current={props.payload.grokQuotaCurrent === true}
                reading={props.reading && coder().available}
                look={look()}
                delay={index() * 180}
              />
            </If>
            <If when={coder().note && !(props.reading && coder().available)}>
              <InlineNotice type="info" text={coder().note} testID={`stats-coder-${coder().backend}-note`} />
            </If>
            <If when={coder().error}>
              <InlineNotice type="error" text={coder().error} testID={`stats-coder-${coder().backend}-error`} />
            </If>
            <If when={coder().backend === "grok"}>
              <GrokActivity activity={props.payload.grokActivity} />
            </If>
          </View>
        )}
      </Each>
    </View>
  );
}

/** How big the tanks and their text are: tall in a row, short when stacked, smaller on a phone. */
interface Look {
  tankHeight: number;
  tankGap: number;
  small: boolean;
}

function GrokQuota(props: { window?: QuotaWindow; current: boolean; reading: boolean; look: Look; delay: number }) {
  const window = () => props.window;
  const hasShare = () => window()?.used_percent !== undefined && !windowExpired(window()!);
  const unavailable = () => !props.reading && (!props.current || !hasShare());
  const reset = () => window() && windowExpired(window()!)
    ? t("stats_coders_reset_passed")
    : untilText(window()?.resets_at);
  return (
    <View class="gap-2">
      <If when={unavailable()}>
        <Text class="text-sm text-(--text-sm) text-muted-foreground" testID="stats-coder-grok-unavailable">
          {t("stats_coders_grok_quota_unavailable")}
        </Text>
      </If>
      <If when={window() && !props.current}>
        <Text class="text-sm text-(--text-sm) text-muted-foreground" testID="stats-coder-grok-last-reported">
          {t("stats_coders_grok_last_reported")}
        </Text>
      </If>
      <If when={hasShare()}>
        <View class="flex-row">
          <WindowTank window={window()!} look={props.look} delay={props.delay} resetOnly testID={`stats-coder-grok-${window()!.kind}`} />
        </View>
      </If>
      <If when={!hasShare() && reset()}>
        <Text class="text-sm text-(--text-sm) text-muted-foreground" testID="stats-coder-grok-reset">
          {windowExpired(window()!) ? reset() : t("stats_coders_resets_in", { time: reset() })}
        </Text>
      </If>
      <If when={props.reading && !window()}>
        <View testID="stats-coder-grok-loading">
          <ProgressBar indeterminate label={t("stats_coders_reading")} />
        </View>
      </If>
    </View>
  );
}

function GrokActivity(props: { activity?: GrokActivityData }) {
  const runs = () => props.activity?.recorded_runs;
  const tokens = () => props.activity?.reported_tokens;
  const runText = () => {
    const count = runs();
    if (count === undefined || (count === 0 && props.activity?.legacy_usage)) return t("stats_coders_grok_history_unavailable");
    if (count === 0) return t("stats_coders_grok_no_runs");
    return t(count === 1 ? "stats_coders_grok_one_run" : "stats_coders_grok_runs", { count });
  };
  return (
    <View class="gap-1 border-t border-line-soft pt-3" testID="stats-coder-grok-activity">
      <Text role="header" class="text-sm text-(--text-sm) font-medium text-foreground">
        {t("stats_coders_grok_activity")}
      </Text>
      <Text class="text-sm text-(--text-sm) text-muted-foreground" testID="stats-coder-grok-runs">{runText()}</Text>
      <If when={props.activity?.legacy_usage}>
        <Text class="text-sm text-(--text-sm) text-muted-foreground">{t("stats_coders_grok_legacy_runs")}</Text>
      </If>
      <If when={tokens() !== undefined}>
        <Text class="text-sm text-(--text-sm) text-muted-foreground" testID="stats-coder-grok-tokens">
          {t(props.activity?.partial_tokens ? "stats_coders_grok_partial_tokens" : "stats_coders_grok_tokens", { count: tokens() })}
        </Text>
      </If>
    </View>
  );
}

/** A plan as the CLI names it, with a capital: "pro" → "Pro". */
const planName = (plan: string | undefined) => (plan ? plan.charAt(0).toUpperCase() + plan.slice(1) : "");

/**
 * One window: its name (and its model group) over its tank, and under it the share left, in amber
 * or red near the limit, and when it starts again. A window whose reset has passed started again:
 * what it said is no longer what is used, so its tank is empty and its share a dash.
 */
function WindowTank(props: { window: QuotaWindow; look: Look; delay: number; resetOnly?: boolean; testID: string }) {
  const used = () => props.window.used_percent;
  const expired = () => windowExpired(props.window);
  const known = () => !expired() && used() !== undefined;
  const left = () => (known() ? 100 - Math.round(used()!) : null);
  const tone = () => (known() ? windowTone(props.window) : undefined);
  const share = () => (left() === null ? "—" : `${left()}%`);
  // "2d 6h" held together: a narrow tank's caption breaks after "Resets in", not inside the time.
  const until = () => (expired() ? "" : untilText(props.window.resets_at).replace(/ /g, "\u00a0"));
  // Used faster than its time runs: when it runs out at that pace, which comes before its reset.
  const runsOut = () => (props.resetOnly || expired() ? "" : untilText(runsOutAt(props.window)).replace(/ /g, "\u00a0"));
  // A tap on "Runs out in" shows when it resets instead, and another one switches back.
  const resetShown = signal(false);
  const warning = () => !!runsOut() && !resetShown();
  const caption = () =>
    expired()
      ? t("stats_coders_reset_passed")
      : warning()
        ? t("stats_coders_runs_out", { time: runsOut() })
        : until()
          ? t("stats_coders_resets_in", { time: until() })
          : "";
  const usedUp = () => known() && (used() ?? 0) >= 100;
  const name = () => `${props.window.group ? `${props.window.group} ` : ""}${windowLabel(props.window)}`;
  const label = () => `${name()}: ${t("stats_coders_left", { share: share() })}${caption() ? `, ${caption()}` : ""}`;
  // The small text: 12pt, 11 on a phone, where a tank is some 100pt wide.
  const small = () => (props.look.small ? "text-(--text-11)" : "text-xs text-(--text-xs)");
  const shareClass = () => (tone() === "danger" ? "text-danger" : tone() === "warn" ? "text-warn-dark" : "text-foreground");
  return (
    <View class="min-w-0 flex-1 gap-2" testID={props.testID}>
      <View class="min-w-0 flex-row items-baseline gap-1.5">
        <Text class={`shrink-0 font-mono font-medium text-foreground ${small()}`}>{windowLabel(props.window)}</Text>
        <If when={props.window.group}>
          <Text class={`line-clamp-1 min-w-0 flex-1 font-mono text-muted-foreground ${small()}`}>
            {props.window.group ?? ""}
          </Text>
        </If>
      </View>
      <QuotaTank
        level={left() === null ? null : left()! / 100}
        napping={usedUp()}
        delay={props.delay}
        height={props.look.tankHeight}
        label={label()}
        testID={`${props.testID}-tank`}
      />
      <View class="mt-0.5 gap-1">
        <Text
          class={`font-mono font-medium leading-none tabular-nums ${props.look.small ? "text-(--text-22) tracking-[-1.1px]" : "text-(--text-32) tracking-[-1.6px]"} ${shareClass()}`}
          testID={`${props.testID}-left`}
        >
          {share()}
        </Text>
        <Text
          role={runsOut() ? "button" : undefined}
          onPress={() => runsOut() && resetShown.set(!untracked(resetShown))}
          class={`self-start font-mono leading-(--leading-16) tabular-nums ${small()} ${usedUp() ? "text-danger" : warning() ? "text-warn-dark" : "text-muted-foreground"} ${runsOut() ? "cursor-pointer select-none" : ""}`}
          testID={`${props.testID}-detail`}
        >
          {caption() || " "}
        </Text>
      </View>
    </View>
  );
}
