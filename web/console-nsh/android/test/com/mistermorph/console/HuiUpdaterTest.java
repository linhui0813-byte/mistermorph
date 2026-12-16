package com.mistermorph.console;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.Map;

/** Offline fixtures only. Android's archive reader and confirmation UI are represented by Device. */
public final class HuiUpdaterTest {
    private static final String SHA = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad";
    private static final String ROOT = "https://github.com/linhui0813-byte/mistermorph/releases/";
    private static final String PACKAGE = "com.mistermorph.console.hui";
    private static final String APPROVED = release("0.3.190", 3190);
    private static final String UNAPPROVED = APPROVED.replace("MORPH-HUI-ANDROID-APPROVED", "Release notes");
    private static final String LATEST = "{\"version\":\"v0.3.190\",\"platforms\":{\"android\":{\"url\":\"https://example.invalid/upstream.apk\"}}}";
    private static File scratch;

    private static String release(String version, int code) {
        String tag = "hui-v" + version, name = "Morph-Hui-" + version + ".apk";
        return "{\"tag_name\":\"" + tag + "\",\"html_url\":\"" + ROOT + "tag/" + tag
                + "\",\"published_at\":\"2026-12-16T12:00:00Z\",\"draft\":false,\"prerelease\":false,"
                + "\"body\":\"Notes\\r\\nMORPH-HUI-ANDROID-APPROVED v1 version=" + version + " versionCode=" + code
                + " asset=" + name + " sha256=" + SHA + "\\r\\n\","
                + "\"assets\":[{\"name\":\"MrMorph-android.apk\"},{\"name\":\"" + name
                + "\",\"state\":\"uploaded\",\"size\":3,\"digest\":\"sha256:" + SHA
                + "\",\"browser_download_url\":\"" + ROOT + "download/" + tag + "/" + name + "\"}]}";
    }

    private static void check(boolean condition, String message) {
        if (!condition) throw new AssertionError(message);
    }

    private static HuiUpdater.Identity identity(String name, String version, long code, String... signers) {
        return new HuiUpdater.Identity(name, version, code, new HashSet<>(Arrays.asList(signers)));
    }

    private static final class Fixture implements HuiUpdater.Source, HuiUpdater.Device {
        final HuiUpdater updater = new HuiUpdater(this);
        String news = LATEST, first = "[" + APPROVED + "]", next = "[]", bytes = "abc", outcome = "confirmation";
        HuiUpdater.Identity installed = identity(PACKAGE, "0.3.182", 3182, "A");
        HuiUpdater.Identity apk = identity(PACKAGE, "0.3.190", 3190, "A");
        boolean permission = true, changedDuringDownload, withdrawnDuringDownload;
        String link;
        int pages, downloads, inspections, confirmations;
        File file;

        public String upstream() throws IOException {
            if (news == null) throw new IOException();
            return news;
        }

        public HuiReleases.Page releases(int page) throws IOException {
            pages++;
            String value = page == 1 ? first : next;
            if (value == null) throw new IOException();
            return new HuiReleases.Page(value, page == 1 ? link : null);
        }

        public void download(HuiReleases.Release release, File dest) throws IOException {
            downloads++;
            check(release.url.equals(ROOT + "download/hui-v0.3.190/Morph-Hui-0.3.190.apk"), "only canonical APK");
            if (bytes == null) throw new IOException();
            Files.write(dest.toPath(), bytes.getBytes(StandardCharsets.UTF_8));
            if (changedDuringDownload) installed = apk;
            if (withdrawnDuringDownload) first = "[]";
        }

        public HuiUpdater.Identity installed() { return installed; }
        public HuiUpdater.Identity archive(File file) { inspections++; return apk; }
        public boolean canRequestInstall() { return permission; }

        public File temporary() throws IOException {
            file = File.createTempFile("hui-", ".apk", scratch);
            return file;
        }

        public String requestConfirmation(File verified, HuiReleases.Release release) throws Exception {
            ByteArrayOutputStream session = new ByteArrayOutputStream();
            check(HuiUpdater.verifiedBytes(verified, release, session), "verified session bytes");
            check("abc".equals(session.toString("UTF-8")), "session content");
            confirmations++;
            return outcome;
        }

        Object offer() {
            Map<String, Object> result = updater.check(this);
            check("available".equals(result.get("status")) && "0.3.190".equals(result.get("version")), "offer");
            check(result.size() == 3 && result.get("token") instanceof String, "no URLs, host token only");
            return result.get("token");
        }

