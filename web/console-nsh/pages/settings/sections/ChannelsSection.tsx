// Channels: a tile per channel (configured first), and the channel's settings in a pane at the
// right (a sheet on phones). Closing the pane keeps the draft: it stays in the save bar, and the
// tile shows it is unsaved.
import type { JSX } from "nsh";
import { Image, Scroll, cleanup, effect, signal, Text, untracked, View, windowSize } from "nsh";
import { Button as BaseButton } from "nsh/base";
import { endpointApiFetch } from "../../../lib/core/context.js";
import { CHANNEL_TRIGGER_CONFIG_GROUPS } from "../../../lib/core/config-field-groups.js";
import { Button, Icon, DropdownMenu, Kicker, MenuIconTrigger, SelectField, SidePane, TextField } from "../../../components/ui";
import { SCROLLBAR } from "../../../components/motion";
import { ConfigSettingsPanel, type ConfigGroup } from "../../../components/settings/ConfigSettingsPanel";
import { EnvManagedField } from "../../../components/settings/EnvManagedField";
import { InSidePane } from "../../../components/settings/SettingFields";
import { SecretInput } from "../../../components/settings/SecretInput";
import { WeChatLoginPanel, XLoginPanel } from "../../../components/settings/ChannelLoginPanels";
import { DirtyDot, PaneHead, SettingField, SettingToggleRow } from "../../../components/settings-page/parts";
import { NARROW_PHONE } from "../../../lib/layout";
import { isMobile } from "../../../lib/shell";
import { textScale } from "../../../lib/stores/index.js";
import { CHANNEL_LOGOS } from "../constants";
import type { SettingsStore } from "../store";
import { t } from "../i18n";
import { CARD_CORNERS } from "../../../components/corners";

type Field =
  | { kind: "secret"; field: string; key: string; note?: boolean }
  | { kind: "text"; field: string; key: string; note?: boolean }
  | { kind: "envText"; field: string; key: string; note?: boolean }
  | { kind: "list"; field: string; key: string; rows: number; placeholderKey?: string }
  | { kind: "trigger" }
  | { kind: "wecom" }
  | { kind: "wechat" }
  | { kind: "xlogin" };

