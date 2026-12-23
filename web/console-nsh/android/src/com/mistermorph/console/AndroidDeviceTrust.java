package com.mistermorph.console;

import android.app.Activity;
import android.app.KeyguardManager;
import android.content.Context;
import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;
import android.util.AtomicFile;
import com.longbridge.nsh.NshView;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.security.KeyPairGenerator;
import java.security.KeyStore;
import java.security.PrivateKey;
import java.security.spec.ECGenParameterSpec;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.Map;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

/** One process-wide queue across Activity recreation. No device secret, signing
 * primitive or unfiltered server response is exposed to nsh. */
final class AndroidDeviceTrust {
    private static final String STORE = "AndroidKeyStore";
    private static final String PREFIX = "com.mistermorph.console.hui.console.v1.";
    private final ExecutorService worker = Executors.newSingleThreadExecutor();
    private final Context context;
    private String pendingApi = "";
    private String pendingKey = "";

    AndroidDeviceTrust(Context context) { this.context = context.getApplicationContext(); }
    static boolean unlocked(Context c) {
        KeyguardManager lock = c.getSystemService(KeyguardManager.class);
        return lock != null && !lock.isDeviceLocked() && !lock.isKeyguardLocked();
    }
    private static boolean secure(Context c) {
        KeyguardManager lock = c.getSystemService(KeyguardManager.class);
        return lock != null && lock.isDeviceSecure();
    }
    private static void requireUnlocked(Context c) throws IOException {
        if (!unlocked(c)) throw new IOException();
    }
    static KeyStore store() throws Exception {
        KeyStore keys = KeyStore.getInstance(STORE);
        keys.load(null);
        return keys;
    }
    // Per-purpose keys. Deleting the key first makes a stale file useless even
    // if the app dies before the filesystem write. No plaintext fallback.
    static synchronized void save(Context c, String slot, String api, String value) throws Exception {
        AtomicFile file = new AtomicFile(new File(c.getNoBackupFilesDir(), PREFIX + slot));
        String alias = PREFIX + slot;
        KeyStore keys = store();
        if (value == null || value.isEmpty()) {
            keys.deleteEntry(alias);
            file.delete();
            return;
        }
        requireUnlocked(c);
        SecretKey key = (SecretKey) keys.getKey(alias, null);
        if (key == null) {
            KeyGenerator gen = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, STORE);
            gen.init(new KeyGenParameterSpec.Builder(alias, KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                    .setUnlockedDeviceRequired(true)
                    .setKeySize(256).setBlockModes(KeyProperties.BLOCK_MODE_GCM).setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE).build());
            key = gen.generateKey();
        }
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.ENCRYPT_MODE, key);
        cipher.updateAAD(binding(c,slot,api));
        byte[] sealed = cipher.doFinal(value.getBytes(StandardCharsets.UTF_8));
        if (cipher.getIV().length != 12) throw new IOException();
        FileOutputStream out = file.startWrite();
        try {
            out.write(cipher.getIV()); out.write(sealed); file.finishWrite(out);
        } catch (Exception failure) { file.failWrite(out); throw failure; }
    }
    static byte[] binding(Context c, String slot, String api) {
        return (c.getPackageName()+"\nconsole\n"+slot+"\n"+api).getBytes(StandardCharsets.UTF_8);
    }
    static synchronized String load(Context c,String slot,String api) throws Exception {
        AtomicFile file = new AtomicFile(new File(c.getNoBackupFilesDir(), PREFIX + slot));
        if (!file.getBaseFile().exists()) return "";
        requireUnlocked(c);
        byte[] bytes = file.readFully();
        if (bytes.length < 28 || bytes.length > 16384) throw new IOException();
        Cipher cipher = Cipher.getInstance("AES/GCM/NoPadding");
        cipher.init(Cipher.DECRYPT_MODE,store().getKey(PREFIX + slot,null),new GCMParameterSpec(128,Arrays.copyOf(bytes,12)));
        cipher.updateAAD(binding(c,slot,api));
        byte[] clear = cipher.doFinal(bytes,12,bytes.length-12);
        try {
            requireUnlocked(c);
            return new String(clear, StandardCharsets.UTF_8);
        } finally { Arrays.fill(clear, (byte) 0); }
    }
    void attach(Activity activity, NshView view) {
        view.handle("morph.device.support", (data,reply) -> {
            Map<String,Boolean> support = new HashMap<>();
            support.put("storage", true);
            support.put("trust", secure(context));
            reply.resolve(support);
        });
        for (String action : new String[]{"identity","prepare","commit","resume","forget","load","save","clear"}) {
            view.handle("morph.device."+action,(data,reply) -> worker.execute(() -> {
                Object result;
                try { result = run(action,Json.object(data)); }
                catch (DeviceProof.Rejected e) { result = status("rejected"); }
                catch (DeviceProof.Unsupported e) { result = status("unsupported"); }
                catch (DeviceProof.WrongServer | javax.crypto.AEADBadTagException e) { result = status("mismatch"); }
                catch (Exception e) { result = status("retry"); }
                final Object answer = result;
                activity.runOnUiThread(() -> {
                    if (activity.isDestroyed()) return;
                    boolean reading = "identity".equals(action) || "resume".equals(action) || "load".equals(action);
                    reply.resolve(reading && !unlocked(context) ? status("retry") : answer);
                });
            }));
        }
    }
    private static Map<String,String> status(String value) { return Collections.singletonMap("status", value); }
    // There is only one pairing slot. Never treat a locked, unreadable or
    // differently bound identity as permission to send a password. Unlike
    // !File.exists(), notExists also fails closed on an uncertain stat.
    private boolean hasIdentity() throws Exception {
        File dir = context.getNoBackupFilesDir();
        if (dir == null || !dir.isDirectory()) throw new IOException();
        File slot = new File(dir, PREFIX + "identity");
        return !Files.notExists(slot.toPath()) || !Files.notExists(new File(slot + ".bak").toPath())
                || store().containsAlias(PREFIX + "identity");
    }
    private void removeDevice() throws Exception {
        pendingKey = pendingApi = "";
        store().deleteEntry(PREFIX+"sign");
        save(context,"identity","",null);
        if (hasIdentity()) throw new IOException();
    }
    private Object run(String action, Map<?,?> data) throws Exception {
        String api = Json.string(data.get("api"));
        if ("clear".equals(action)) { save(context,"session",api,null); return true; }
        if ("identity".equals(action)) {
            requireUnlocked(context);
            if (api.isEmpty()) throw new IOException();
            return status(hasIdentity() ? "existing" : "none");
        }
        if (api.isEmpty() && !"forget".equals(action)) return status("none");
        if ("load".equals(action)) {
            String raw = load(context,"session",api);
            return raw.isEmpty() ? status("none") : Collections.singletonMap("value",raw);
        }
        if ("save".equals(action)) {
            String raw = Json.string(data.get("value"));
            Map<?,?> fields = Json.object(Json.parseStrict(raw));
            if (!"console".equals(fields.get("account"))) return false;
            save(context,"session",api,raw); return true;
        }
        if ("forget".equals(action)) {
            // Forget locally even if the network, proof or original server is
            // unavailable. Only report confirmation on a verified receipt.
            // An exception clearing a local slot must instead block switching.
            try {
                save(context,"session",api,null);
                AndroidTaskNotifications.forgetCredentials(context);
            } catch (Exception localFailure) {
                removeDevice();
                throw localFailure;
            }
            boolean remote = Boolean.TRUE.equals(data.get("remote"));
            String outcome = "none";
            try {
                if (hasIdentity()) {
                    outcome = "unconfirmed";
                    if (remote && DeviceProof.allowed(api) && "ok".equals(exchange(api,true).get("status"))) {
                        outcome = "ok";
                    }
                }
            } catch (Exception notConfirmed) {
                outcome = "unconfirmed";
            } finally {
                removeDevice();
            }
            return status(outcome);
        }
        if (!DeviceProof.allowed(api)) return status("unsupported");
        requireUnlocked(context);
        if (!secure(context)) return status("unsupported");
        if ("prepare".equals(action)) {
            if (hasIdentity()) return status("existing");
            KeyPairGenerator generator = KeyPairGenerator.getInstance(KeyProperties.KEY_ALGORITHM_EC, STORE);
            generator.initialize(new KeyGenParameterSpec.Builder(PREFIX+"sign",KeyProperties.PURPOSE_SIGN)
                    .setUnlockedDeviceRequired(true)
                    .setAlgorithmParameterSpec(new ECGenParameterSpec("secp256r1")).setDigests(KeyProperties.DIGEST_SHA256).build());
            pendingKey = DeviceProof.encode(generator.generateKeyPair().getPublic().getEncoded());
            pendingApi = api;
            return Collections.singletonMap("key", pendingKey);
        }
        if ("commit".equals(action)) {
            String id = Json.string(data.get("id"));
            String pin = Json.string(data.get("pin"));
            if (!DeviceProof.id(id) || !api.equals(pendingApi) || !pendingKey.equals(data.get("key"))) return false;
            DeviceProof.pin(pin);
            save(context,"identity",api,id+"\n"+pin);
            pendingApi = pendingKey = "";
            save(context,"session",api,null);
            return true;
        }
        if ("resume".equals(action)) {
            // A 401 may have been issued by a different tunnel target. Do not
            // use it as a revocation receipt. The UI fences automatic access.
            return exchange(api,false);
        }
        return status("none");
    }
    private Map<String,?> exchange(String api,boolean forget) throws Exception {
        requireUnlocked(context);
        String saved = load(context,"identity",api);
        if (saved.isEmpty()) return status(hasIdentity() ? "retry" : "none");
        String[] parts = saved.split("\n",-1);
        if (parts.length != 2) throw new IOException();
        PrivateKey key = (PrivateKey) store().getKey(PREFIX+"sign",null);
        if (key == null) return status("rejected");
        return DeviceProof.exchange(api,parts[0],DeviceProof.pin(parts[1]),key,forget,() -> unlocked(context) && secure(context));
    }
}
