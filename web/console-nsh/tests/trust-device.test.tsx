import { expect, test } from "nsh/test";
import { LAST_SERVER_KEY, MOBILE_SERVER_KEY, openConsole } from "./harness";
import { APPEARANCE_DONE, setupWorld, without } from "./setupStub";

const auth = "mistermorph_console_auth_v1";
const expires = new Date(Date.now() + 86400000).toISOString();
const kv = { [auth]: JSON.stringify({ token: "still-valid", expiresAt: expires, account: "console" }) };

const root = "http://127.0.0.1:8765";
const mobile = { mistermorph_console_server_v1: root };
const native = { "morph.device.identity": {status:"none"}, "morph.device.support": {storage:true,trust:true}, "morph.device.load": { status: "none" }, "morph.device.resume": { status: "none" }, "morph.device.save": true, "morph.device.clear": true, "morph.device.forget": {status:"none"} };
const capable = { "GET /auth/config": { body: { password_required: true, device_trust: true } } };
test("Hui: a 503 locks the workspace without deleting the restored session; retry checks it again", async () => {
  let offline = true;
  const { app, calls } = await openConsole({
    platform: "android", password: true, kv: mobile, location: "/e/default/settings/general",
    host: { ...native, "morph.device.load": { status: "ok", value: kv[auth] } },
    api: { "GET /auth/me": () => offline ? { status: 503, body: {} } : { body: { account: "console", expires_at: expires } } },
  });
  await app.waitFor("id:session-retry");
  expect(app.count("id:settings-logout")).toBe(0);
  expect(app.host.calls().some(c => c.name === "morph.device.clear" || c.name === "morph.device.forget")).toBe(false);
  expect(calls.some(c => c.path === "/endpoints")).toBe(false);
  offline = false;
  await app.press("id:session-retry");
  await app.waitFor("id:settings-logout");
  expect(calls.some(c => c.path === "/auth/login")).toBe(false);
});

test("only Hui with a capable server and a deliberate choice requests a device key", async () => {
 const {app,calls}=await openConsole({platform:"android",kv:mobile,location:"/login",password:true,
 host:{...native,"morph.device.prepare":{key:"fixture-public"},"morph.device.commit":true},api:{...capable,
 "POST /auth/login":{body:{device_id:"enrolled",server_key:"pin",account:"console",access_token:"short",expires_at:expires}}}});
 await app.waitFor("id:trust-device");
 expect(app.host.calls().some(c=>c.name==="morph.device.prepare")).toBe(false);
 await app.press("id:trust-device");await app.type("id:login-password","secret");await app.press("id:login-submit");
 await app.waitUntil(()=>calls.some(c=>c.path==="/auth/me"));
 expect(app.storage()[auth]).toBe(undefined);
 const login = calls.find(c=>c.path==="/auth/login");
 expect(login?.json.device_scope).toBe(root+"/api");expect(login?.json.device_key).toBe("fixture-public");
 expect(app.host.calls().filter(c=>c.name==="morph.device.commit").length).toBe(1);
 expect(app.host.calls().some(c=>c.name.startsWith("morph.device.")&&JSON.stringify(c.data).includes("secret"))).toBe(false);
});
test("trusted restart asks native once and validates the new session before opening private pages",async()=>{
 const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/e/default/settings/general",api:capable,
 host:{...native,"morph.device.resume":{status:"ok",account:"console",access_token:"from-device",expires_at:expires},"morph.device.forget":{status:"ok"}}});
 await app.waitFor("id:settings-logout");
 expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
 expect(app.host.calls().filter(c=>c.name==="morph.device.resume").length).toBe(1);
 expect(calls.findIndex(c=>c.path==="/auth/me")<calls.findIndex(c=>c.path==="/endpoints")).toBe(true);
 await app.press("id:settings-logout");await app.waitFor("id:login-password");
 expect(app.host.calls().filter(c => c.name === "morph.device.forget").map(c => c.data)).toEqual([{ api: root + "/api", remote: true }]);
 expect(calls.filter(c => c.path === "/auth/logout")).toHaveLength(0);
});

