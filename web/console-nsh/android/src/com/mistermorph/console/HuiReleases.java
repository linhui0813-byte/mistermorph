package com.mistermorph.console;

import java.io.IOException;
import java.time.Instant;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** The fork's release body is the approval authority. Upstream supplies only a version for news. */
final class HuiReleases {
    static final String PACKAGE = "com.mistermorph.console.hui";
    static final String FORK = "linhui0813-byte/mistermorph";
    static final int PER_PAGE = 30;
    static final int MAX_PAGES = 10;
    static final long MAX_APK = 256L * 1024 * 1024;
    private static final String RELEASES = "https://github.com/" + FORK + "/releases/";
    private static final String MARKER = "MORPH-HUI-ANDROID-APPROVED";
    private static final String PART = "(?:0|[1-9][0-9]{0,8})";
    private static final String VERSION = PART + "\\." + PART + "\\." + PART;
    private static final Pattern APPROVAL = Pattern.compile(MARKER + " v1 version=(" + VERSION
            + ") versionCode=([1-9][0-9]{0,9}) asset=(Morph-Hui-\\1\\.apk) sha256=([a-f0-9]{64})");

    interface Source {
        String upstream() throws IOException;
        Page releases(int page) throws IOException;
    }

    static final class Page {
        final String body;
        final boolean more;

        Page(String body, String link) {
            this.body = body;
            // GitHub may have filtered a page. Only use the relation, never the link target.
            this.more = link != null && link.contains("rel=\"next\"");
        }
    }

    static final class Release {
        final String version, url, sha256;
        final long code, size;

        private Release(String version, long code, String url, String sha256, long size) {
            this.version = version;
            this.code = code;
            this.url = url;
            this.sha256 = sha256;
            this.size = size;
        }

        boolean matches(Release other) {
            return other != null && code == other.code && size == other.size
                    && url.equals(other.url) && sha256.equals(other.sha256);
        }
    }

    private static void require(boolean valid) {
        if (!valid) throw new IllegalArgumentException("Invalid Hui update metadata");
    }

    private static Release approved(Map<?, ?> release) {
        require(release.get("draft") instanceof Boolean && release.get("prerelease") instanceof Boolean);
        if (Boolean.TRUE.equals(release.get("draft")) || Boolean.TRUE.equals(release.get("prerelease"))) return null;
        require(!Json.string(release.get("tag_name")).isEmpty() && release.containsKey("body")
                && (release.get("body") == null || release.get("body") instanceof String));
        String body = Json.string(release.get("body"));
        if (!body.contains(MARKER)) return null;
        // A partial or second marker is a failed check, never permission to try a different file.
        require(body.indexOf(MARKER) == body.lastIndexOf(MARKER));
        Matcher record = null;
        for (String line : body.split("\\r?\\n")) {
            if (line.contains(MARKER)) record = APPROVAL.matcher(line);
        }
        require(record != null && record.matches());
        String version = record.group(1), name = record.group(3), sha256 = record.group(4);
        long code = Long.parseLong(record.group(2));
        require(code <= Integer.MAX_VALUE);
        String tag = "hui-v" + version;
        require(tag.equals(release.get("tag_name")) && (RELEASES + "tag/" + tag).equals(release.get("html_url")));
        Instant.parse(Json.string(release.get("published_at")));
        String url = RELEASES + "download/" + tag + "/" + name;
        Release found = null;
        for (Object item : Json.array(release.get("assets"))) {
            Map<?, ?> asset = Json.object(item);
            require(!Json.string(asset.get("name")).isEmpty());
            if (!name.equals(asset.get("name"))) continue;
            long size = Json.number(asset.get("size"), 0);
            require(found == null && "uploaded".equals(asset.get("state")) && size > 0 && size <= MAX_APK
                    && Double.valueOf(size).equals(asset.get("size")) && url.equals(asset.get("browser_download_url"))
                    && ("sha256:" + sha256).equals(asset.get("digest")));
            found = new Release(version, code, url, sha256, size);
        }
        require(found != null);
        return found;
    }

    /** Scan the whole bounded list. Never follow a server-supplied pagination URL or assume ordering. */
    static Release newest(Source source, long installed) throws IOException {
        require(installed > 0);
        Set<Long> codes = new HashSet<>();
        Set<String> versions = new HashSet<>();
        Release best = null;
        for (int page = 1; page <= MAX_PAGES; page++) {
            Page response = source.releases(page);
            Object payload = Json.parseStrict(response.body);
            require(payload instanceof List);
            List<?> releases = Json.array(payload);
            require(releases.size() <= PER_PAGE);
            for (Object item : releases) {
                Release next = approved(Json.object(item));
                if (next == null) continue;
                require(codes.add(next.code) && versions.add(next.version));
                if (next.code > installed && (best == null || next.code > best.code)) best = next;
            }
            if (!response.more && releases.size() < PER_PAGE) return best;
        }
        throw new IOException("Release list incomplete");
    }

    static boolean upstreamAhead(Source source, String installed) throws IOException {
        String latest = Json.string(Json.object(Json.parseStrict(source.upstream())).get("version"));
        if (latest.startsWith("v")) latest = latest.substring(1);
        require(latest.matches(VERSION) && installed != null && installed.matches(VERSION));
        String[] a = latest.split("\\."), b = installed.split("\\.");
        for (int i = 0; i < a.length; i++) {
            int delta = Integer.parseInt(a[i]) - Integer.parseInt(b[i]);
            if (delta != 0) return delta > 0;
        }
        return false;
    }

    private HuiReleases() {}
}