// Each channel's fields, in the Vue page's order. `key` is the i18n stem: `<stem>_label`,
// `<stem>_placeholder`, `<stem>_note`.
const CHANNEL_FIELDS: Record<string, { metaKey: string; fields: Field[] }> = {
  telegram: {
    metaKey: "settings_console_telegram_token_note",
    fields: [
      { kind: "secret", field: "bot_token", key: "settings_console_telegram_bot_token" },
      { kind: "list", field: "allowed_chat_ids_text", key: "settings_console_telegram_allowed_chat_ids", rows: 4 },
      { kind: "trigger" },
    ],
  },
  slack: {
    metaKey: "settings_console_slack_token_note",
    fields: [
      { kind: "secret", field: "bot_token", key: "settings_console_slack_bot_token" },
      { kind: "secret", field: "app_token", key: "settings_console_slack_app_token" },
      { kind: "list", field: "allowed_team_ids_text", key: "settings_console_slack_allowed_team_ids", rows: 3 },
      { kind: "list", field: "allowed_channel_ids_text", key: "settings_console_slack_allowed_channel_ids", rows: 4 },
      { kind: "trigger" },
    ],
  },
  line: {
    metaKey: "settings_console_line_token_note",
    fields: [
      { kind: "secret", field: "channel_access_token", key: "settings_console_line_channel_access_token" },
      { kind: "secret", field: "channel_secret", key: "settings_console_line_channel_secret" },
      { kind: "list", field: "allowed_group_ids_text", key: "settings_console_line_allowed_group_ids", rows: 4 },
      { kind: "trigger" },
    ],
  },
  lark: {
    metaKey: "settings_console_lark_token_note",
    fields: [
      { kind: "envText", field: "app_id", key: "settings_console_lark_app_id" },
      { kind: "secret", field: "app_secret", key: "settings_console_lark_app_secret" },
      { kind: "list", field: "allowed_chat_ids_text", key: "settings_console_lark_allowed_chat_ids", rows: 4 },
      { kind: "trigger" },
    ],
  },
  mixin: {
    metaKey: "settings_console_mixin_note",
    fields: [
      { kind: "envText", field: "keystore_file", key: "settings_console_mixin_keystore_file", note: true },
      { kind: "list", field: "allowed_conversation_ids_text", key: "settings_console_mixin_allowed_conversation_ids", rows: 4 },
    ],
  },
  discord: {
    metaKey: "settings_console_discord_token_note",
    fields: [
      { kind: "secret", field: "bot_token", key: "settings_console_discord_bot_token" },
      {
        kind: "list",
        field: "allowed_guild_ids_text",
        key: "settings_console_discord_allowed_guild_ids",
        rows: 3,
        placeholderKey: "settings_console_discord_allowed_ids_placeholder",
      },
      {
        kind: "list",
        field: "allowed_channel_ids_text",
        key: "settings_console_discord_allowed_channel_ids",
        rows: 3,
        placeholderKey: "settings_console_discord_allowed_ids_placeholder",
      },
      {
        kind: "list",
        field: "allowed_user_ids_text",
        key: "settings_console_discord_allowed_user_ids",
        rows: 3,
        placeholderKey: "settings_console_discord_allowed_ids_placeholder",
      },
      { kind: "trigger" },
    ],
  },
  wecom: { metaKey: "settings_wecom_note", fields: [{ kind: "wecom" }] },
  wechat: { metaKey: "settings_console_wechat_note", fields: [{ kind: "wechat" }] },
  whatsapp: {
    metaKey: "settings_console_whatsapp_note",
    fields: [{ kind: "secret", field: "api_token", key: "settings_console_whatsapp_api_token", note: true }],
  },
  bluesky: {
    metaKey: "settings_console_bluesky_note",
    fields: [
      { kind: "text", field: "identifier", key: "settings_console_bluesky_identifier", note: true },
      { kind: "secret", field: "app_password", key: "settings_console_bluesky_app_password", note: true },
      { kind: "text", field: "service_url", key: "settings_console_bluesky_service_url", note: true },
    ],
  },
  x: {
    metaKey: "settings_console_x_note",
    fields: [
      { kind: "text", field: "client_id", key: "settings_console_x_client_id", note: true },
      { kind: "secret", field: "client_secret", key: "settings_console_x_client_secret", note: true },
      { kind: "xlogin" },
    ],
  },
};

/**
 * The phone's tile grid: three equal columns, and two only where three would be too narrow for the
 * names (a phone under `NARROW_PHONE` at the standard text size; the bar rises with enlarged text,
 * as the theme grid's does, components/settings/ThemePicker.tsx).
 */
function phoneColumns() {
  return windowSize().width < NARROW_PHONE * textScale() ? "grid-cols-2" : "grid-cols-3";
}

/**
 * A channel's tile (`.settings-channel-tile`): a square with the logo over the name, in colour
 * once the channel is configured and grey until then (in colour on hover); the frame turns blue on
 * hover and while its pane is open. Top right: running in Console; top left: unsaved. On desktops
 * the square is 144pt; on phones it is its grid column's width, and the logo, the padding and the
 * corner dots shrink with it. A name too long for the square wraps, and is cut after two lines.
 */