test("an unreachable tunnel with saved trust never loads a workspace or requests a new password login automatically", async()=>{
 const {app,calls}=await openConsole({platform:"android",kv:mobile,location:"/e/default/chat",password:true,api:capable,
 host:{...native,"morph.device.resume":{status:"retry"}}});
 await app.waitFor("id:session-retry");
 expect(calls.some(c=>c.path==="/endpoints" || c.path==="/auth/login" || c.path==="/proxy")).toBe(false);
 expect(app.host.calls().some(c=>c.name==="morph.device.forget")).toBe(false);
});
test("an older server never enrolls a phone",async()=>{
 const {app,calls}=await openConsole({platform:"android",kv:mobile,location:"/login",password:true,host:native});
 await app.waitFor("id:login-password");await app.type("id:login-password","secret");
 expect(app.count("id:trust-device")).toBe(0);await app.press("id:login-submit");
 await app.waitUntil(()=>calls.some(c=>c.path==="/auth/me"));
 expect(calls.find(c=>c.path==="/auth/login")?.json).toEqual({password:"secret"});
});
test("a second signed-in Console confirms one device before revoking it", async()=>{
 const item = {id:"phone-id-12345",created_at:"today",last_used:"now",current:false};
 let revoked = false;
 const {app,calls}=await openConsole({kv,password:true,location:"/e/default/settings/general",api:{...capable,
 "GET /auth/devices":()=>({body:{items:revoked?[]:[item]}}),"POST /auth/devices/revoke":()=>{revoked=true;return {body:{ok:true}};}}});
 await app.waitFor("id:trusted-devices");await app.press("id:trusted-devices");await app.waitFor("id:revoke-phone-id");
 await app.press("id:revoke-phone-id");expect(revoked).toBe(false);await app.press("id:revoke-phone-id");
 await app.waitFor("text:No trusted devices.");expect(calls.find(c=>c.path==="/auth/devices/revoke")?.json.id).toBe(item.id);
});

test("on return, a 503 hides private controls, retry validates again, and a real rejection ends trust", async()=>{
 let response=200, resumes=0;
 const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/e/default/settings/general",
   api:{...capable,"GET /auth/me":()=>({status:response,body:response===200?{account:"console",expires_at:expires}:{}})},
   host:{...native,"morph.device.resume":()=>++resumes<=3?{status:"ok",account:"console",access_token:"access-"+resumes,expires_at:expires}:{status:"rejected"}}});
 await app.waitFor("id:settings-logout");
 response=503;await app.setLifecycle("background");await app.setLifecycle("active");
 await app.waitFor("id:session-retry");expect(app.count("id:settings-logout")).toBe(0);
 response=200;await app.press("id:session-retry");await app.waitFor("id:settings-logout");expect(resumes).toBe(2);
 response=401;await app.setLifecycle("background");await app.setLifecycle("active");
 await app.waitFor("id:login-password");await app.waitUntil(()=>resumes===4);
 expect(app.count("id:settings-logout")).toBe(0);expect(calls.some(c=>c.path==="/auth/login")).toBe(false);
 expect(app.storage().mistermorph_console_logged_out_v1).toBe("1");
});

test("Hui: old login stays ordinary and is migrated out of generic mobile storage",async()=>{
 const {app}=await openConsole({platform:"android",kv:{...mobile,...kv},location:"/e/default/settings/general",password:true,api:capable,host:native});
 await app.waitFor("id:settings-logout");expect(app.storage()[auth]).toBe(undefined);
 expect(app.host.calls().some(c=>c.name==="morph.device.save")).toBe(true);
 expect(app.host.calls().some(c=>c.name==="morph.device.prepare")).toBe(false);
});

test("another account cannot inherit trusted access",async()=>{
 const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/e/default/settings/general",
  api:{...capable,"GET /auth/me":{body:{account:"other",expires_at:expires}}},
  host:{...native,"morph.device.resume":{status:"ok",account:"console",access_token:"short",expires_at:expires},"morph.device.forget":{status:"ok"}}});
 await app.waitFor("id:login-password");
 // A different account cannot be allowed to silently unpin the trusted one.
 expect(app.host.calls().some(c=>c.name==="morph.device.forget")).toBe(false);
 expect(app.enabled("id:login-submit")).toBe(false);
 expect(calls.some(c=>c.path==="/endpoints")).toBe(false);
});