        void reject(Object token, String error) {
            check(error.equals(updater.install(this, token).get("error")), "expected " + error);
            check(confirmations == 0 && (file == null || !file.exists()), "no confirmation or leftover file");
        }
    }

    private static void selection() {
        Fixture f = new Fixture();
        for (String list : new String[] {
                "[]", "[" + UNAPPROVED + "]", "[" + APPROVED.replace("\"draft\":false", "\"draft\":true") + "]",
                "[" + APPROVED.replace("\"prerelease\":false", "\"prerelease\":true") + "]",
                "[" + release("0.3.182", 3182) + "," + release("0.3.181", 3181) + "]"
        }) {
            f.first = list;
            f.news = LATEST;
            check("pending".equals(f.updater.check(f).get("status")), "only upstream ahead");
            f.news = "{\"version\":\"0.3.182\"}";
            check("current".equals(f.updater.check(f).get("status")), "equal upstream");
            f.news = "{\"version\":\"0.3.99\"}";
            check("current".equals(f.updater.check(f).get("status")), "numeric upstream order");
        }
        f.first = "[" + release("0.3.184", 3184) + "," + APPROVED + "," + release("0.3.186", 3186) + "]";
        f.offer();
        f.first = "[" + String.join(",", Collections.nCopies(HuiReleases.PER_PAGE, UNAPPROVED)) + "]";
        f.next = "[" + APPROVED + "]";
        f.pages = 0;
        f.offer();
        check(f.pages == 2 && f.downloads == 0, "check paginates without downloading");
        f.link = "<https://example.invalid/untrusted>; rel=\"next\"";
        String full = f.first;
        f.first = "[" + UNAPPROVED + "]";
        f.offer();
        f.link = null;
        f.first = full;
        f.next = null;
        check("check".equals(f.updater.check(f).get("error")), "failed second page");
        f.next = f.first;
        f.pages = 0;
        check("check".equals(f.updater.check(f).get("error")) && f.pages == HuiReleases.MAX_PAGES, "page limit");
    }

    private static void badMetadata() {
        Fixture f = new Fixture();
        for (String item : new String[] {
                "{}", APPROVED + "," + APPROVED, APPROVED + "," + release("0.4.0", 3190),
                APPROVED.replace("Notes", "MORPH-HUI-ANDROID-APPROVED"),
                APPROVED.replace("versionCode=3190", "versionCode=0"),
                APPROVED.replace("versionCode=3190", "versionCode=3190x"),
                APPROVED.replace("sha256=" + SHA, "sha256=abcd"),
                APPROVED.replace("sha256:" + SHA, "sha256:" + SHA.toUpperCase()),
                APPROVED.replace("hui-v0.3.190", "v0.3.190"),
                APPROVED.replace("asset=Morph-Hui-0.3.190.apk", "asset=MrMorph-android.apk"),
                APPROVED.replace("MrMorph-android.apk", "Morph-Hui-0.3.190.apk"),
                APPROVED.replace("uploaded", "starter"), APPROVED.replace("\"size\":3", "\"size\":268435457"),
                APPROVED.replace("\"size\":3", "\"size\":0,\"size\":3"),
                APPROVED.replace(ROOT + "download/", "https://example.invalid/"),
                APPROVED.replace("linhui0813-byte", "quailyquaily"),
                APPROVED.replace("/download/", "/latest/download/"), APPROVED.replace("2026-12-16", "not-a-date")
        }) {
            f.first = "[" + item + "]";
            check("check".equals(f.updater.check(f).get("error")), "bad approval " + item);
        }
        for (String list : new String[] {null, "{\"message\":\"rate limited\"}", "[", "[null]", "[{}]"}) {
            f.first = list;
            check("check".equals(f.updater.check(f).get("error")), "failed release list");
        }
        f.first = "[" + APPROVED + "]";
        Object stale = f.offer();
        for (String news : new String[] {null, "{}", "{\"version\":\"dev\"}", "{\"version\":\"0.3.200-rc\"}"}) {
            f.news = news;
            check("check".equals(f.updater.check(f).get("error")), "failed upstream");
        }
        f.reject(stale, "invalid");
        check(f.downloads == 0, "failed check invalidates offer");
    }