function ChannelTile(props: { s: SettingsStore; item: { id: string; titleKey: string; configured: boolean; running: boolean; dirty: boolean } }) {
  const s = props.s;
  const hovered = signal(false);
  const active = () => s.openChannel() === props.item.id;
  const lit = () => props.item.configured || hovered();
  const phone = () => isMobile();
  return (
    <View class={phone() ? "min-w-0" : ""} onMouseEnter={() => hovered.set(true)} onMouseLeave={() => hovered.set(false)}>
      <BaseButton
        onPress={() => s.openChannelPane(props.item.id)}
        selected={active()}
        accessibilityLabel={t(props.item.titleKey)}
        testID={`settings-channel-${props.item.id}`}
        class={`${phone() ? "w-full gap-1.5 p-2" : "size-36 gap-2.5 p-3"} items-center justify-center overflow-hidden ${CARD_CORNERS} border bg-card transition-colors duration-120 focus:outline-2 focus:outline-blue ${
          active() || hovered() ? "border-blue/45" : "border-line"
        }`}
        style={phone() ? { aspectRatio: 1 } : undefined}
      >
        <If when={props.item.id === "wecom"} else={
        <Image
          src={CHANNEL_LOGOS[props.item.id]}
          accessibilityElementsHidden
          testID={`settings-channel-${props.item.id}-logo`}
          class={`overflow-hidden ${lit() ? "" : "grayscale"}`}
          style={{
            ...(phone() ? { width: "44%", maxWidth: 44, maxHeight: 44, aspectRatio: 1 } : { width: 44, height: 44 }),
            opacity: props.item.configured ? 1 : hovered() ? 0.8 : 0.45,
          }}
        />
        }>
          <Icon
            name="PhChats"
            size={phone() ? 26 : 44}
            color={lit() ? "info" : "subtle"}
            testID="settings-channel-wecom-logo"
          />
        </If>
        <Text
          testID={`settings-channel-${props.item.id}-name`}
          class="max-w-full text-center text-xs text-(--text-xs) leading-(--leading-16-2) text-subtle"
          style={phone() ? { numberOfLines: 2 } : undefined}
        >
          {t(props.item.titleKey)}
        </Text>
        <If when={props.item.running}>
          <View
            accessibilityLabel={t("settings_channel_state_running")}
            testID={`settings-channel-${props.item.id}-running`}
            class={`absolute size-[7px] rounded-[1px] bg-info ${phone() ? "right-2 top-2" : "right-3 top-3"}`}
          />
        </If>
        <If when={props.item.dirty}>
          <DirtyDot
            label={t("settings_channel_unsaved")}
            testID={`settings-channel-${props.item.id}-dirty`}
            class={`absolute ${phone() ? "left-2 top-2" : "left-3 top-3"}`}
          />
        </If>
      </BaseButton>
    </View>
  );
}