test("the trusted phone automatically retries after a tunnel outage without replaying the password",async()=>{
 let attempts=0;
 const {app,calls}=await openConsole({platform:"android",kv:mobile,location:"/e/default/settings/general",password:true,api:capable,
  host:{...native,"morph.device.resume":()=>++attempts===1?{status:"retry"}:{status:"ok",account:"console",access_token:"recovered",expires_at:expires}}});
 await app.waitFor("id:session-retry");expect(app.count("id:settings-logout")).toBe(0);
 await app.waitFor("id:settings-logout",{timeout:10000});expect(attempts).toBe(2);
 expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
});

test("ordinary short session expiry on a trusted phone uses a new verified session, not another password",async()=>{
 const firstExpiry = new Date(Date.now()+20000).toISOString();let times=0;
 const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/e/default/settings/general",clock:true,
 api:{...capable,"GET /auth/me":()=>({body:{account:"console",expires_at:times===1?firstExpiry:expires}})},
 host:{...native,"morph.device.resume":()=>({status:"ok",account:"console",access_token:"short-"+(++times),expires_at:times===1?firstExpiry:expires})}});
 await app.waitFor("id:settings-logout");await app.clock!.runFor(21000);
 await app.waitUntil(()=>times===2);await app.waitFor("id:settings-logout");
 expect(calls.some(c=>c.path==="/auth/login")).toBe(false);
 expect(app.storage()[auth]).toBe(undefined);
});

test("if the Console rejects a fresh proof's access, stop instead of looping through login",async()=>{
 const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/e/default/chat",
 api:{...capable,"GET /auth/me":{status:401,body:{error:"unauthorized"}}},
 host:{...native,"morph.device.resume":{status:"ok",account:"console",access_token:"rejected",expires_at:expires}}});
 await app.waitFor("id:login-password");await app.wait(250);
 expect(app.storage().mistermorph_console_logged_out_v1).toBe("1");
 expect(calls.filter(c=>c.path==="/auth/me").length).toBeLessThanOrEqual(2);
 expect(app.host.calls().some(c=>c.name==="morph.device.forget")).toBe(false);
 expect(app.enabled("id:login-submit")).toBe(false);
 expect(calls.some(c=>c.path==="/endpoints")).toBe(false);
});

const warning = "id:device-removal-warning";
const resumed = { status: "ok", account: "console", access_token: "device-access", expires_at: expires };
const settings = "/e/default/settings/general";

const passwordless = { "GET /auth/config": { body: { password_required: false, device_trust: true } } };

test("a fresh phone asks for a server before checking an identity or attempting login", async () => {
  const { app, calls } = await openConsole({
    platform: "android", kv: { [MOBILE_SERVER_KEY]: "" }, host: native, api: capable,
  });
  await app.waitFor("id:remote-server-input");
  expect(calls).toHaveLength(0);
  expect(app.host.calls().some((call) => call.name === "morph.device.identity" || call.name === "morph.device.resume")).toBe(false);
  await app.type("id:remote-server-input", root);
  await app.press("id:remote-server-next");
  await app.waitFor("id:trust-device");
  expect(app.storage()[MOBILE_SERVER_KEY]).toBe(root);
  expect(app.host.calls().some((call) => call.name === "morph.device.prepare" || call.name === "morph.device.forget")).toBe(false);
  expect(calls.some((call) => call.path === "/auth/login")).toBe(false);
});

test("a passwordless Console after logout offers no trust and validates manual login before loading endpoints", async () => {
  const { app, calls } = await openConsole({
    platform: "android", location: "/login", kv: { ...mobile, mistermorph_console_logged_out_v1: "1" },
    host: native, api: passwordless,
  });
  await app.waitFor("id:login-submit");
  await app.waitFor("id:login-password", { state: "gone" });
  expect(app.count("id:trust-device")).toBe(0);
  expect(calls.some((call) => call.path === "/auth/login")).toBe(false);
  await app.press("id:login-submit");
  await app.waitUntil(() => calls.some((call) => call.path === "/endpoints"));
  expect(calls.filter((call) => call.path === "/auth/login").map((call) => call.json)).toEqual([{}]);
  expect(calls.find((call) => call.path === "/auth/me" || call.path === "/endpoints")?.path).toBe("/auth/me");
  expect(app.host.calls().some((call) => call.name === "morph.device.prepare" || call.name === "morph.device.resume")).toBe(false);
});

