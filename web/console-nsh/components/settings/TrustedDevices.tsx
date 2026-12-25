import { signal, Text, View } from "nsh";
import { apiFetch, authState, fetchConsoleAuthConfig } from "../../lib/core/context.js";
import { logOut } from "../../lib/logout";
import { Button } from "../ui";

interface Device { id: string; created_at: string; last_used: string; current: boolean; trusted?: boolean; trust_expires_at?: string }

// Older servers and Hui sessions list just scoped grants. Identified clients
// get all devices: screen-lock trust has a deadline, a Hui pairing has none.
// Never offer to revoke an ordinary login as if it were a paired Hui phone.
function pairedPhones(result: { managed?: boolean; items: Device[] }) {
  return result.items.filter((item) => result.managed === undefined || (item.trusted === true && item.trust_expires_at === ""));
}

export function TrustedDevices() {
  const supported = signal(false);
  const devices = signal<Device[]>([]);
  const message = signal("");
  const busy = signal(false);
  const confirm = signal("");
  void fetchConsoleAuthConfig().then((cfg) => supported.set(cfg?.device_trust === true)).catch(() => {});
  async function update(device?: Device) {
    if (busy()) return;
    if (device && confirm() !== device.id) { confirm.set(device.id); return; }
    confirm.set(""); busy.set(true); message.set("");
    const sent = authState.token;
    try {
      if (device) {
        await apiFetch("/auth/devices/revoke", { method: "POST", body: { id: device.id } });
        if (device.current && sent === authState.token) { await logOut(); return; }
      }
      const result = await apiFetch("/auth/devices");
      if (sent !== authState.token) return;
      const phones = pairedPhones(result);
      devices.set(phones);
      message.set(phones.length ? "" : "No trusted devices.");
    } catch { message.set("Could not confirm device status. Retry when connected."); }
    finally { busy.set(false); }
  }
  return (
    <If when={supported()}>
      <View class="gap-2 py-3 border-t border-line-soft">
        <Button variant="outlined" label="Trusted devices" testID="trusted-devices" disabled={busy()} onPress={() => void update()} />
        <Each of={devices()} key={(device) => device.id}>
          {(device) => (
            <View class="gap-1">
              <Text class="text-sm text-(--text-sm) text-foreground">{`Morph Hui · ${device().id.slice(0,8)}${device().current ? " · This phone" : ""}`}</Text>
              <Text class="text-xs text-(--text-xs) text-subtle">{`Added ${device().created_at} · Last sign-in ${device().last_used}`}</Text>
              <Button variant="outlined" label={confirm() === device().id ? "Confirm revoke and sign out" : "Revoke"}
                testID={`revoke-${device().id.slice(0,8)}`} disabled={busy()} onPress={() => void update(device())} />
            </View>
          )}
        </Each>
        <If when={message()}><Text role="alert" class="text-sm text-(--text-sm) text-subtle">{message()}</Text></If>
      </View>
    </If>
  );
}