export function ChannelsSection(props: { s: SettingsStore }) {
  const s = props.s;
  return (
    <View class="gap-[22px]" testID="settings-channels">
      <Each of={s.channelGroups()} key={(group) => group.id}>
        {(group) => (
          <View class="gap-2.5">
            <Kicker>{t(group().titleKey)}</Kicker>
            <View class={isMobile() ? `grid gap-3 ${phoneColumns()}` : "flex-row flex-wrap gap-3"} testID={`settings-channels-${group().id}`}>
              <Each of={group().items} key={(item) => item.id}>
                {(item) => <ChannelTile s={s} item={item()} />}
              </Each>
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}

function ChannelField(props: { s: SettingsStore; channel: string; field: Field }) {
  const s = props.s;
  const channel = props.channel;
  const f = props.field;
  const draft = () => (s.state as any)[channel] as Record<string, any>;
  const busy = () => s.consoleLoading() || s.consoleSaving();
  const set = (field: string, value: unknown) => s.updateChannelField(channel as any, field, value);
  switch (f.kind) {
    case "secret":
      return (
        <SettingField label={t(`${f.key}_label`)} note={f.note ? t(`${f.key}_note`) : undefined}>
          <SecretInput
            envName={s.consoleFieldManagedHeadline(channel, f.field)}
            value={draft()[f.field]}
            status={s.consoleSecretField(channel, f.field)}
            revealPath={s.consoleSecretRevealPath(channel, f.field)}
            placeholder={t(`${f.key}_placeholder`)}
            disabled={busy()}
            onChange={(value) => set(f.field, value)}
            testID={`settings-${channel}-${f.field}`}
          />
        </SettingField>
      );
    case "text":
      return (
        <SettingField label={t(`${f.key}_label`)} note={f.note ? t(`${f.key}_note`) : undefined}>
          <TextField
            value={draft()[f.field]}
            clearable={Boolean(draft()[f.field])}
            onChange={(value) => set(f.field, value)}
            placeholder={t(`${f.key}_placeholder`)}
            accessibilityLabel={t(`${f.key}_label`)}
            disabled={busy()}
            testID={`settings-${channel}-${f.field}`}
          />
        </SettingField>
      );
    case "envText":
      return (
        <SettingField label={t(`${f.key}_label`)} note={f.note ? t(`${f.key}_note`) : undefined}>
          <If
            when={s.consoleFieldEnvManaged(channel, f.field)}
            else={
              <TextField
                value={draft()[f.field]}
                clearable={Boolean(draft()[f.field])}
                onChange={(value) => set(f.field, value)}
                placeholder={t(`${f.key}_placeholder`)}
                accessibilityLabel={t(`${f.key}_label`)}
                disabled={busy()}
                testID={`settings-${channel}-${f.field}`}
              />
            }
          >
            <EnvManagedField name={s.consoleFieldManagedHeadline(channel, f.field)} />
          </If>
        </SettingField>
      );
    case "list":
      return (
        <SettingField label={t(`${f.key}_label`)} note={t(`${f.key}_note`)}>
          <TextField
            value={draft()[f.field]}
            onChange={(value) => set(f.field, value)}
            multiline
            rows={f.rows}
            placeholder={t(f.placeholderKey || `${f.key}_placeholder`)}
            accessibilityLabel={t(`${f.key}_label`)}
            disabled={busy()}
            testID={`settings-${channel}-${f.field}`}
          />
        </SettingField>
      );
    case "trigger": {
      const fallback = channel === "discord" ? "strict" : "talkative";
      return (
        <SettingField label={t("settings_console_group_trigger_label")} note={t(`settings_console_${channel}_group_trigger_note`)}>
          <SelectField
            items={s.groupTriggerItems().map((item) => ({ value: item.value, label: item.title }))}
            value={s.groupTriggerItems().some((item) => item.value === draft().group_trigger_mode) ? draft().group_trigger_mode : fallback}
            onChange={(value) => s.updateGroupTrigger(channel as any, value)}
            testID={`settings-${channel}-group-trigger`}
          />
        </SettingField>
      );
    }
    case "wecom":
      return <WeComPanel s={s} />;
    case "wechat":
      return (
        <SettingField label={t("settings_console_wechat_account_label")}>
          <If
            when={s.consoleFieldEnvManaged("wechat", "bot_token")}
            else={
              <WeChatLoginPanel
                request={endpointApiFetch as any}
                endpointRef={s.settingsEndpointRef()}
                configured={s.consoleSecretField("wechat", "bot_token")?.configured === true}
                botId={s.state.wechat.bot_id}
                disabled={busy()}
                onChanged={() => void s.reloadConsoleSettingsAfterLogin()}
              />
            }
          >
            <EnvManagedField name={s.consoleFieldManagedHeadline("wechat", "bot_token")} />
          </If>
        </SettingField>
      );
    case "xlogin":
      return (
        <SettingField label={t("settings_console_x_account_label")} note={t("settings_console_x_account_note")}>
          <If
            when={s.consoleFieldEnvManaged("x", "refresh_token")}
            else={
              <XLoginPanel
                request={endpointApiFetch as any}
                endpointRef={s.settingsEndpointRef()}
                loggedIn={s.state.x.login?.logged_in === true}
                username={s.state.x.login?.username || ""}
                ready={s.xLoginReady()}
                disabled={busy()}
                onChanged={() => void s.reloadConsoleSettingsAfterLogin()}
              />
            }
          >
            <EnvManagedField name={s.consoleFieldManagedHeadline("x", "refresh_token")} />
          </If>
        </SettingField>
      );
  }
}

type WeComCandidate = { id: string; bot: string; organization: string; user: string };
type WeComStatus = {
  connection: string;
  candidate?: WeComCandidate;
  freshness_verified?: boolean;
  job_target?: string;
  bound?: boolean;
  task_alerts?: { enabled: boolean; revision: string; reason: string };
  factory_alerts?: { enabled: boolean; revision: string; reason: string };
  approvals?: { id: string; tool: string; summary: string }[];
  tasks?: { id: string; state: string; delivery?: string; duplicate_risk?: boolean;
    resend?: { final: string; part: number; destination: string } }[];
};

function WeComPanel(props: { s: SettingsStore }) {
  const s = props.s;
  const status = signal<WeComStatus>({ connection: "disabled" });
  const code = signal("");
  const busy = signal(false);
  const failed = signal(false);
  const statusFailed = signal(false);
  const job = signal("");
  const confirmResend = signal("");
  // Keep the displayed choice tied to the endpoint and the exact pairing revision.
  const statusEndpoint = signal("");
  type Source = "factory" | "task";
  const alertReason = (source: Source) => {
    const view = status();
    const a = source === "factory" ? view.factory_alerts : view.task_alerts;
    if (statusFailed() || statusEndpoint() !== s.settingsEndpointRef()) return "unknown";
    if (!view.bound) return "unpaired";
    if (view.bound !== true || !a || typeof a.enabled !== "boolean" ||
        typeof a.revision !== "string" || !a.revision.trim()) return "unknown";
    if (["transport", "authorization", "disconnected", "source"].includes(a.reason)) return a.reason;
    if (source === "task" && a.enabled && a.reason === "full") return "full";
    if (a.enabled && ["oversized", "awaiting", "uncertain", "rejected", "retrying", "accepted"].includes(a.reason)) return a.reason;
    if (a.reason !== "ready") return "unknown";
    if (view.connection !== "ready") return "disconnected";
    return "ready";
  };
  const alertKey = (source: Source) => JSON.stringify([source, statusEndpoint(), status().bound,
    source === "factory" ? status().factory_alerts : status().task_alerts, alertReason(source)]);
  function PrivateAlerts(props: { identity: string; source: Source }) {
    const identity = untracked(() => props.identity);
    const source = untracked(() => props.source);
    const view = untracked(status);
    const a = source === "factory" ? view.factory_alerts : view.task_alerts;
    const reason = untracked(() => alertReason(source));
    const enabled = a?.enabled === true;
    const canChange = () => !busy() && identity === alertKey(source) && status().bound === true &&
      statusEndpoint() === s.settingsEndpointRef() && typeof a?.revision === "string" && !!a.revision.trim() &&
      (enabled || reason === "ready");
    return (
      <View class="gap-2">
        <SettingToggleRow testID={"settings-wecom-" + source + "-alerts"} title={t("settings_wecom_" + source + "_alerts")}
          note={t("settings_wecom_" + source + "_scope")} checked={enabled} disabled={!canChange()}
          onChange={(checked) => {
            if (a && canChange() && checked !== enabled) {
              void control((checked ? "enable_" : "disable_") + source + "_alerts", { [source + "_revision"]: a.revision });
            }
          }} />
        <Text testID={"settings-wecom-" + source + "-status"}>{t("settings_wecom_factory_" + reason)}</Text>
        <If when={enabled && ["uncertain", "rejected", "source", "oversized", "full"].includes(reason)}>
          <Text testID={"settings-wecom-" + source + "-recovery"}>{t("settings_wecom_" + source + "_recovery")}</Text>
        </If>
      </View>
    );
  }
  let refreshVersion = 0;

  async function refresh() {
    const version = ++refreshVersion;
    try {
      const endpoint = s.settingsEndpointRef();
      const result = await endpointApiFetch(endpoint, "/settings/wecom");
      if (version !== refreshVersion) return;
      const view = result as WeComStatus;
      if (!view || typeof view.connection !== "string") throw new Error("missing WeCom status");
      statusEndpoint.set(endpoint);
      status.set(view);
      statusFailed.set(false);
    } catch {
      if (version !== refreshVersion) return;
      statusFailed.set(true);
      status.set({ connection: "disabled" });
      code.set("");
    }
  }

  async function control(action: string, fields: Record<string, unknown> = {}) {
    if (busy()) return;
    busy.set(true);
    code.set("");
    failed.set(false);
    try {
      const result: any = await endpointApiFetch(s.settingsEndpointRef(), "/settings/wecom", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action, ...fields }),
      });
      if (action === "pair") code.set(result.code || "");
      await refresh();
    } catch {
      failed.set(true);
      if (action.endsWith("_alerts")) await refresh();
    } finally {
      busy.set(false);
    }
  }

  effect(() => {
    void refresh();
    const timer = setInterval(() => void refresh(), 2500);
    cleanup(() => {
      clearInterval(timer);
      refreshVersion++;
    });
  });

  return (
    <View class="gap-3">
      <ConfigSettingsPanel
        groups={[{ id: "wecom", fields: [
          { path: "wecom.bot_id", type: "string", label: t("settings_wecom_bot_id"), placeholder: "BOT_ID" },
          { path: "wecom.bot_secret", type: "string", label: t("settings_wecom_bot_secret"), secret: true, writeOnly: true },
        ] }]}
        values={s.consoleConfigValues()}
        fieldStates={s.consoleFieldStates()}
        loading={s.consoleLoading()}
        embedded
        hideSingleGroupHeading
        saveScope="console"
        onSave={(update) => void s.saveConfigSettings("console", update)}
      />
      <If when={!statusFailed()}><Text>{t("settings_wecom_state_" + status().connection)}</Text></If>
      <If when={status().connection === "unpaired" && !status().freshness_verified}>
        <Text>{t("settings_wecom_pilot_gate")}</Text>
      </If>
      <If when={statusFailed() || failed()}><Text testID="settings-wecom-error">{t("settings_wecom_control_error")}</Text></If>
      <If when={status().connection === "unpaired" && status().freshness_verified}>
        <Button disabled={busy()} onPress={() => void control("pair")}>{t("settings_wecom_pair")}</Button>
      </If>
      <If when={code() && status().connection === "unpaired"}>
        <Text>{t("settings_wecom_pair_instruction")}</Text>
        <TextField value={"/pair " + code()} readonly accessibilityLabel={t("settings_wecom_pair")} />
      </If>
      <If when={status().candidate}>
        {(candidate) => (
          <View class="gap-2">
            <Text>{t("settings_wecom_bot_id") + " · " + candidate().bot}</Text>
            <Text>{t("settings_wecom_organization") + " · " + (candidate().organization || t("settings_wecom_bot_scope"))}</Text>
            <Text>{t("settings_wecom_user") + " · " + candidate().user}</Text>
            <Button disabled={busy()} onPress={() => void control("confirm", { candidate: candidate() })}>
              {t("settings_wecom_confirm")}
            </Button>
          </View>
        )}
      </If>
      <If when={status().connection === "credentials_rejected" || status().connection === "displaced"}>
        <Button disabled={busy()} onPress={() => void control("reconnect")}>{t("settings_wecom_reconnect")}</Button>
      </If>
      <Each of={status().approvals || []} key={(approval) => approval.id}>
        {(approval) => (
          <View class="gap-2">
            <Text>{t("settings_wecom_approval") + " · " + approval().tool}</Text>
            <Text>{approval().summary}</Text>
            <Button disabled={busy()} onPress={() => void control("approve", { approval: approval().id })}>{t("settings_wecom_approve")}</Button>
            <Button disabled={busy()} onPress={() => void control("deny", { approval: approval().id })}>{t("settings_wecom_deny")}</Button>
          </View>
        )}
      </Each>
      <If when={status().job_target}>
        <SettingField label={t("settings_wecom_reminder_job")} note={t("settings_wecom_reminder_note")}>
          <Text>{status().job_target}</Text>
          <Text>{"wecom_user:" + status().job_target?.slice("wecom:".length)}</Text>
          <TextField value={job()} onChange={(value) => job.set(value)} />
          <Button disabled={busy() || !job().trim()} onPress={() => void control("target_job", { job: job().trim(), target: status().job_target })}>{t("settings_wecom_reminder_use")}</Button>
        </SettingField>
      </If>
      <Each of={[alertKey("factory")]} key={(identity) => identity}>
        {(identity) => <PrivateAlerts source="factory" identity={identity()} />}
      </Each>
      <Each of={[alertKey("task")]} key={(identity) => identity}>
        {(identity) => <PrivateAlerts source="task" identity={identity()} />}
      </Each>
      <Button testID="settings-wecom-factory-refresh" variant="outlined" label={t("setup_action_refresh")} wrap
        disabled={busy()} onPress={() => void refresh()} />
      <If when={status().bound}>
        <Button disabled={busy()} onPress={() => void control("clear")}>{t("settings_wecom_clear")}</Button>
        <Button disabled={busy()} onPress={() => void control("unpair")}>{t("settings_wecom_unpair")}</Button>
      </If>
      <Each of={status().tasks || []} key={(task) => task.id}>
        {(task) => (
          <View class="gap-1">
            <Text>{task().id + " · " + t("settings_wecom_task_" + task().state)}</Text>
            <If when={task().delivery}><Text>{t("settings_wecom_delivery_" + task().delivery)}</Text></If>
            <If when={task().duplicate_risk}><Text>{t("settings_wecom_duplicate_risk")}</Text></If>
            <If when={task().resend}>
              {(retry) => (
                <View class="gap-1">
                  <If when={confirmResend() === retry().final} else={
                    <Button disabled={busy()} onPress={() => confirmResend.set(retry().final)}>{t("settings_wecom_resend")}</Button>
                  }>
                    <Text>{t("settings_wecom_resend_warning") + " · " + retry().destination + " · " + retry().part}</Text>
                    <Button disabled={busy()} onPress={() => {
                      const { final, part } = retry();
                      confirmResend.set("");
                      void control("resend", { task: task().id, final, part });
                    }}>{t("settings_wecom_resend_confirm")}</Button>
                    <Button disabled={busy()} onPress={() => confirmResend.set("")}>{t("settings_wecom_cancel")}</Button>
                  </If>
                </View>
              )}
            </If>
            <If when={["pending", "running", "peer_wait", "approval_wait", "approval_ready"].includes(task().state) || ["pending", "unknown", "attempting"].includes(task().delivery || "")}>
              <Button disabled={busy()} onPress={() => void control("stop", { task: task().id })}>{t("settings_wecom_stop")}</Button>
            </If>
          </View>
        )}
      </Each>
    </View>
  );
}