test("a pairing discovered at passwordless submit still blocks login and leaves Forget available", async () => {
  let pairedNow = false;
  const { app, calls } = await openConsole({
    platform: "android", location: "/login?stay=1", kv: mobile, api: passwordless,
    host: { ...native, "morph.device.identity": () => ({ status: pairedNow ? "existing" : "none" }) },
  });
  await app.waitFor("id:login-submit");
  await app.waitFor("id:login-password", { state: "gone" });
  pairedNow = true;
  await app.press("id:login-submit");
  await app.waitFor("id:device-forget");
  expect(app.enabled("id:login-submit")).toBe(false);
  expect(calls.some((call) => call.path === "/auth/login" || call.path === "/endpoints")).toBe(false);
});

test("Setup's Remote server page must clear the original pairing before switching servers", async () => {
  const { api } = setupWorld({ userName: "", local: without("llm", "persona", "soul") });
  const next = "https://next.example.org";
  let unlocked = false;
  const { app, calls } = await openConsole({
    platform: "android", location: "/e/default/setup/user", kv: { ...APPEARANCE_DONE, ...mobile, [LAST_SERVER_KEY]: "https://older.example.org" },
    api: { ...api, ...capable },
    host: { ...native, "morph.device.resume": resumed, "morph.device.forget": () => ({ status: unlocked ? "ok" : "retry" }) },
  });
  await app.waitFor("id:setup-stage-user");
  await app.press("id:setup-previous");
  await app.waitFor("id:remote-server-input");
  expect(app.value("id:remote-server-input")).toBe(root);
  await app.clear("id:remote-server-input");
  await app.type("id:remote-server-input", next);
  await app.press("id:remote-server-next");
  await app.waitFor("text:Could not clear this phone. Unlock it and try again.");
  expect(app.storage()[MOBILE_SERVER_KEY]).toBe(root);
  expect(app.storage()[LAST_SERVER_KEY]).toBe("https://older.example.org");
  unlocked = true;
  await app.press("id:remote-server-next");
  await app.waitFor("id:trust-device");
  expect(app.storage()[MOBILE_SERVER_KEY]).toBe(next);
  expect(app.storage()[LAST_SERVER_KEY]).toBe(next);
  const removals = app.host.calls().filter((call) => call.name === "morph.device.forget");
  expect(removals.map((call) => call.data)).toEqual([{ api: `${root}/api`, remote: true }, { api: `${root}/api`, remote: true }]);
  const requests = calls.filter((call) => String(call.url).startsWith(`${next}/`));
  expect(requests.length).toBeGreaterThan(0);
  expect(requests.every((call) => call.path === "/auth/config" && !call.headers.authorization && !call.headers.Authorization)).toBe(true);
  expect(calls.some((call) => call.path === "/auth/login")).toBe(false);
});

test("a rejected forget is not proof of revocation; logout stays local and the warning survives reopening", async () => {
  const {app} = await openConsole({platform:"android", kv:mobile, password:true, location:settings, api:capable,
    host:{...native, "morph.device.resume":resumed, "morph.device.forget":{status:"rejected"}}});
  await app.waitFor("id:settings-logout");
  await app.press("id:settings-logout");
  await app.waitFor("id:login-password");
  await app.waitFor(warning, {timeout:1500});
  expect(app.storage().mistermorph_console_logged_out_v1).toBe("1");
  const again = await openConsole({platform:"android", kv:app.storage(), password:true, location:settings, api:capable, host:native});
  await again.app.waitFor(warning);
  expect(again.app.host.calls().some(c=>c.name==="morph.device.resume")).toBe(false);
  await again.app.press("id:device-removal-ack");
  await again.app.waitFor(warning, {state:"gone"});
});

