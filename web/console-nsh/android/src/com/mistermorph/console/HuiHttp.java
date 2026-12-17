package com.mistermorph.console;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URL;
import java.nio.ByteBuffer;
import java.nio.charset.StandardCharsets;
import java.util.concurrent.TimeUnit;

/** Public, credential-free reads. No endpoint, URL or header comes from the console. */
final class HuiHttp implements HuiUpdater.Source {
    private static final int MAX_METADATA = 4 * 1024 * 1024;

    @Override
    public String upstream() throws IOException {
        // The community manifest used by internal/updatecheck. Ignore all download fields.
        return metadata("https://downloads.mistermorph.com/community/latest/update.json").body;
    }

    @Override
    public HuiReleases.Page releases(int page) throws IOException {
        return metadata("https://api.github.com/repos/" + HuiReleases.FORK
                + "/releases?per_page=" + HuiReleases.PER_PAGE + "&page=" + page);
    }

    private HuiReleases.Page metadata(String url) throws IOException {
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        String link = get(new URL(url), bytes, MAX_METADATA, false, System.nanoTime() + TimeUnit.SECONDS.toNanos(30));
        String body = StandardCharsets.UTF_8.newDecoder().decode(ByteBuffer.wrap(bytes.toByteArray())).toString();
        return new HuiReleases.Page(body, link);
    }

    @Override
    public void download(HuiReleases.Release release, File file) throws IOException {
        try (OutputStream out = new FileOutputStream(file)) {
            get(new URL(release.url), out, release.size, true, System.nanoTime() + TimeUnit.MINUTES.toNanos(5));
        }
    }

    static URL assetRedirect(String location) throws IOException {
        if (location != null && location.startsWith("https://release-assets.githubusercontent.com/github-production-release-asset/")) {
            try {
                URI uri = URI.create(location);
                if (uri.getRawFragment() == null && "release-assets.githubusercontent.com".equals(uri.getRawAuthority())) {
                    return uri.toURL();
                }
            } catch (IllegalArgumentException ignored) {
                // Never include a temporary asset URL in an error.
            }
        }
        throw new IOException("Unexpected asset redirect");
    }

    private String get(URL url, OutputStream out, long limit, boolean allowAssetRedirect, long deadline) throws IOException {
        HttpURLConnection connection = (HttpURLConnection) url.openConnection();
        try {
            connection.setInstanceFollowRedirects(false);
            connection.setUseCaches(false);
            connection.setRequestProperty("Cache-Control", "no-cache");
            connection.setRequestProperty("User-Agent", "Morph-Hui-Android");
            connection.setRequestProperty("Accept-Encoding", "identity");
            connection.setConnectTimeout(10_000);
            connection.setReadTimeout(20_000);
            int status = connection.getResponseCode();
            if (allowAssetRedirect && (status == 302 || status == 307)) {
                return get(assetRedirect(connection.getHeaderField("Location")), out, limit, false, deadline);
            }
            if (status != 200) throw new IOException("Unexpected update response");
            long length = connection.getContentLengthLong();
            if (length > limit) throw new IOException("Update too large");
            try (InputStream in = connection.getInputStream()) {
                copy(in, out, length, limit, deadline);
            }
            return connection.getHeaderField("Link");
        } finally {
            connection.disconnect();
        }
    }

    static void copy(InputStream in, OutputStream out, long length, long limit, long deadline) throws IOException {
        byte[] buffer = new byte[64 * 1024];
        long count = 0;
        int n;
        while ((n = in.read(buffer)) != -1) {
            count += n;
            if (count > limit || System.nanoTime() - deadline >= 0) throw new IOException("Update limit exceeded");
            out.write(buffer, 0, n);
        }
        if (length >= 0 && count != length) throw new IOException("Incomplete update");
    }
}