function ChannelPaneBody(props: { s: SettingsStore }) {
  const s = props.s;
  const managed = () => s.channelManagedItem(s.openChannel());
  // The pane's forms take one field per row; the provider is here because the body is built
  // before the frame around it.
  return (
    <InSidePane.Provider value={true}>
    <View class="gap-4">
      <Each of={s.openChannel() ? [s.openChannel()] : []} key={(id) => id}>
        {(id) => (
          <View class="gap-4">
            <Each of={CHANNEL_FIELDS[id()]?.fields || []}>{(field) => <ChannelField s={s} channel={untracked(id)} field={field()} />}</Each>
          </View>
        )}
      </Each>
      {/* Kept mounted while another channel (or none) is open, so a draft here is not lost. */}
      <Each of={CHANNEL_TRIGGER_CONFIG_GROUPS as ConfigGroup[]} key={(group) => group.id}>
        {(group) => (
          <View class={s.openChannel() === group().id ? "min-w-0" : "hidden opacity-0"} testID={`settings-channel-trigger-${group().id}`}>
            <ConfigSettingsPanel
              groups={[group()]}
              values={s.consoleConfigValues()}
              fieldStates={s.consoleFieldStates()}
              loading={s.consoleLoading()}
              saving={s.consoleSaving() && s.consoleSavingTarget() === "config"}
              hiddenPaths={s.channelTriggerHiddenPaths(group().id)}
              embedded
              hideSingleGroupHeading
              saveScope="console"
              onSave={(update) => void s.saveConfigSettings("console", update)}
            />
          </View>
        )}
      </Each>
      <If when={managed()}>
        {(item) => (
          <View class="border-t border-line-soft">
            <SettingToggleRow
              first
              title={t("settings_channel_run_in_console")}
              note={t(item().noteKey)}
              checked={!!s.state.managedRuntimes[s.openChannel()]}
              disabled={s.consoleLoading() || s.consoleSaving()}
              onChange={(checked) => s.setManagedRuntimeEnabled(untracked(s.openChannel), checked)}
              testID="settings-channel-run-in-console"
            />
          </View>
        )}
      </If>
    </View>
    </InSidePane.Provider>
  );
}