test("a switch clears the password, targets the old server once and warns if it could not confirm forget", async () => {
  const {app,calls} = await openConsole({platform:"android",kv:mobile,location:"/login",password:true,api:capable,
    host:{...native,"morph.device.forget":{status:"unconfirmed"}}});
  await app.waitFor("id:trust-device");
  await app.press("id:trust-device");
  await app.type("id:login-password","fixture");
  await app.press("id:login-server-open");
  await app.waitFor("id:login-server-input");
  await app.clear("id:login-server-input");
  await app.type("id:login-server-input","https://next.example.org");
  await app.press("id:login-server-save");
  await app.waitFor("id:login-server-dialog",{state:"gone"});
  expect(app.storage().mistermorph_console_server_v1).toBe("https://next.example.org");
  await app.waitFor("id:trust-device");
  expect(app.value("id:login-password")).toBe("");
  await app.waitFor("text:Off · Only turn on for your personal phone.");
  await app.waitFor(warning, {timeout:1500});
  const forget = app.host.calls().filter(c=>c.name==="morph.device.forget");
  expect(forget.length).toBe(1);
  expect((forget[0].data as any).api).toBe(root+"/api");
  expect(calls.some(c=>c.path==="/auth/login")).toBe(false);
});

test("password fallback must not hide a failed remote removal with a local success", async () => {
  let count=0;
  const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/login?redirect=%2Fe%2Fdefault%2Fsettings%2Fgeneral",
    host:{...native,"morph.device.forget":()=>++count===1?{status:"unconfirmed"}:true}, api:capable});
  await app.waitFor("id:trust-device");
  await app.type("id:login-password","secret");
  await app.press("id:login-submit");
  await app.waitUntil(()=>calls.some(c=>c.path==="/auth/me"));
  await app.waitFor(warning,{timeout:1500});
  expect(count).toBe(1);
  expect(calls.find(c=>c.path==="/auth/login")?.json.device_key).toBe(undefined);
});

test("a failure to clear local state blocks rebinding and keeps the workspace covered", async () => {
  const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/login",api:capable,
    host:{...native,"morph.device.forget":{status:"retry"}}});
  await app.waitFor("id:trust-device");
  await app.press("id:login-server-open");
  await app.waitFor("id:login-server-input");
  await app.clear("id:login-server-input");
  await app.type("id:login-server-input","https://next.example.org");
  await app.press("id:login-server-save");
  await app.waitFor("text:Could not clear this phone. Unlock it and try again.",{timeout:1500});
  expect(app.storage().mistermorph_console_server_v1).toBe(root);
  expect(calls.some(c=>c.path==="/endpoints")).toBe(false);
});

test("no secure screen lock means ordinary password login, not a device grant", async () => {
  const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:"/login",api:capable,
    host:{...native,"morph.device.support":{storage:true,trust:false}}});
  await app.waitFor("id:login-password");
  await app.type("id:login-password","secret");
  expect(app.count("id:trust-device")).toBe(0);
  await app.press("id:login-submit");
  await app.waitUntil(()=>calls.some(c=>c.path==="/auth/me"));
  expect(app.host.calls().some(c=>c.name==="morph.device.save")).toBe(true);
  expect(app.storage()[auth]).toBe(undefined);
  expect(calls.find(c=>c.path==="/auth/login")?.json.device_key).toBe(undefined);
});

test("forget after an outage does not claim success on a 401 or a second empty local slot", async () => {
  let times=0;
  const {app}=await openConsole({platform:"android",kv:mobile,password:true,location:settings,api:capable,
    host:{...native,"morph.device.resume":{status:"retry"},"morph.device.forget":()=>({status:++times===1?"rejected":"none"})}});
  await app.waitFor("id:device-forget");
  await app.press("id:device-forget");
  await app.waitFor(warning);
  await app.press("id:device-forget");
  await app.waitUntil(()=>times===2);
  await app.waitFor(warning);
  expect(app.texts().includes("Device forgotten.")).toBe(false);
  expect(app.storage().mistermorph_console_logged_out_v1).toBe("1");
});

test("a different server key at the saved address cannot trigger a password post or destroy the pairing", async () => {
  let restored = false;
  const {app,calls}=await openConsole({platform:"android",kv:mobile,password:true,location:settings,api:capable,
    host:{...native,"morph.device.resume":()=>restored ? resumed : {status:"mismatch"}}});
  await app.waitFor("id:login-password");
  expect(app.host.calls().some(c=>c.name==="morph.device.forget")).toBe(false);
  await app.waitFor("id:device-server-mismatch");
  await app.type("id:login-password","secret");
  expect(app.enabled("id:login-submit")).toBe(false);
  expect(calls.some(c=>c.path==="/auth/login" || c.path==="/auth/me" || c.path==="/endpoints")).toBe(false);
  expect(app.storage()[auth]).toBe(undefined);
  restored = true;
  await app.press("id:device-check-server");
  await app.waitFor("id:settings-logout");
  expect(calls.some(c=>c.path==="/auth/login")).toBe(false);
});

