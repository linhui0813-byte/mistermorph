package com.mistermorph.console;

import com.sun.net.httpserver.HttpServer;
import java.net.HttpURLConnection;
import java.net.InetSocketAddress;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.KeyPair;
import java.security.KeyPairGenerator;
import java.security.spec.ECGenParameterSpec;
import java.util.Map;
import java.util.concurrent.atomic.AtomicInteger;

/** With an argument, talk to the real isolated Go test handler. The only
 * substitution for Android is a freshly generated JVM key in memory. */
public final class DeviceProofTest {
    private static final DeviceProof.Gate OPEN = () -> true;
    static KeyPair fresh() throws Exception {
        KeyPairGenerator g = KeyPairGenerator.getInstance("EC");
        g.initialize(new ECGenParameterSpec("secp256r1"));
        return g.generateKeyPair();
    }
    static void require(boolean ok) { if (!ok) throw new AssertionError(); }
    public static void main(String[] args) throws Exception {
        if (args.length > 0) { interop(args[0]); return; }
        for (String api : new String[]{"http://localhost/api","http://192.0.2.1/api","http://127.0.0.1.example.org/api",
                "https://a@b/api","https://b/api?q=x","https://b/../api","file:///api","https://example.org:99999/api","https://host/./api","https://host//api","https://host/%61pi"}) require(!DeviceProof.allowed(api));
        require(DeviceProof.allowed("https://example.org/console/api"));
        require(DeviceProof.allowed("http://127.0.0.1:8765/api"));
        HttpServer stub = HttpServer.create(new InetSocketAddress("127.0.0.1",0),0);
        AtomicInteger redirected = new AtomicInteger(), status = new AtomicInteger(307);
        stub.createContext("/elsewhere",e -> { redirected.incrementAndGet(); e.sendResponseHeaders(401,-1);e.close(); });
        stub.createContext("/api/auth/device/challenge",e -> {
            e.getResponseHeaders().set("Location","/elsewhere");e.sendResponseHeaders(status.get(),-1);e.close();
        });
        stub.start();
        KeyPair k = fresh();
        String api = "http://127.0.0.1:" + stub.getAddress().getPort() + "/api";
        try {
            for (int answer : new int[]{307,308,409,503,401,403,404}) {
                status.set(answer);
                try { DeviceProof.exchange(api,DeviceProof.random(),k.getPublic(),k.getPrivate(),false,OPEN); throw new AssertionError(); }
                catch (DeviceProof.Rejected e) { require(answer == 401 || answer == 403); }
                catch (DeviceProof.Unsupported e) { require(answer == 404); }
                catch (java.io.IOException e) { require(answer == 307 || answer == 308 || answer == 409 || answer == 503); }
            }
            require(redirected.get() == 0);
        } finally { stub.stop(0); }
        try { DeviceProof.exchange(api, DeviceProof.random(), k.getPublic(),k.getPrivate(),false,OPEN); throw new AssertionError(); }
        catch (java.net.ConnectException offline) { /* Not an auth rejection. */ }
        System.out.println("DeviceProof: address policy, redirects, offline and status handling passed");
    }
    static void interop(String api) throws Exception {
        require(api.matches("http://127\\.0\\.0\\.1:[0-9]+/api"));
        KeyPair key = fresh();
        HttpURLConnection login = (HttpURLConnection)new URL(api+"/auth/login").openConnection();
        login.setInstanceFollowRedirects(false);
        login.setDoOutput(true);
        login.setRequestProperty("Content-Type","application/json");
        String body = "{\"password\":\"fixture\",\"device_scope\":\""+api+"\",\"device_key\":\""+DeviceProof.encode(key.getPublic().getEncoded())+"\"}";
        try (java.io.OutputStream out=login.getOutputStream()) {out.write(body.getBytes(StandardCharsets.UTF_8));}
        require(login.getResponseCode()==200);
        Map<?,?> result=Json.object(Json.parseStrict(new String(login.getInputStream().readAllBytes(),StandardCharsets.UTF_8)));
        login.disconnect();
        String id = Json.string(result.get("device_id"));
        java.security.PublicKey pin = DeviceProof.pin(Json.string(result.get("server_key")));
        unavailable(api,id,pin,key); // challenge unavailable
        try { DeviceProof.exchange(api,id,fresh().getPublic(),key.getPrivate(),false,OPEN);throw new AssertionError(); }
        catch (DeviceProof.WrongServer expected) {}
        // The lock may engage during a round trip. These attempts must not
        // advance the server to the next leg or consume its scripted failures.
        for (int step : new int[]{1,2,3}) {
            AtomicInteger checks = new AtomicInteger();
            try {
                DeviceProof.exchange(api,id,pin,key.getPrivate(),false,() -> checks.incrementAndGet() < step);
                throw new AssertionError("locked phone signed in");
            } catch (java.io.IOException stopped) { require(checks.get() == step); }
        }
        unavailable(api,id,pin,key); // proof response unavailable
        unsigned(api,id,pin,key,false);
        Map<?,?> session = DeviceProof.exchange(api,id,pin,key.getPrivate(),false,OPEN);
        HttpURLConnection me = (HttpURLConnection)new URL(api+"/auth/me").openConnection();
        me.setInstanceFollowRedirects(false);me.setRequestProperty("Authorization","Bearer "+session.get("access_token"));
        require(me.getResponseCode()==200);me.disconnect();
        unsigned(api,id,pin,key,true);
        // Losing the lock after the server replied must not return a bearer.
        AtomicInteger checks = new AtomicInteger();
        try {
            DeviceProof.exchange(api,id,pin,key.getPrivate(),false,() -> checks.incrementAndGet() < 4);
            throw new AssertionError("returned a session while locked");
        } catch (java.io.IOException stopped) { require(checks.get()==4); }
        DeviceProof.exchange(api,id,pin,key.getPrivate(),true,OPEN);
        try { DeviceProof.exchange(api,id,pin,key.getPrivate(),false,OPEN);throw new AssertionError(); }
        catch (DeviceProof.Rejected expected) {}
    }
    static void unavailable(String api, String id, java.security.PublicKey pin, KeyPair key) throws Exception {
        try { DeviceProof.exchange(api,id,pin,key.getPrivate(),false,OPEN); throw new AssertionError("expected outage"); }
        catch (DeviceProof.Rejected e) { throw new AssertionError("outage treated as rejection"); }
        catch (java.io.IOException expected) {}
    }
    static void unsigned(String api, String id, java.security.PublicKey pin, KeyPair key, boolean forget) throws Exception {
        try { DeviceProof.exchange(api,id,pin,key.getPrivate(),forget,OPEN); throw new AssertionError("unverified final success accepted"); }
        catch (DeviceProof.WrongServer expected) {}
    }
}
