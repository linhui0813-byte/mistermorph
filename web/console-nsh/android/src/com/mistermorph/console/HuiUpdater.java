package com.mistermorph.console;

import java.io.File;
import java.io.FileInputStream;
import java.io.IOException;
import java.io.OutputStream;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.Collections;
import java.util.HashMap;
import java.util.Map;
import java.util.Set;
import java.util.UUID;

/** One native, single-use offer. Called serially by the application's update worker. */
final class HuiUpdater {
    interface Source extends HuiReleases.Source {
        void download(HuiReleases.Release release, File destination) throws IOException;
    }

    interface Device {
        Identity installed() throws Exception;
        Identity archive(File file) throws Exception;
        boolean canRequestInstall();
        File temporary() throws IOException;
        String requestConfirmation(File verified, HuiReleases.Release release) throws Exception;
    }

    static final class Identity {
        final String name, version;
        final long code;
        final Set<?> signers;

        Identity(String name, String version, long code, Set<?> signers) {
            this.name = name;
            this.version = version;
            this.code = code;
            this.signers = signers;
        }

        boolean hui() {
            return HuiReleases.PACKAGE.equals(name) && code > 0 && signers != null
                    && !signers.isEmpty() && !signers.contains(null);
        }
    }

    private final Source source;
    private HuiReleases.Release offer;
    private String token;

    HuiUpdater(Source source) {
        this.source = source;
    }

    static boolean supported(String packageName, int api, boolean standalone, String installer) {
        return HuiReleases.PACKAGE.equals(packageName) && api >= 28 && standalone
                && !"com.android.vending".equals(installer);
    }

    static Map<String, Object> error(String reason) {
        return Collections.singletonMap("error", reason);
    }

    Map<String, Object> check(Device device) {
        offer = null;
        token = null;
        try {
            Identity installed = device.installed();
            if (!installed.hui()) return error("check");
            HuiReleases.Release best = HuiReleases.newest(source, installed.code);
            boolean ahead = HuiReleases.upstreamAhead(source, installed.version);
            if (best == null) return Collections.singletonMap("status", ahead ? "pending" : "current");
            offer = best;
            token = UUID.randomUUID().toString();
            Map<String, Object> result = new HashMap<>();
            result.put("status", "available");
            result.put("version", best.version);
            result.put("token", token);
            return result;
        } catch (Exception failure) {
            return error("check");
        }
    }

    Map<String, Object> install(Device device, Object requestedToken) {
        HuiReleases.Release selected = offer;
        boolean valid = token != null && token.equals(requestedToken);
        offer = null;
        token = null;
        if (!valid) return error("invalid");
        File file = null;
        String stage = "check";
        try {
            Identity before = device.installed();
            if (!before.hui() || !selected.matches(HuiReleases.newest(source, before.code))) return error("invalid");
            stage = "permission";
            if (!device.canRequestInstall()) return error(stage);
            stage = "download";
            file = device.temporary();
            source.download(selected, file);
            stage = "invalid";
            if (!verifiedBytes(file, selected, null)) return error(stage);
            Identity apk = device.archive(file);
            // A long download can outlive the approval. Check again before staging any bytes.
            stage = "check";
            if (!selected.matches(HuiReleases.newest(source, before.code))) return error("invalid");
            stage = "invalid";
            Identity current = device.installed();
            if (apk == null || !current.hui() || !apk.hui() || !current.signers.equals(apk.signers)
                    || apk.code <= current.code || apk.code != selected.code || !selected.version.equals(apk.version)) {
                return error(stage);
            }
            stage = "installer";
            String result = device.requestConfirmation(file, selected);
            if ("confirmation".equals(result) || "cancelled".equals(result)) {
                return Collections.singletonMap("status", result);
            }
            return error(stage);
        } catch (Exception failure) {
            return error(stage);
        } finally {
            if (file != null) file.delete();
        }
    }

    /** Check before Android parses the archive, and again over exactly what goes into the session. */
    static boolean verifiedBytes(File file, HuiReleases.Release release, OutputStream session) throws IOException {
        if (file.length() != release.size) return false;
        MessageDigest digest;
        try {
            digest = MessageDigest.getInstance("SHA-256");
        } catch (NoSuchAlgorithmException impossible) {
            throw new AssertionError(impossible);
        }
        try (FileInputStream in = new FileInputStream(file)) {
            byte[] buffer = new byte[64 * 1024];
            int n;
            long total = 0;
            while ((n = in.read(buffer)) != -1) {
                total += n;
                if (total > release.size) return false;
                digest.update(buffer, 0, n);
                if (session != null) session.write(buffer, 0, n);
            }
            if (total != release.size) return false;
        }
        StringBuilder hex = new StringBuilder();
        for (byte b : digest.digest()) {
            hex.append(Character.forDigit((b >> 4) & 15, 16)).append(Character.forDigit(b & 15, 16));
        }
        return release.sha256.contentEquals(hex);
    }
}