// These are the native outcomes of HTTP 401/403, 404/405, 503 or a failed
// exchange. No unverified server answer can authorize a password downgrade.
const paired = { ...native, "morph.device.identity": { status: "existing" } };
test("Hui: losing /auth/me after a signed resume never opens a workspace or forgets the pairing", async () => {
  let offline = true;
  const { app, calls } = await openConsole({
    platform: "android", kv: mobile, location: settings,
    host: { ...paired, "morph.device.resume": resumed },
    api: { ...passwordless, "GET /auth/me": () => offline ? { error: "401 unauthorized" } : { body: { account: "console", expires_at: expires } } },
  });
  await app.waitFor("id:session-retry");
  expect(app.count("id:settings-logout")).toBe(0);
  expect(calls.some(c => c.path === "/endpoints" || c.path === "/setup/integrity")).toBe(false);
  offline = false;
  await app.press("id:session-retry");
  await app.waitFor("id:settings-logout");
  expect(calls.some(c => c.path === "/auth/login")).toBe(false);
  expect(app.host.calls().some(c => c.name === "morph.device.forget")).toBe(false);
});

for (const status of ["rejected", "unsupported", "retry", "unexpected"]) {
  test(`saved pairing blocks keyboard password submission on ${status}, then verifies the original server`, async () => {
    let restored = false;
    const {app,calls} = await openConsole({platform:"android", kv:mobile, password:true, location:settings, api:capable,
      host:{...paired, "morph.device.resume":()=>restored ? resumed : {status}}});
    await app.waitFor("id:login-password");
    await app.type("id:login-password", "fixture");
    await app.submit("id:login-password");
    await app.wait(100);
    expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
    expect(app.enabled("id:login-submit")).toBe(false);
    expect(app.host.calls().some(c=>c.name==="morph.device.forget")).toBe(false);
    restored = true;
    await app.press(status === "retry" || status === "unexpected" ? "id:session-retry" : "id:device-check-server");
    await app.waitFor("id:settings-logout");
    expect(calls.some(c=>c.path==="/auth/login")).toBe(false);
  });
}

test("a server reporting no password cannot bypass a saved identity with unsupported", async () => {
  const {app,calls} = await openConsole({platform:"android", kv:mobile, location:settings,
    host:{...paired, "morph.device.resume":{status:"unsupported"}}});
  await app.waitUntil(()=>calls.some(c=>c.path==="/auth/login") || app.count("id:device-forget")>0);
  expect(calls.some(c=>c.path==="/auth/login" || c.path==="/auth/me" || c.path==="/endpoints")).toBe(false);
});

test("logged out restart: failed forget keeps the fence; confirmed local removal permits only a new manual login", async () => {
  let attempts = 0;
  const {app,calls} = await openConsole({platform:"android", kv:{...mobile,mistermorph_console_logged_out_v1:"1"},
    location:"/login", password:true, api:capable, host:{...paired,
      "morph.device.identity":()=>({status:attempts<2 ? "existing" : "none"}),
      "morph.device.forget":()=>({status:++attempts===1 ? "retry" : "unconfirmed"})}});
  await app.waitFor("id:login-password");
  await app.type("id:login-password","fixture");
  expect(app.enabled("id:login-submit")).toBe(false);
  await app.submit("id:login-password");
  await app.wait(100);
  expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
  expect(app.host.calls().some(c=>c.name==="morph.device.resume")).toBe(false);
  await app.press("id:device-forget");
  await app.waitFor("text:Could not clear this phone. Unlock it and try again.");
  expect(app.enabled("id:login-submit")).toBe(false);
  await app.press("id:device-forget");
  await app.waitFor("text:Removed from this phone only.");
  await app.waitFor("id:login-password");
  expect(app.value("id:login-password")).toBe("");
  expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
  await app.type("id:login-password","secret");
  await app.press("id:login-submit");
  await app.waitUntil(()=>calls.some(c=>c.path==="/auth/me"));
  expect(calls.filter(c=>c.path==="/auth/login").length).toBe(1);
  await app.waitFor(warning);
});