function ChannelPaneHeader(props: { s: SettingsStore }) {
  const s = props.s;
  const id = () => s.openChannel();
  return (
    <PaneHead
      actions={
        <>
          <DropdownMenu
            disabled={s.consoleLoading() || s.consoleSaving()}
            trigger={<MenuIconTrigger label={t("todo_action_more")} testID="settings-channel-menu" />}
            items={s.channelActionMenuItems(id())}
            testID="settings-channel-menu"
          />
          <Button variant="plain" size="xs" iconOnly icon="PhX" title={t("settings_channel_close")} onPress={() => s.closeChannelPane()} testID="settings-channel-close" />
        </>
      }
    />
  );
}

/** The open channel's pane: a drawer from the right, on wide windows as on phones. */
export function ChannelPane(props: { s: SettingsStore }) {
  const s = props.s;
  const open = () => Boolean(s.openChannel());
  const frame = (body: JSX.Element) => (
    <InSidePane.Provider value={true}>
    <View class="flex-1" testID="settings-channel-pane" accessibilityLabel={t(s.openChannelTitleKey())}>
      <ChannelPaneHeader s={s} />
      <Scroll class="flex-1" contentClass={`gap-4 px-4 pt-4 ${s.saveBarVisible() ? "pb-[88px]" : "pb-6"}`} scrollbar={SCROLLBAR}>
        {body}
      </Scroll>
    </View>
    </InSidePane.Provider>
  );
  return (
    <SidePane open={open()} onClose={() => s.closeChannelPane()} label={t(s.openChannelTitleKey())}>
      {frame(<ChannelPaneBody s={s} />)}
    </SidePane>
  );
}
