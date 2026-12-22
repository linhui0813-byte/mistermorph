// Channels: a tile per channel (configured first), and the channel's settings in a pane at the
// right (a sheet on phones). Closing the pane keeps the draft: it stays in the save bar, and the
// tile shows it is unsaved.
import type { JSX } from "nsh";
import { batch, cleanup, computed, effect, Image, Scroll, signal, Text, untracked, View, windowSize } from "nsh";
import { Button as BaseButton } from "nsh/base";
import { endpointApiFetch } from "../../../lib/core/context.js";
import { endpointRoutePath } from "../../../lib/core/endpoint-routes.js";
import { buildConfigUpdate, createConfigDraft } from "../../../lib/core/config-fields.js";
import { CHANNEL_TRIGGER_CONFIG_GROUPS } from "../../../lib/core/config-field-groups.js";
import { navigate } from "../../../lib/router";
import { Button, DropdownMenu, Icon, Kicker, MenuIconTrigger, SelectField, SidePane, SidePaneClose, TextField } from "../../../components/ui";
import { SCROLLBAR } from "../../../components/motion";
import {
  ConfigSettingsPanel,
  SettingsSaveRegistryContext,
  type ConfigGroup,
  type ConfigPanelState,
  type ConfigUpdate,
} from "../../../components/settings/ConfigSettingsPanel";
import { EnvManagedField } from "../../../components/settings/EnvManagedField";
import { PluginConfigSection } from "../../../components/settings/PluginConfigSection";
import { InSidePane } from "../../../components/settings/SettingFields";
import { SecretInput } from "../../../components/settings/SecretInput";
import { WeChatLoginPanel, XLoginPanel } from "../../../components/settings/ChannelLoginPanels";
import { WorkspaceDirPickerDialog } from "../../../components/shared/WorkspaceDirPickerDialog";
import { DirtyDot, PaneHead, SettingField, SettingsCard, SettingToggleRow } from "../../../components/settings-page/parts";
import { copyText } from "../../../lib/platform";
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
function ChannelTile(props: {
  s: SettingsStore;
  item: {
    id: string;
    titleKey: string;
    title?: string;
    iconDataUrl?: string;
    isPlugin?: boolean;
    configured: boolean;
    running: boolean;
    dirty: boolean;
  };
}) {
  const s = props.s;
  const hovered = signal(false);
  const active = () => s.openChannel() === props.item.id;
  const lit = () => props.item.configured || hovered();
  const phone = () => isMobile();
  const label = () => props.item.title || t(props.item.titleKey);
  const imageSrc = () => (props.item.iconDataUrl ? props.item.iconDataUrl : CHANNEL_LOGOS[props.item.id]);
  return (
    <View class={phone() ? "min-w-0" : ""} onMouseEnter={() => hovered.set(true)} onMouseLeave={() => hovered.set(false)}>
      <BaseButton
        onPress={() => s.openChannelPane(props.item.id)}
        selected={active()}
        accessibilityLabel={label()}
        testID={`settings-channel-${props.item.id}`}
        class={`${phone() ? "w-full gap-1.5 p-2" : "size-36 gap-2.5 p-3"} items-center justify-center overflow-hidden ${CARD_CORNERS} border bg-card transition-colors duration-120 focus:outline-2 focus:outline-blue ${
          active() || hovered() ? "border-blue/45" : "border-line"
        }`}
        style={phone() ? { aspectRatio: 1 } : undefined}
      >
        <If
          when={Boolean(imageSrc())}
          else={
            <View
              accessibilityElementsHidden
              testID={`settings-channel-${props.item.id}-logo`}
              class="items-center justify-center overflow-hidden"
              style={{
                ...(phone() ? { width: "44%", maxWidth: 44, maxHeight: 44, aspectRatio: 1 } : { width: 44, height: 44 }),
                opacity: props.item.configured ? 1 : hovered() ? 0.8 : 0.45,
              }}
            >
              <Icon name="PhPuzzlePiece" size={28} class={lit() ? "text-foreground" : "text-subtle"} />
            </View>
          }
        >
          <Image
            src={imageSrc()}
            accessibilityElementsHidden
            testID={`settings-channel-${props.item.id}-logo`}
            class={`overflow-hidden ${lit() ? "" : "grayscale"}`}
            style={{
              ...(phone() ? { width: "44%", maxWidth: 44, maxHeight: 44, aspectRatio: 1 } : { width: 44, height: 44 }),
              opacity: props.item.configured ? 1 : hovered() ? 0.8 : 0.45,
            }}
          />
        </If>
        <Text
          testID={`settings-channel-${props.item.id}-name`}
          class="max-w-full text-center text-xs text-(--text-xs) leading-(--leading-16-2) text-subtle"
          style={phone() ? { numberOfLines: 2 } : undefined}
        >
          {label()}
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
      <View class="flex-row items-center pt-1">
        <Button
          variant="outlined"
          size="xs"
          label={t("settings_plugins_add")}
          testID="settings-channels-add-plugin"
          onPress={() => navigate(endpointRoutePath(s.settingsEndpointRef(), "/settings/plugins"))}
        />
      </View>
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
type BoardAlert = { repo: string; label: string; revision: string; enabled: boolean; reason: string };
type WeComStatus = {
  delivery_check?: { state: string; revision: string };
  factory_boards?: BoardAlert[];
  task_alerts?: { enabled: boolean; revision: string; reason: string };
  factory_alerts?: { enabled: boolean; revision: string; reason: string };

  connection: string;
  candidate?: WeComCandidate;
  persistent_console?: { enabled: boolean; revision: string; paused?: boolean };
  memory?: { bot: string; organization: string; user: string; enabled: boolean; revision: string };
  freshness_verified?: boolean;
  confirmed_chat?: boolean;
  confirmed_owner?: boolean;
  hands_free?: boolean;
  web_shortcuts?: boolean;
  hands_free_mac?: boolean;
  hands_free_files?: boolean;
  delayed_delivery?: boolean;
  owner_access?: { workspace: string; commands: boolean; peers: string[] };
  job_target?: string;
  bound?: boolean;
  approvals?: { id: string; tool: string; summary: string }[];
  tasks?: { id: string; state: string; delivery?: string; duplicate_risk?: boolean;
    resend?: { final: string; part: number; destination: string } }[];
};

// An old server, partial response or unresolved policy is not an all-off policy.
function ownerAccess(view: WeComStatus) {
  const a = view.owner_access;
  if (!view.confirmed_owner || !a || typeof view.delayed_delivery !== "boolean" ||
      typeof a.workspace !== "string" || typeof a.commands !== "boolean" ||
      !Array.isArray(a.peers) || !a.peers.every((name) => typeof name === "string" && name.length > 0) ||
      (view.hands_free !== undefined && typeof view.hands_free !== "boolean") ||
      (view.hands_free_files !== undefined && typeof view.hands_free_files !== "boolean") ||
      (view.web_shortcuts !== undefined && typeof view.web_shortcuts !== "boolean") ||
      (view.web_shortcuts && !view.hands_free) ||
      (view.hands_free_mac !== undefined && typeof view.hands_free_mac !== "boolean") ||
      (view.hands_free_mac && !view.hands_free) || (view.hands_free_files && !view.hands_free_mac) ||
      (view.hands_free && (typeof view.hands_free_mac !== "boolean" || typeof view.hands_free_files !== "boolean" ||
        view.delayed_delivery || view.confirmed_chat ||
        view.freshness_verified || !!a.workspace || a.commands || a.peers.length)) ||
      (a.commands && !a.workspace) || (!view.delayed_delivery && (a.commands || a.peers.length))) return undefined;
  return a;
}

function WeComDetailRow(props: { label: string; value: string; mono?: boolean; testID?: string }) {
  return (
    <View class="gap-0.5" testID={props.testID}>
      <Text class="text-xs text-(--text-xs) text-muted-foreground">{props.label}</Text>
      <View selectable>
        <Text class={`${props.mono ? "font-mono " : ""}text-xs text-(--text-xs) text-foreground`}>{props.value}</Text>
      </View>
    </View>
  );
}

type WeComConfigState = ConfigPanelState & { groups: ConfigGroup[] };

// Kept at ChannelPane scope (outside SidePane, which unmounts on close) so WeCom's wecom.*
// draft and save-bar registration survive closing the pane until save or discard.
function createWeComConfigState(s: SettingsStore): WeComConfigState {
  const groups: ConfigGroup[] = [
    {
      id: "wecom",
      title: t("settings_wecom_title"),
      fields: [
        { path: "wecom.confirmed_chat", type: "bool", label: t("settings_wecom_confirmed_chat"), note: t("settings_wecom_confirmed_note") },
        { path: "wecom.confirmed_owner", type: "bool", label: t("settings_wecom_owner"), note: t("settings_wecom_owner_note") },
        { path: "wecom.hands_free", type: "bool", label: t("settings_wecom_shortcuts"), note: t("settings_wecom_shortcuts_note") + " " + t("settings_wecom_shortcut_scope") },
        { path: "wecom.web_shortcuts", type: "bool", dependsOn: "wecom.hands_free", label: t("settings_wecom_web"), note: t("settings_wecom_shortcut_prefix") + " " + t("settings_wecom_web_note") },
        { path: "wecom.hands_free_files", type: "bool", label: t("settings_wecom_previews"), note: t("settings_wecom_shortcut_prefix") + " " + t("settings_wecom_previews_note") },
        { path: "wecom.bot_id", type: "string", label: t("settings_wecom_bot_id"), placeholder: "BOT_ID" },
        { path: "wecom.bot_secret", type: "string", label: t("settings_wecom_bot_secret"), secret: true, writeOnly: true },
      ],
    },
  ];
  const fields = groups[0].fields;
  const draft = signal<Record<string, any>>({});
  const original = signal<Record<string, any>>({});
  const reset = signal<Record<string, boolean>>({});
  const validationError = signal("");

  const replaceDraft = () => {
    const next = createConfigDraft({ ...(s.consoleConfigValues() || {}) }, fields);
    batch(() => {
      draft.set(next);
      original.set({ ...next });
      reset.set({});
      validationError.set("");
    });
  };

  effect(() => {
    void s.consoleConfigValues();
    untracked(replaceDraft);
  });

  const dirty = computed(() => {
    if (Object.values(reset()).some(Boolean)) return true;
    const current = draft();
    const saved = original();
    return fields.some((field) => !Object.is(current[field.path], saved[field.path]));
  });

  const collectUpdate = (): ConfigUpdate | null => {
    if (!untracked(dirty)) return null;
    try {
      const update = buildConfigUpdate(
        untracked(draft),
        untracked(original),
        Object.keys(untracked(reset)).filter((path) => untracked(reset)[path]),
        fields,
      ) as ConfigUpdate;
      validationError.set("");
      return update;
    } catch (error: any) {
      validationError.set(error?.message || "Invalid setting");
      throw error;
    }
  };

  const registry = SettingsSaveRegistryContext();
  if (registry) {
    const key = "config-panel-wecom";
    registry.register({
      key,
      scope: "console",
      label: () => groups[0].title || "Settings",
      dirty: () => dirty(),
      collectUpdate,
      discard: replaceDraft,
    });
    cleanup(() => registry.unregister(key));
  }

  return { groups, draft, original, reset, validationError };
}

function WeComConfigPanel(props: { s: SettingsStore; state: WeComConfigState }) {
  const s = props.s;
  return (
    <ConfigSettingsPanel
      groups={props.state.groups}
      state={props.state}
      values={s.consoleConfigValues()}
      fieldStates={s.consoleFieldStates()}
      loading={s.consoleLoading()}
      saving={s.consoleSaving() && (s.consoleSavingTarget() === "config" || s.consoleSavingTarget() === "multiple")}
      embedded
      hideSingleGroupHeading
      saveScope="console"
      onSave={(update) => void s.saveConfigSettings("console", update)}
    />
  );
}

function WeComPanel(props: { s: SettingsStore }) {
  const s = props.s;
  const status = signal<WeComStatus>({ connection: "disabled" });
  const direct = () => status().persistent_console?.enabled === true;
  const grantsKnown = () => status().confirmed_owner ? !!ownerAccess(status()) :
    !status().web_shortcuts && !status().hands_free && !status().hands_free_mac && !status().hands_free_files;
  const statusFailed = signal(false);
  const code = signal("");
  const copied = signal(false);
  const busy = signal(false);
  const errorText = signal("");
  const job = signal("");
  const confirmResend = signal("");

  let copyTimer: ReturnType<typeof setTimeout> | null = null;
  cleanup(() => {
    if (copyTimer) clearTimeout(copyTimer);
    copyTimer = null;
  });

  function copyPairingCommand() {
    const command = "/pair " + untracked(code);
    if (!untracked(code)) return;
    void Promise.resolve(copyText(command))
      .then(() => {
        copied.set(true);
        if (copyTimer) clearTimeout(copyTimer);
        copyTimer = setTimeout(() => copied.set(false), 2000);
      })
      .catch((err) => {
        console.warn("failed to copy WeCom pairing code:", (err as Error)?.message || err);
      });
  }

  // Remount the form (including its unchecked switches) whenever a grant,
  // candidate or endpoint changes. Never derive web consent from chat consent.
  const pairingKey = () => {
    const view = status();
    const c = view.candidate;
    if (view.connection !== "awaiting_confirmation" || !c?.id || !grantsKnown() || statusFailed()) return "";
    return JSON.stringify([s.settingsEndpointRef(), c.id, c.bot, c.organization, c.user,
      view.confirmed_owner, view.confirmed_chat, view.hands_free, view.hands_free_mac, view.hands_free_files, view.web_shortcuts]);
  };
  function PairingForm(props: { identity: string }) {
    const identity = untracked(() => props.identity);
    const view = untracked(status);
    const candidate = view.candidate!;
    const chat = signal(false);
    const web = signal(false);
    const current = () => !busy() && identity === pairingKey();
    const canConfirm = () => current() && (!view.hands_free || chat()) && (!view.web_shortcuts || web());
    function confirm() {
      if (!canConfirm()) return;
      const fields: Record<string, unknown> = { candidate };
      if (view.hands_free && chat()) fields.accept_undated_chat = true;
      if (view.web_shortcuts && web()) fields.accept_web_shortcuts = true;
      chat.set(false);
      web.set(false);
      void control("confirm", fields);
    }
    return (
      <View class="gap-2">
        <WeComDetailRow label={t("settings_wecom_bot_id")} value={candidate.bot} mono />
        <WeComDetailRow label={t("settings_wecom_organization")} value={candidate.organization || t("settings_wecom_bot_scope")} />
        <WeComDetailRow label={t("settings_wecom_user")} value={candidate.user} mono />
        <If when={view.hands_free}>
          <SettingToggleRow
            testID="settings-wecom-accept-undated"
            title={t("settings_wecom_accept_undated")}
            note={t("settings_wecom_undated_warning")}
            checked={chat()}
            disabled={!current()}
            onChange={(checked) => { if (current()) chat.set(checked); }}
          />
        </If>
        <If when={view.web_shortcuts}>
          <SettingToggleRow
            testID="settings-wecom-accept-web"
            title={t("settings_wecom_accept_web")}
            note={t("settings_wecom_web_warning")}
            checked={web()}
            disabled={!current()}
            onChange={(checked) => { if (current()) web.set(checked); }}
          />
        </If>
        <Button testID="settings-wecom-confirm" label={t("settings_wecom_confirm")} wrap disabled={!canConfirm()} onPress={confirm} />
      </View>
    );
  }
  // A refreshed or replaced binding must not inherit a click on a stale row.
  const memoryKey = () => {
    const view = status();
    const m = view.memory;
    // An incomplete owner policy must never permit an enable. The signed-in
    // owner can still turn off an existing, paused permission.
    const paused = view.persistent_console?.paused === true && view.persistent_console.enabled === true && m?.enabled === true;
    if (statusFailed() || !view.bound || !view.hands_free || (!paused && !ownerAccess(view)) ||
        !m || typeof m.enabled !== "boolean" || !m.revision || !m.bot || !m.user ||
        typeof m.organization !== "string" || (!m.enabled && view.connection !== "ready")) return "";
    return JSON.stringify([s.settingsEndpointRef(), m, view.persistent_console]);
  };
  function MemoryForm(props: { identity: string }) {
    const identity = untracked(() => props.identity);
    const m = untracked(status).memory!;
    const session = untracked(status).persistent_console;
    const full = session?.enabled === true;
    return (
      <View class="gap-2">
        <Text>{t("settings_wecom_bot_id") + " · " + m.bot}</Text>
        <Text>{t("settings_wecom_organization") + " · " + (m.organization || t("settings_wecom_bot_scope"))}</Text>
        <Text>{t("settings_wecom_user") + " · " + m.user}</Text>
        <SettingToggleRow testID="settings-wecom-memory" title={t("settings_wecom_memory")}
          note={t(full && session?.paused ? "settings_wecom_console_paused" : full ? "settings_wecom_console_active" : "settings_wecom_memory_note")} checked={m.enabled} disabled={full || busy() || identity !== memoryKey()}
          onChange={(checked) => {
            if (!full && identity === memoryKey() && checked !== m.enabled) {
              void control(checked ? "enable_memory" : "disable_memory", { memory_revision: m.revision });
            }
          }} />
        <If when={m.enabled && !!session && typeof session.enabled === "boolean" && !!session.revision}>
          <SettingToggleRow testID="settings-wecom-console" title={t("settings_wecom_console")}
            note={t("settings_wecom_console_note")} checked={full} disabled={busy() || identity !== memoryKey() || (!full && status().connection !== "ready")}
            onChange={(checked) => {
              if (session && identity === memoryKey() && checked !== full && (!checked || status().connection === "ready")) {
                void control(checked ? "enable_persistent_console" : "disable_console", { console_revision: session.revision });
              }
            }} />
        </If>
      </View>
    );
  }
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
    if (["transport", "authorization", "disconnected", "source", "verification", "legacy"].includes(a.reason)) return a.reason;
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
  const deliveryKey = () => JSON.stringify([statusEndpoint(), status().bound, status().delivery_check]);
  const currentEndpoint = () => !statusFailed() && statusEndpoint() === s.settingsEndpointRef() && status().bound === true;
  function DeliveryCheck(props: { identity: string }) {
    const identity = untracked(() => props.identity);
    const check = untracked(status).delivery_check!;
    const receipt = signal("");
    const valid = () => currentEndpoint() && !busy() && grantsKnown() && status().connection === "ready" &&
      identity === deliveryKey() && typeof check.revision === "string" && !!check.revision.trim();
    const state = ["transport", "authorization", "disconnected", "test", "awaiting", "uncertain", "confirm", "verified", "rejected"].includes(check.state) ? check.state : "unknown";
    return (
      <View class="gap-2">
        <Text testID="settings-wecom-check-status">{t("settings_wecom_factory_" + (currentEndpoint() ? state : "unknown"))}</Text>
        <If when={state === "test"}>
          <Button variant="outlined" testID="settings-wecom-check-send" label={t("settings_wecom_check_send")} wrap
            disabled={!valid()} onPress={() => { if (valid()) void control("check_private_delivery", { factory_revision: check.revision }); }} />
        </If>
        <If when={state === "confirm"}>
          <TextField value={receipt()} onChange={(v) => receipt.set(v)} accessibilityLabel={t("settings_wecom_factory_confirm")}
            testID="settings-wecom-check-code" />
          <Button variant="outlined" testID="settings-wecom-check-confirm" label={t("settings_wecom_check_confirm")} wrap
            disabled={!valid() || !/^[0-9]{6}$/.test(receipt())} onPress={() => {
              if (valid() && /^[0-9]{6}$/.test(receipt())) void control("confirm_private_delivery", { factory_revision: check.revision, check_code: receipt() });
            }} />
        </If>
      </View>
    );
  }
  const boards = () => Array.isArray(status().factory_boards) ? status().factory_boards!.filter(b =>
    b && typeof b.repo === "string" && /^[a-z0-9][a-z0-9-]{0,38}\/[a-z0-9][a-z0-9.-]{0,99}$/.test(b.repo) && typeof b.label === "string") : [];
  const boardKey = (board: BoardAlert) => JSON.stringify([deliveryKey(), board]);
  function BoardAlerts(props: { board: BoardAlert }) {
    const board = untracked(() => props.board);
    const identity = untracked(() => boardKey(board));
    const enabled = board.enabled === true;
    const reason = ["transport", "authorization", "disconnected", "source", "verification", "legacy", "ready", "awaiting", "accepted", "uncertain", "rejected", "full", "retrying", "oversized"].includes(board.reason) ? board.reason : "unknown";
    const valid = () => currentEndpoint() && typeof board.revision === "string" && !!board.revision.trim() &&
      typeof board.enabled === "boolean" && boards().filter(b => b.repo === board.repo).length === 1 &&
      boards().some(b => boardKey(b) === identity);
    const canChange = () => !busy() && valid() && (enabled || (grantsKnown() && status().connection === "ready" &&
      status().delivery_check?.state === "verified" && (reason === "ready" || reason === "source")));
    return (
      <View class="gap-2">
        <SettingToggleRow testID={"settings-wecom-board-" + board.repo.split("/")[1]} title={t("settings_wecom_factory_alerts") + " · " + board.label}
          note={board.repo + " · " + t("settings_wecom_board_scope")} checked={enabled} disabled={!canChange()}
          onChange={(checked) => {
            if (canChange() && checked !== enabled) void control(checked ? "enable_board_alerts" : "disable_board_alerts", { board_repo: board.repo, factory_revision: board.revision });
          }} />
        <Text>{t("settings_wecom_factory_" + (valid() ? reason : "unknown"))}</Text>
        <If when={enabled && ["uncertain", "rejected", "full", "source"].includes(reason)}><Text testID={"settings-wecom-board-recovery-" + board.repo.split("/")[1]}>{t("settings_wecom_factory_recovery")}</Text></If>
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
      if (view.connection !== "unpaired" || !grantsKnown()) {
        code.set("");
        copied.set(false);
      }
    } catch (err) {
      console.warn("failed to refresh WeCom status:", (err as Error)?.message || err);
      if (version !== refreshVersion) return;
      statusFailed.set(true);
      status.set({ connection: "disabled" });
      code.set("");
      copied.set(false);
    }
  }

  async function control(action: string, fields: Record<string, unknown> = {}) {
    if (busy()) return;
    if ((statusFailed() || !grantsKnown()) && ["pair", "confirm", "approve", "enable_persistent_console", "enable_task_alerts", "enable_factory_alerts", "check_private_delivery", "confirm_private_delivery", "enable_board_alerts"].includes(action)) return;
    busy.set(true);
    code.set("");
    copied.set(false);
    errorText.set("");
    try {
      const result: any = await endpointApiFetch(s.settingsEndpointRef(), "/settings/wecom", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ action, ...fields }),
      });
      if (action === "pair") code.set(result.code || "");
      await refresh();
    } catch (err) {
      console.warn("WeCom control failed:", action, (err as Error)?.message || err);
      errorText.set((err as Error)?.message || t("settings_wecom_control_error"));
      if (action.endsWith("_alerts") || action.endsWith("_delivery")) await refresh();
    } finally {
      busy.set(false);
    }
  }

  effect(() => {
    if (s.openChannel() !== "wecom") return;
    void refresh();
    const timer = setInterval(() => void refresh(), 2500);
    cleanup(() => {
      clearInterval(timer);
      refreshVersion++;
    });
  });

  const canPair = () => status().connection === "unpaired" && !status().bound && !statusFailed() && grantsKnown() &&
    (status().freshness_verified || status().confirmed_chat || status().confirmed_owner);
  const showError = () => statusFailed() || Boolean(errorText());

  return (
    <View class="gap-4">
      <SettingsCard
        title={t("uig_colors_status")}
        actions={
          <If when={status().connection === "credentials_rejected" || status().connection === "displaced"}>
            <Button
              variant="plain"
              size="xs"
              label={t("settings_wecom_reconnect")}
              disabled={busy()}
              onPress={() => void control("reconnect")}
            />
          </If>
        }
      >
        <View class="gap-2.5">
          <If when={!statusFailed()}>
            <Text class="text-sm text-(--text-sm) font-medium text-foreground" testID="settings-wecom-status">
              {t("settings_wecom_state_" + status().connection)}
            </Text>
          </If>
          <If when={showError()}>
            <Text class="text-xs text-(--text-xs) text-danger" role="alert" testID="settings-wecom-error">
              {errorText() || t("settings_wecom_control_error")}
            </Text>
          </If>
          <If when={status().confirmed_chat}>
            <Text class="text-xs text-(--text-xs) text-muted-foreground" testID="settings-wecom-chat-active">
              {t("settings_wecom_confirmed_active")}
            </Text>
          </If>
          <If when={status().connection === "unpaired" && !status().freshness_verified && !status().confirmed_chat && !status().confirmed_owner}>
            <Text>{t("settings_wecom_pilot_gate")}</Text>
          </If>
          <If when={status().confirmed_owner && !direct()}>
            <Text testID="settings-wecom-owner-active">{t(status().hands_free ? "settings_wecom_shortcuts_active" : "settings_wecom_owner_active")}</Text>
            <If when={ownerAccess(status())} else={
              <Text testID="settings-wecom-access-unknown">{t("settings_wecom_access_unknown")}</Text>
            }>
              {(access) => (
                <View class="gap-1">
                  <If when={status().hands_free} else={
                    <View class="gap-1">
                      <If when={status().delayed_delivery} else={
                        <Text testID="settings-wecom-owner-passive">{t("settings_wecom_owner_passive")}</Text>
                      }>
                        <Text testID="settings-wecom-owner-delayed">{t("settings_wecom_owner_delayed")}</Text>
                      </If>
                      <Text testID="settings-wecom-files">{access().workspace
                        ? t("settings_wecom_files_on") + " · " + access().workspace : t("settings_wecom_files_off")}</Text>
                      <Text testID="settings-wecom-commands">{t(access().commands ? "settings_wecom_commands_on" : "settings_wecom_commands_off")}</Text>
                      <Text testID="settings-wecom-peers">{access().peers.length
                        ? t("settings_wecom_peers_on") + " · " + access().peers.map((name) => "@" + name).join(", ") : t("settings_wecom_peers_off")}</Text>
                    </View>
                  }>
                    <View class="gap-1">
                      <If when={status().hands_free_mac} else={
                        <If when={!status().web_shortcuts}><Text testID="settings-wecom-shortcuts-chat-only">{t("settings_wecom_shortcuts_chat_only")}</Text></If>
                      }>
                        <Text testID="settings-wecom-shortcuts-mac">{t("settings_wecom_shortcuts_mac")}</Text>
                      </If>
                      <If when={status().web_shortcuts}><Text testID="settings-wecom-web-active">{t("settings_wecom_web_note")}</Text></If>
                      <Text testID="settings-wecom-shortcuts-files">{t(status().hands_free_files ? "settings_wecom_previews_note" : "settings_wecom_files_off")}</Text>
                    </View>
                  </If>
                </View>
              )}
            </If>
          </If>
          <If when={canPair()}>
            <View class="flex-row flex-wrap items-center gap-2 pt-1">
              <Button
                variant="primary"
                size="sm"
                testID="settings-wecom-pair"
                label={t("settings_wecom_pair")}
                loading={busy()}
                disabled={busy()}
                onPress={() => void control("pair")}
              />
            </View>
          </If>
          <If when={code() && grantsKnown() && status().connection === "unpaired"}>
            <SettingField label={t("settings_wecom_pair")} note={t("settings_wecom_pair_instruction")}>
              <View class="flex-row items-center gap-2">
                <TextField
                  class="min-w-0 flex-1"
                  value={"/pair " + code()}
                  readonly
                  accessibilityLabel={t("settings_wecom_pair")}
                  testID="settings-wecom-pair-code"
                />
                <Button
                  variant="outlined"
                  size="sm"
                  label={copied() ? t("settings_env_managed_copied") : t("action_copy")}
                  onPress={copyPairingCommand}
                  testID="settings-wecom-pair-copy"
                />
              </View>
            </SettingField>
          </If>
          <If when={status().bound}>
            <View class="flex-row flex-wrap items-center gap-2 border-t border-line-soft pt-3">
              <Button
                variant="plain"
                size="xs"
                label={t("settings_wecom_clear")}
                disabled={busy()}
                onPress={() => void control("clear")}
                testID="settings-wecom-clear"
              />
              <Button
                variant="outlined-danger"
                size="xs"
                label={t("settings_wecom_unpair")}
                disabled={busy()}
                onPress={() => void control("unpair")}
                testID="settings-wecom-unpair"
              />
            </View>
          </If>
        </View>
      </SettingsCard>

      <Each of={pairingKey() ? [pairingKey()] : []} key={(identity) => identity}>
        {(identity) => <PairingForm identity={identity()} />}
      </Each>

      <Each of={memoryKey() ? [memoryKey()] : []} key={(identity) => identity}>
        {(identity) => <MemoryForm identity={identity()} />}
      </Each>
      <Each of={status().delivery_check ? [deliveryKey()] : []} key={(identity) => identity}>
        {(identity) => <DeliveryCheck identity={identity()} />}
      </Each>
      <Each of={boards()} key={(board) => boardKey(board)}>
        {(board) => <BoardAlerts board={board()} />}
      </Each>
      <Each of={status().delivery_check && !status().factory_alerts ? [] : [alertKey("factory")]} key={(identity) => identity}>
        {(identity) => <PrivateAlerts source="factory" identity={identity()} />}
      </Each>
      <Each of={[alertKey("task")]} key={(identity) => identity}>
        {(identity) => <PrivateAlerts source="task" identity={identity()} />}
      </Each>
      <Button testID="settings-wecom-factory-refresh" variant="outlined" label={t("setup_action_refresh")} wrap
        disabled={busy()} onPress={() => void refresh()} />
      <Each of={status().approvals || []} key={(approval) => approval.id}>
        {(approval) => (
          <SettingsCard title={t("settings_wecom_approval") + " · " + approval().tool}>
            <View class="gap-2.5">
              <View selectable>
                <Text class="font-mono text-xs text-(--text-xs) text-foreground">{approval().summary}</Text>
              </View>
              <View class="flex-row flex-wrap items-center gap-2">
                <Button
                  variant="primary"
                  size="xs"
                  label={t("settings_wecom_approve")}
                  disabled={busy()}
                  onPress={() => void control("approve", { approval: approval().id })}
                />
                <Button
                  variant="outlined-danger"
                  size="xs"
                  label={t("settings_wecom_deny")}
                  disabled={busy()}
                  onPress={() => void control("deny", { approval: approval().id })}
                />
              </View>
            </View>
          </SettingsCard>
        )}
      </Each>

      <If when={status().job_target}>
        <SettingField label={t("settings_wecom_reminder_job")} note={t("settings_wecom_reminder_note")}>
          <View class="gap-2">
            <View selectable class="gap-0.5">
              <Text class="font-mono text-xs text-(--text-xs) text-foreground">{status().job_target}</Text>
              <Text class="font-mono text-xs text-(--text-xs) text-muted-foreground">
                {"wecom_user:" + status().job_target?.slice("wecom:".length)}
              </Text>
            </View>
            <View class="flex-row flex-wrap items-center gap-2">
              <TextField
                class="min-w-0 flex-1"
                value={job()}
                onChange={(value) => job.set(value)}
                accessibilityLabel={t("settings_wecom_reminder_job")}
              />
              <Button
                variant="outlined"
                size="sm"
                label={t("settings_wecom_reminder_use")}
                disabled={busy() || !job().trim()}
                onPress={() => void control("target_job", { job: job().trim(), target: status().job_target })}
              />
            </View>
          </View>
        </SettingField>
      </If>

      <Each of={status().tasks || []} key={(task) => task.id}>
        {(task) => (
          <View testID={`settings-wecom-task-${task().id}`} class={`gap-2 ${CARD_CORNERS} border border-line-faint bg-card p-3`}>
            <View class="flex-row flex-wrap items-center justify-between gap-2">
              <View selectable class="min-w-0 shrink">
                <Text class="font-mono text-xs text-(--text-xs) text-foreground">{task().id}</Text>
              </View>
              <Text class="text-xs text-(--text-xs) text-subtle">{t("settings_wecom_task_" + task().state)}</Text>
            </View>
            <If when={task().delivery}>
              <Text class="text-xs text-(--text-xs) text-muted-foreground">{t("settings_wecom_delivery_" + task().delivery)}</Text>
            </If>
            <If when={task().duplicate_risk}>
              <Text class="text-xs text-(--text-xs) text-danger">{t("settings_wecom_duplicate_risk")}</Text>
            </If>
            <View class="flex-row flex-wrap items-center gap-2">
              <If when={task().resend}>
                {(retry) => (
                  <View class="gap-1.5">
                    <If
                      when={confirmResend() === retry().final}
                      else={
                        <Button
                          variant="plain"
                          size="xs"
                          label={t("settings_wecom_resend")}
                          disabled={busy()}
                          onPress={() => confirmResend.set(retry().final)}
                        />
                      }
                    >
                      <Text class="text-xs text-(--text-xs) text-muted-foreground">
                        {t("settings_wecom_resend_warning") + " · " + retry().destination + " · " + retry().part}
                      </Text>
                      <View class="flex-row flex-wrap items-center gap-2">
                        <Button
                          variant="primary"
                          size="xs"
                          label={t("settings_wecom_resend_confirm")}
                          disabled={busy()}
                          onPress={() => {
                            const { final, part } = retry();
                            confirmResend.set("");
                            void control("resend", { task: task().id, final, part });
                          }}
                        />
                        <Button
                          variant="plain"
                          size="xs"
                          label={t("settings_wecom_cancel")}
                          disabled={busy()}
                          onPress={() => confirmResend.set("")}
                        />
                      </View>
                    </If>
                  </View>
                )}
              </If>
              <If
                when={
                  ["pending", "running", "peer_wait", "approval_wait", "approval_ready"].includes(task().state) ||
                  ["pending", "unknown", "attempting"].includes(task().delivery || "")
                }
              >
                <Button
                  variant="outlined-danger"
                  size="xs"
                  label={t("settings_wecom_stop")}
                  disabled={busy()}
                  onPress={() => void control("stop", { task: task().id })}
                />
              </If>
            </View>
          </View>
        )}
      </Each>
    </View>
  );
}