for (const status of ["existing", "retry", "unknown"]) {
  test(`at submit a fresh native identity check blocks ${status} even on a previously unpaired page`, async () => {
    let changed = false;
    const {app,calls} = await openConsole({platform:"android",kv:mobile,location:"/login?stay=1",password:true,api:capable,
      host:{...native,"morph.device.identity":()=>({status:changed ? status : "none"})}});
    await app.waitFor("id:trust-device");
    await app.type("id:login-password","fixture");
    changed = true;
    await app.press("id:login-submit");
    await app.wait(100);
    expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
    expect(app.enabled("id:login-submit")).toBe(false);
    const checks = app.host.calls().filter(c=>c.name==="morph.device.identity");
    expect(checks[checks.length-1].data).toEqual({api:root+"/api"});
  });
}

test("removing screen lock cannot downgrade an existing identity to password login", async () => {
  const {app,calls} = await openConsole({platform:"android",kv:mobile,location:"/login",password:true,api:capable,
    host:{...paired,"morph.device.support":{storage:true,trust:false}}});
  await app.waitFor("id:device-forget");
  expect(app.enabled("id:login-submit")).toBe(false);
  expect(app.host.calls().some(c=>c.name==="morph.device.resume")).toBe(false);
  expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
});

test("a missing identity bridge is not an empty slot", async () => {
  const {app,calls} = await openConsole({platform:"android",kv:mobile,location:"/login?stay=1",password:true,api:capable,
    host:{"morph.device.support":{storage:true,trust:true},"morph.device.load":{status:"none"}}});
  await app.waitFor("id:device-forget");
  expect(app.enabled("id:login-submit")).toBe(false);
  expect(calls.filter(c=>c.path==="/auth/login").length).toBe(0);
});

test("a Hui shell without its trust bridge cannot quietly sign in as an ordinary Android app", async () => {
  const {app,calls} = await openConsole({platform:"android", kv:mobile, location:settings,
    host:{"morph.shell.info":{version:"0.3.210", build:"3206", huiUpdates:false}}});
  await app.waitFor("id:device-server-mismatch");
  expect(app.enabled("id:login-submit")).toBe(false);
  expect(calls.some(c=>c.path==="/auth/login" || c.path==="/auth/me")).toBe(false);
});

test("Hui ignores a stock Android trust record and bridge, including when its own bridge is unavailable", async () => {
  for (const supported of [true, false]) {
    const { app, calls } = await openConsole({
      platform: "android", location: "/login", password: true, api: capable,
      kv: { ...mobile, "morph-console-device-trust": JSON.stringify({ [root]: "stock-console" }) },
      host: {
        ...(supported ? native : {}),
        "morph.shell.info": { build: "3207", huiUpdates: false },
        "morph.trust.support": { available: true },
      },
    });
    await app.waitFor(supported ? "id:trust-device" : "id:device-server-mismatch");
    expect(app.count("id:login-trust")).toBe(0);
    expect(app.enabled("id:login-submit")).toBe(supported);
    expect(app.host.calls().some((call) => call.name.startsWith("morph.trust."))).toBe(false);
    expect(calls.some((call) => call.path.startsWith("/auth/trust/") || call.path === "/auth/login")).toBe(false);
  }
});

test("the General pairing list never labels or revokes ordinary clients or screen-lock devices as Hui", async () => {
  const items = [
    { id: "ordinary", current: true, trusted: false, trust_expires_at: "" },
    { id: "screen", current: false, trusted: true, trust_expires_at: expires },
    { id: "paired", current: false, trusted: true, trust_expires_at: "", created_at: "today", last_used: "now" },
  ];
  const { app } = await openConsole({
    kv, password: true, location: settings,
    api: { ...capable, "GET /auth/devices": { body: { managed: true, items } } },
  });
  await app.waitFor("id:trusted-devices");
  await app.press("id:trusted-devices");
  await app.waitFor("id:revoke-paired");
  expect(app.count("id:revoke-ordinary")).toBe(0);
  expect(app.count("id:revoke-screen")).toBe(0);
});
