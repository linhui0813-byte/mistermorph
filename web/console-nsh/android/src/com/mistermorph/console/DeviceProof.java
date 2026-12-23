package com.mistermorph.console;

import java.io.ByteArrayOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URI;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.KeyFactory;
import java.security.PrivateKey;
import java.security.PublicKey;
import java.security.SecureRandom;
import java.security.Signature;
import java.security.spec.X509EncodedKeySpec;
import java.time.Instant;
import java.util.Base64;
import java.util.HashMap;
import java.util.Map;

/** No general-purpose signing bridge. Only this client can use the key, and only
 * after the server pinned during password login proves possession for our nonce. */
final class DeviceProof {
    static final class Rejected extends IOException {}
    static final class WrongServer extends IOException {}
    static final class Unsupported extends IOException {}
    static String encode(byte[] bytes) { return Base64.getUrlEncoder().withoutPadding().encodeToString(bytes); }
    static byte[] decode(String value) { return Base64.getUrlDecoder().decode(value); }
    static String random() {
        byte[] bytes = new byte[32];
        new SecureRandom().nextBytes(bytes);
        return encode(bytes);
    }
    static boolean allowed(String api) {
        try {
            URI u = new URI(api);
            return api.length() < 1024 && u.getHost() != null && !u.getRawAuthority().endsWith(":")
                    && u.getPort() != 0 && u.getPort() <= 65535 && u.getUserInfo() == null && u.getQuery() == null && u.getFragment() == null
                    && !api.contains("/../") && !api.contains("/./") && u.normalize().equals(u) && api.endsWith("/api") && !api.contains("%")
                    && ("https".equals(u.getScheme()) || ("http".equals(u.getScheme()) && "127.0.0.1".equals(u.getHost())));
        } catch (Exception e) { return false; }
    }
    static PublicKey pin(String key) throws Exception {
        return KeyFactory.getInstance("EC").generatePublic(new X509EncodedKeySpec(decode(key)));
    }
    static boolean id(String value) { return value.matches("[A-Za-z0-9_-]{43}"); }
    interface Gate { boolean unlocked(); }
    static Map<String,Object> exchange(String api, String id, PublicKey server, PrivateKey device, boolean forget, Gate gate) throws Exception {
        if (!gate.unlocked()) throw new IOException();
        if (!allowed(api) || !id(id)) throw new WrongServer();
        String nonce = random();
        String start = "{\"id\":\"" + id + "\",\"nonce\":\"" + nonce + "\"";
        Map<?,?> reply = post(api + "/auth/device/challenge", start + "}");
        String challenge = Json.string(reply.get("challenge"));
        if (!id(challenge)) throw new WrongServer();
        String suffix = "\n" + id + "\n" + nonce + "\n" + challenge + "\n" + api;
        Signature proof = Signature.getInstance("SHA256withECDSA");
        proof.initVerify(server);
        proof.update(("MorphHui/v1/console/server" + suffix).getBytes(StandardCharsets.UTF_8));
        if (!proof.verify(decode(Json.string(reply.get("signature"))))) throw new WrongServer();
        if (!gate.unlocked()) throw new IOException();
        Signature signature = Signature.getInstance("SHA256withECDSA");
        signature.initSign(device);
        signature.update(("MorphHui/v1/console/" + (forget ? "forget" : "renew") + suffix).getBytes(StandardCharsets.UTF_8));
        String body = start + ",\"challenge\":\"" + challenge + "\",\"forget\":" + forget + ",\"signature\":\"" + encode(signature.sign()) + "\"}";
        if (!gate.unlocked()) throw new IOException();
        reply = post(api + "/auth/device/renew", body);
        Map<String,Object> result = new HashMap<>();
        if (!Boolean.TRUE.equals(reply.get("ok"))) throw new IOException();
        String access = forget ? "" : Json.string(reply.get("access_token"));
        String expiry = forget ? "" : Json.string(reply.get("expires_at"));
        // An unsigned HTTP 200 from a replacement tunnel target is not proof
        // that a grant is gone, or that the session belongs to our Console.
        proof.initVerify(server);
        proof.update(("MorphHui/v1/console/" + (forget ? "forgotten" : "renewed") + suffix
                + "\n" + access + "\n" + expiry).getBytes(StandardCharsets.UTF_8));
        try {
            if (!proof.verify(decode(Json.string(reply.get("receipt"))))) throw new WrongServer();
        } catch (java.security.SignatureException | IllegalArgumentException invalid) {
            throw new WrongServer();
        }
        if (!forget) {
            if (!"console".equals(reply.get("account")) || !id(access) || !Instant.parse(expiry).isAfter(Instant.now())) throw new IOException();
            result.put("account", "console");
            result.put("access_token", access);
            result.put("expires_at", expiry);
        }
        if (!forget && !gate.unlocked()) throw new IOException();
        result.put("status", "ok");
        return result;
    }
    private static Map<?,?> post(String address, String body) throws Exception {
        HttpURLConnection connection = (HttpURLConnection) new URL(address).openConnection();
        try {
            connection.setInstanceFollowRedirects(false);
            connection.setUseCaches(false);
            connection.setConnectTimeout(6500);
            connection.setReadTimeout(10000);
            connection.setRequestMethod("POST");
            connection.setRequestProperty("Content-Type", "application/json");
            connection.setRequestProperty("Cache-Control", "no-store");
            connection.setDoOutput(true);
            byte[] payload = body.getBytes(StandardCharsets.UTF_8);
            connection.setFixedLengthStreamingMode(payload.length);
            try (OutputStream out = connection.getOutputStream()) { out.write(payload); }
            int status = connection.getResponseCode();
            if (status == 401 || status == 403) throw new Rejected();
            if (status == 404 || status == 405) throw new Unsupported();
            if (status != 200) throw new IOException();
            try (InputStream in = connection.getInputStream()) {
                ByteArrayOutputStream bytes = new ByteArrayOutputStream();
                byte[] buf = new byte[1024];
                int n;
                while ((n = in.read(buf)) != -1) {
                    if (bytes.size() + n > 8192) throw new IOException();
                    bytes.write(buf, 0, n);
                }
                return Json.object(Json.parseStrict(bytes.toString("UTF-8")));
            }
        } finally { connection.disconnect(); }
    }
}