function ChannelPaneBody(props: { s: SettingsStore; wecomConfig: WeComConfigState }) {
  const s = props.s;
  const managed = () => s.channelManagedItem(s.openChannel());
  const pluginItem = () => s.openPluginChannel();
  const dirPickerOpen = signal(false);
  const dirPickerTarget = signal<{ initial: string; apply: (dir: string) => void } | null>(null);
  // The pane's forms take one field per row; the provider is here because the body is built
  // before the frame around it.
  return (
    <InSidePane.Provider value={true}>
    <View class="gap-4">
      <If when={pluginItem()}>
        {(plugin) => (
          <View class="gap-4" testID={`settings-channel-plugin-${plugin().channel?.id || plugin().name}`}>
            <If when={Boolean(plugin().description)}>
              <Text class="text-xs text-(--text-xs) leading-(--leading-18) text-muted-foreground">{plugin().description}</Text>
            </If>
            <If when={plugin().enabled === false}>
              <View class="border-b border-line-soft pb-2">
                <SettingToggleRow
                  first
                  title={plugin().name}
                  note={t("settings_plugins_title")}
                  checked={plugin().enabled !== false}
                  disabled={s.pluginChannelWorking() || s.consoleLoading() || s.consoleSaving()}
                  onChange={(checked) => void s.setPluginChannelEnabled(plugin().name, checked)}
                  testID="settings-channel-plugin-enable"
                />
              </View>
            </If>
            <If when={(plugin().config_fields?.length || 0) > 0}>
              <PluginConfigSection
                pluginName={plugin().name}
                fields={plugin().config_fields || []}
                values={plugin().config}
                secrets={plugin().config_secrets}
                disabled={s.pluginChannelWorking() || s.consoleLoading() || s.consoleSaving()}
                error={s.pluginChannelConfigError()}
                onBrowsePath={(_key, current, apply) => {
                  dirPickerTarget.set({ initial: current, apply });
                  dirPickerOpen.set(true);
                }}
                onSave={(name, payload) => s.savePluginChannelConfig(name, payload)}
              />
            </If>
          </View>
        )}
      </If>
      <If when={s.openChannel() === "wecom"}>
        <View class="min-w-0" testID="settings-channel-wecom-config">
          <WeComConfigPanel s={s} state={props.wecomConfig} />
        </View>
      </If>
      <Each of={s.openChannel() && !pluginItem() ? [s.openChannel()] : []} key={(id) => id}>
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
              note={item().noteKey ? t(item().noteKey) : undefined}
              checked={s.isManagedRuntimeEnabled(s.openChannel())}
              disabled={s.consoleLoading() || s.consoleSaving()}
              onChange={(checked) => s.setManagedRuntimeEnabled(untracked(s.openChannel), checked)}
              testID="settings-channel-run-in-console"
            />
          </View>
        )}
      </If>
      <WorkspaceDirPickerDialog
        open={dirPickerOpen()}
        endpointRef={s.settingsEndpointRef()}
        initialDir={dirPickerTarget()?.initial || ""}
        onClose={() => {
          batch(() => {
            dirPickerOpen.set(false);
            dirPickerTarget.set(null);
          });
        }}
        onConfirm={(dir) => {
          const target = untracked(dirPickerTarget);
          batch(() => {
            dirPickerOpen.set(false);
            dirPickerTarget.set(null);
          });
          target?.apply(dir);
        }}
      />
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
          <SidePaneClose title={t("settings_channel_close")} onPress={() => s.closeChannelPane()} testID="settings-channel-close" />
        </>
      }
    />
  );
}

/** The open channel's pane: a drawer from the right, on wide windows as on phones. */
export function ChannelPane(props: { s: SettingsStore }) {
  const s = props.s;
  const wecomConfig = createWeComConfigState(s);
  const open = () => Boolean(s.openChannel());
  const frame = (body: JSX.Element) => (
    <InSidePane.Provider value={true}>
    <View class="flex-1" testID="settings-channel-pane" accessibilityLabel={s.openChannelLabel()}>
      <ChannelPaneHeader s={s} />
      <Scroll class="flex-1" contentClass={`gap-4 px-4 pt-4 ${s.saveBarVisible() ? "pb-[88px]" : "pb-6"}`} scrollbar={SCROLLBAR}>
        {body}
      </Scroll>
    </View>
    </InSidePane.Provider>
  );
  return (
    <SidePane open={open()} onClose={() => s.closeChannelPane()} label={s.openChannelLabel()}>
      {frame(<ChannelPaneBody s={s} wecomConfig={wecomConfig} />)}
    </SidePane>
  );
}