    private static void install() {
        Fixture f = new Fixture();
        f.reject("https://example.invalid/other.apk", "invalid");
        Object stale = f.offer();
        f.first = "[]";
        f.reject(stale, "invalid");
        f.first = "[" + APPROVED + "]";
        stale = f.offer();
        f.first = f.first.replace(SHA, SHA.replace('a', 'b'));
        f.reject(stale, "invalid");
        check(f.downloads == 0, "revoked or changed approval");
        f.first = "[" + APPROVED + "]";
        f.permission = false;
        f.reject(f.offer(), "permission");
        check(f.downloads == 0, "permission denied");
        f.permission = true;
        for (String bytes : new String[] {null, "ab", "abcx", "abd"}) {
            f.bytes = bytes;
            f.reject(f.offer(), bytes == null ? "download" : "invalid");
        }
        check(f.inspections == 0, "corruption caught before archive parsing");
        f.bytes = "abc";
        for (HuiUpdater.Identity bad : new HuiUpdater.Identity[] {
                null, identity("com.mistermorph.console", "0.3.190", 3190, "A"),
                identity("unrelated", "0.3.190", 3190, "A"), identity(PACKAGE, "0.3.190", 3190),
                identity(PACKAGE, "0.3.190", 3190, "B"), identity(PACKAGE, "0.3.190", 3190, "A", "B"),
                identity(PACKAGE, "0.3.190", 3182, "A"), identity(PACKAGE, "0.3.190", 3181, "A"),
                identity(PACKAGE, "0.3.190", 3191, "A"), identity(PACKAGE, "0.3.191", 3190, "A")
        }) {
            f.apk = bad;
            f.reject(f.offer(), "invalid");
        }
        f = new Fixture();
        f.changedDuringDownload = true;
        f.reject(f.offer(), "invalid");
        f = new Fixture();
        f.withdrawnDuringDownload = true;
        f.reject(f.offer(), "invalid");
        f = new Fixture();
        f.installed = identity("com.mistermorph.console", "0.3.182", 3182, "A");
        check("check".equals(f.updater.check(f).get("error")) && f.pages == 0, "wrong installed package");
        for (String result : new String[] {"confirmation", "cancelled", "failed"}) {
            f = new Fixture();
            f.outcome = result;
            f.installed = identity(PACKAGE, "0.3.182", 3182, "A", "B");
            f.apk = identity(PACKAGE, "0.3.190", 3190, "B", "A");
            Object token = f.offer();
            check(f.downloads == 0 && f.confirmations == 0, "requires tap");
            Map<String, Object> response = f.updater.install(f, token);
            check("failed".equals(result) ? "installer".equals(response.get("error")) : result.equals(response.get("status")), "Android outcome");
            check("invalid".equals(f.updater.install(f, token).get("error")), "token consumed");
            check(f.downloads == 1 && f.confirmations == 1 && !f.file.exists(), "one handoff and cleanup");
        }
    }

    private static void transport() throws Exception {
        String host = "release-assets.githubusercontent.com";
        String path = "/github-production-release-asset/123/file?sig=fixture";
        check(host.equals(HuiHttp.assetRedirect("https://" + host + path).getHost()), "GitHub asset CDN");
        for (String location : new String[] {null, "http://" + host + path, "https://" + host + ".example.org" + path,
                "https://" + host + "@example.org" + path, "https://" + host + ":444" + path, "//" + host + path,
                "https://github.com/quailyquaily/mistermorph/releases/latest", "https://" + host + path + "#fragment"}) {
            try {
                HuiHttp.assetRedirect(location);
                throw new AssertionError("untrusted redirect");
            } catch (IOException expected) {}
        }
        for (int[] limits : new int[][] {{4, 4, 1}, {-1, 2, 1}, {3, 3, -1}}) {
            try {
                HuiHttp.copy(new ByteArrayInputStream(new byte[3]), new ByteArrayOutputStream(),
                        limits[0], limits[1], System.nanoTime() + limits[2] * 1_000_000_000L);
                throw new AssertionError("short, oversized or expired response");
            } catch (IOException expected) {}
        }
    }

    public static void main(String[] args) throws Exception {
        scratch = new File(args[0]);
        check(HuiUpdater.supported(PACKAGE, 28, true, null), "direct APK");
        check(!HuiUpdater.supported(PACKAGE, 27, true, null), "no current signer API");
        check(!HuiUpdater.supported("com.mistermorph.console", 35, true, null), "ordinary Android");
        check(!HuiUpdater.supported(PACKAGE, 35, false, null), "bundle or review build");
        check(!HuiUpdater.supported(PACKAGE, 35, true, "com.android.vending"), "Play installer");
        selection();
        badMetadata();
        install();
        transport();
        System.out.println("HuiUpdaterTest: ok");
    }
}
