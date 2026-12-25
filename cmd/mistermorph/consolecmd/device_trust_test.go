package consolecmd

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/spf13/viper"
)

func trustServer(t *testing.T, dir, password string) (*server, http.Handler) {
	t.Helper()
	v, _ := newPasswordVerifier(password, "")
	s := &server{cfg: serveConfig{basePath: "/", password: password, sessionTTL: time.Minute}, password: v, sessions: newSessionStore(dir), streamTickets: newSessionStore(""), limiter: newLoginLimiter()}
	s.limiter.delayMax = 0
	t.Cleanup(func() { s.sessions.Close() })
	return s, s.handler()
}

func trustRequest(t *testing.T, h http.Handler, path, access string, body any, status int) map[string]any {
	t.Helper()
	b, _ := json.Marshal(body)
	method := "POST"
	if body == nil {
		method = "GET"
	}
	req := httptest.NewRequest(method, "/api/auth/"+path, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != status {
		t.Fatalf("%s status %d want %d", path, rec.Code, status)
	}
	var m map[string]any
	json.Unmarshal(rec.Body.Bytes(), &m)
	return m
}

func trustEnroll(t *testing.T, h http.Handler) (*ecdsa.PrivateKey, map[string]any) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	m := trustRequest(t, h, "login", "", map[string]string{"password": "fixture", "device_key": base64.RawURLEncoding.EncodeToString(pub), "device_scope": "http://127.0.0.1:8765/api"}, 200)
	if m["device_id"] == nil || m["server_key"] == nil {
		t.Fatal("explicit enrollment returned an ordinary unrevocable session")
	}
	return k, m
}

func trustProof(t *testing.T, h http.Handler, k *ecdsa.PrivateKey, m map[string]any) map[string]any {
	t.Helper()
	return trustActionProof(t, h, k, m, "renew")
}

func trustActionProof(t *testing.T, h http.Handler, k *ecdsa.PrivateKey, m map[string]any, purpose string) map[string]any {
	t.Helper()
	nonce := make([]byte, 32)
	rand.Read(nonce)
	req := map[string]any{"id": m["device_id"], "nonce": base64.RawURLEncoding.EncodeToString(nonce)}
	ch := trustRequest(t, h, "device/challenge", "", req, 200)
	req["challenge"] = ch["challenge"]
	digest := sha256.Sum256([]byte("MorphHui/v1/console/" + purpose + "\n" + m["device_id"].(string) + "\n" + req["nonce"].(string) + "\n" + ch["challenge"].(string) + "\nhttp://127.0.0.1:8765/api"))
	sig, _ := ecdsa.SignASN1(rand.Reader, k, digest[:])
	req["signature"] = base64.RawURLEncoding.EncodeToString(sig)
	req["forget"] = purpose == "forget"
	return req
}

func TestTrustedDeviceLifecycle(t *testing.T) {
	dir := t.TempDir()
	s, h := trustServer(t, dir, "fixture")
	k, m := trustEnroll(t, h)
	first := m["access_token"].(string)
	trustRequest(t, h, "me", first, nil, 200)
	s.sessions.Close()
	s, h = trustServer(t, dir, "fixture")
	clock := newControlledClock(time.Now().Add(2 * time.Minute))
	s.sessions.now = clock.Now
	trustRequest(t, h, "me", first, nil, 401)
	req := trustProof(t, h, k, m)
	fresh := trustRequest(t, h, "device/renew", "", req, 200)["access_token"].(string)
	trustRequest(t, h, "device/renew", "", req, 409)
	trustRequest(t, h, "me", fresh, nil, 200)
	_, other := trustEnroll(t, h)
	control := trustRequest(t, h, "login", "", map[string]string{"password": "fixture"}, 200)["access_token"].(string)
	trustRequest(t, h, "devices", "", nil, 401)
	list := trustRequest(t, h, "devices", control, nil, 200)
	if len(list["items"].([]any)) != 2 {
		t.Fatal("bad device count")
	}
	pending := trustProof(t, h, k, m)
	trustRequest(t, h, "devices/revoke", control, map[string]any{"id": m["device_id"]}, 200)
	trustRequest(t, h, "me", fresh, nil, 401)
	trustRequest(t, h, "device/renew", "", pending, 401)
	trustRequest(t, h, "me", other["access_token"].(string), nil, 200)
	trustRequest(t, h, "me", control, nil, 200)
}

func TestTrustedDeviceRejections(t *testing.T) {
	dir := t.TempDir()
	s, h := trustServer(t, dir, "fixture")
	k, m := trustEnroll(t, h)
	_, second := trustEnroll(t, h)
	first := m["access_token"].(string)
	trustRequest(t, h, "login", "", map[string]string{"password": "wrong", "device_key": "x"}, 401)
	trustRequest(t, h, "login", "", map[string]string{"password": "fixture", "device_key": "x"}, 400)
	trustRequest(t, h, "devices/revoke", "", map[string]any{"id": m["device_id"]}, 401)
	trustRequest(t, h, "device/renew", "", trustProof(t, h, k, second), 401)
	c := trustProof(t, h, k, m)
	clock := newControlledClock(time.Now().Add(65 * time.Second))
	s.sessions.now = clock.Now
	trustRequest(t, h, "device/renew", "", c, 409)
	s.sessions.now = time.Now
	ticket := httptest.NewRequest("POST", "/api/stream/ticket", nil)
	ticket.Header.Set("Authorization", "Bearer "+first)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, ticket)
	var b map[string]string
	json.Unmarshal(w.Body.Bytes(), &b)
	if b["ticket"] == "" {
		t.Fatal("no stream ticket")
	}
	trustRequest(t, h, "logout", first, map[string]any{}, 200)
	trustRequest(t, h, "me", first, nil, 401)
	trustRequest(t, h, "device/challenge", "", map[string]any{"id": m["device_id"], "nonce": c["nonce"]}, 401)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/api/stream/ws?task_id=x&ticket="+b["ticket"], nil))
	if w.Code != 401 {
		t.Fatalf("logout left ticket usable: %d", w.Code)
	}
	s.sessions.Close()
	_, h = trustServer(t, dir, "different")
	trustRequest(t, h, "me", second["access_token"].(string), nil, 401)
	trustRequest(t, h, "device/challenge", "", map[string]any{"id": second["device_id"], "nonce": c["nonce"]}, 401)
}

func TestTrustedDeviceSimultaneousRenewals(t *testing.T) {
	_, h := trustServer(t, t.TempDir(), "fixture")
	k, m := trustEnroll(t, h)
	req := trustProof(t, h, k, m)
	raw, _ := json.Marshal(req)
	results := make(chan int, 2)
	for range 2 {
		go func() {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest("POST", "/api/auth/device/renew", bytes.NewReader(raw)))
			results <- w.Code
		}()
	}
	codes := []int{<-results, <-results}
	slices.Sort(codes)
	if !slices.Equal(codes, []int{http.StatusOK, http.StatusConflict}) {
		t.Fatalf("expected one accepted proof and one replay, got %v", codes)
	}
}

// Optional interoperability gate: compile production Android protocol code,
// substitute an ephemeral JVM key, and use a loopback-only test server.
func TestTrustedDeviceJavaClient(t *testing.T) {
	root := os.Getenv("HUI_ANDROID_TEST_ROOT")
	if root == "" {
		t.Skip("set HUI_ANDROID_TEST_ROOT to web/console-nsh/android")
	}
	_, h := trustServer(t, t.TempDir(), "fixture")
	// Drop one request on each leg. Then substitute an unverified success
	// on each final leg, without forwarding the mutation to the real handler.
	var challenge, finish atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/device/challenge":
			if challenge.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
		case "/api/auth/device/renew":
			switch finish.Add(1) {
			case 1:
				w.WriteHeader(503)
				return
			case 2, 4:
				writeJSON(w, 200, map[string]any{"ok": true, "account": "console", "access_token": deviceRandom(), "expires_at": time.Now().Add(time.Minute).Format(time.RFC3339)})
				return
			}
		}
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()
	classes := t.TempDir()
	dir := "com/mistermorph/console/"
	cmd := exec.Command("javac", "-d", classes, filepath.Join(root, "src", dir, "Json.java"), filepath.Join(root, "src", dir, "DeviceProof.java"), filepath.Join(root, "test", dir, "DeviceProofTest.java"))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("compile: %s", out)
	}
	cmd = exec.Command("java", "-cp", classes, "com.mistermorph.console.DeviceProofTest", ts.URL+"/api")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("interop: %s", out)
	}
}

func TestTrustedDeviceDisabledAndUnavailable(t *testing.T) {
	s, h := trustServer(t, t.TempDir(), "fixture")
	_, m := trustEnroll(t, h)
	if err := s.disableDevices(); err != nil {
		t.Fatal(err)
	}
	trustRequest(t, h, "me", m["access_token"].(string), nil, 401)
	if trustRequest(t, h, "config", "", nil, 200)["device_trust"] != false {
		t.Fatal("opt-in still offered")
	}
	s.sessions.Close()
	trustRequest(t, h, "me", m["access_token"].(string), nil, 503)
	_, open := trustServer(t, t.TempDir(), "")
	if trustRequest(t, open, "config", "", nil, 200)["device_trust"] != false {
		t.Fatal("passwordless trust offered")
	}
	if trustRequest(t, open, "login", "", map[string]string{"device_key": "not-a-key"}, 200)["device_id"] != nil {
		t.Fatal("unverified enrollment")
	}
}

func TestTrustedDeviceInterruptedByRestart(t *testing.T) {
	dir := t.TempDir()
	s, h := trustServer(t, dir, "fixture")
	key, enrollment := trustEnroll(t, h)
	before := trustProof(t, h, key, enrollment)
	s.sessions.Close()
	_, h = trustServer(t, dir, "fixture")
	// The old one-time challenge is gone, not the Android key. Retry with a
	// fresh challenge instead of making the user enter the password again.
	trustRequest(t, h, "device/renew", "", before, 409)
	trustRequest(t, h, "device/renew", "", trustProof(t, h, key, enrollment), 200)
}

func TestTrustedDevicePasswordSave(t *testing.T) {
	dir := t.TempDir()
	config := filepath.Join(dir, "isolated.yaml")
	if err := os.WriteFile(config, []byte("console:\n  password: fixture\n"), 0600); err != nil {
		t.Fatal(err)
	}
	prior := viper.Get("config")
	viper.Set("config", config)
	t.Cleanup(func() { viper.Set("config", prior) })
	_, h := trustServer(t, dir, "fixture")
	_, enrollment := trustEnroll(t, h)
	other := trustRequest(t, h, "login", "", map[string]string{"password": "fixture"}, 200)["access_token"].(string)
	req := httptest.NewRequest("PUT", "/api/settings/console", bytes.NewBufferString(`{"new_password":"replacement-fixture"}`))
	req.Header.Set("Authorization", "Bearer "+other)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != 200 {
		t.Fatalf("password change status %d", w.Code)
	}
	trustRequest(t, h, "me", enrollment["access_token"].(string), nil, 401)
	trustRequest(t, h, "me", other, nil, 200)
	trustRequest(t, h, "login", "", map[string]string{"password": "fixture"}, 503)
	trustRequest(t, h, "devices/trust", other, map[string]string{"password": "fixture", "public_key": newTrustTestKey(t).public}, 503)
	if trustRequest(t, h, "config", "", nil, 200)["device_trust"] != false {
		t.Fatal("old verifier can still enroll")
	}
}

func TestTrustedDeviceCanonicalScope(t *testing.T) {
	for _, v := range []string{"http://127.0.0.1:8765/api/../api", "https://console.test/./api", "https://console.test//api", "https://console.test/%2e%2e/api", "https://console.test/%61pi", "https://console.test/api?", "https://console.test/api#", `https://console.test/x\y/api`, "https://console.test:99999/api"} {
		if deviceScope(v) {
			t.Errorf("accepted noncanonical scope %q", v)
		}
	}
	for _, v := range []string{"http://127.0.0.1:8765/api", "https://console.test/a.b/api"} {
		if !deviceScope(v) {
			t.Errorf("rejected canonical scope %q", v)
		}
	}
	_, h := trustServer(t, t.TempDir(), "fixture")
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	trustRequest(t, h, "login", "", map[string]string{"password": "fixture", "device_key": base64.RawURLEncoding.EncodeToString(pub), "device_scope": "http://127.0.0.1:8765/api/../api"}, 400)
}

func TestTrustedDeviceNoBearerExtension(t *testing.T) {
	dir := t.TempDir()
	s, h := trustServer(t, dir, "fixture")
	clock := newControlledClock(time.Now().UTC().Truncate(time.Second))
	s.sessions.now = clock.Now
	k, grant := trustEnroll(t, h)
	token := grant["access_token"].(string)
	ordinary := trustRequest(t, h, "login", "", map[string]string{"password": "fixture"}, 200)
	s.sessions.Close()
	s, h = trustServer(t, dir, "fixture")
	s.sessions.now = clock.Now
	clock.Advance(40 * time.Second)
	if trustRequest(t, h, "renew", token, struct{}{}, 200)["expires_at"] != grant["expires_at"] {
		t.Error("device bearer extended without device proof")
	}
	other := ordinary["access_token"].(string)
	if trustRequest(t, h, "renew", other, struct{}{}, 200)["expires_at"] == ordinary["expires_at"] {
		t.Error("ordinary renewal stopped working")
	}
	clock.Advance(21 * time.Second)
	trustRequest(t, h, "me", token, nil, 401)
	trustRequest(t, h, "renew", token, struct{}{}, 401)
	trustRequest(t, h, "me", other, nil, 200)
	fresh := trustRequest(t, h, "device/renew", "", trustProof(t, h, k, grant), 200)["access_token"].(string)
	trustRequest(t, h, "me", fresh, nil, 200)
	trustRequest(t, h, "devices/revoke", other, map[string]any{"id": grant["device_id"]}, 200)
	trustRequest(t, h, "renew", fresh, struct{}{}, 401)
}

func TestTrustedDeviceBoundsOfflineExposure(t *testing.T) {
	s, h := trustServer(t, t.TempDir(), "fixture")
	s.cfg.sessionTTL = 7 * 24 * time.Hour
	clock := newControlledClock(time.Now().UTC().Truncate(time.Second))
	s.sessions.now = clock.Now
	k, m := trustEnroll(t, h)
	ordinary := trustRequest(t, h, "login", "", map[string]string{"password": "fixture"}, 200)
	for range 2 {
		clock.Advance(15*time.Minute + time.Second)
		trustRequest(t, h, "me", m["access_token"].(string), nil, 401)
		trustRequest(t, h, "me", ordinary["access_token"].(string), nil, 200)
		fresh := trustRequest(t, h, "device/renew", "", trustProof(t, h, k, m), 200)
		m["access_token"] = fresh["access_token"]
	}
}

func TestTrustedDeviceForgetReceipt(t *testing.T) {
	for _, tc := range []struct{ name, trigger string }{
		{"failed", `SELECT RAISE(ABORT, 'fixture')`},
		{"skipped", `SELECT RAISE(IGNORE)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, h := trustServer(t, t.TempDir(), "fixture")
			k, m := trustEnroll(t, h)
			db := s.sessions.db
			if _, err := db.Exec(`CREATE TRIGGER deny_forget BEFORE DELETE ON console_devices BEGIN ` + tc.trigger + `; END`); err != nil {
				t.Fatal(err)
			}
			attempt := func(code int) map[string]any {
				req := trustActionProof(t, h, k, m, "forget")
				return trustRequest(t, h, "device/renew", "", req, code)
			}
			if result := attempt(http.StatusServiceUnavailable); result["receipt"] != nil || result["ok"] == true {
				t.Fatal("failed deletion was acknowledged")
			}
			access := m["access_token"].(string)
			trustRequest(t, h, "me", access, nil, http.StatusOK)
			if _, err := db.Exec(`DROP TRIGGER deny_forget`); err != nil {
				t.Fatal(err)
			}
			if result := attempt(http.StatusOK); result["ok"] != true || result["receipt"] == nil {
				t.Fatal("no receipt for completed deletion")
			}
			trustRequest(t, h, "me", access, nil, http.StatusUnauthorized)
			var n int
			if err := db.QueryRow(`SELECT count(*) FROM console_devices WHERE id=?`, m["device_id"]).Scan(&n); err != nil || n != 0 {
				t.Fatalf("grant remains after receipt: count=%d err=%v", n, err)
			}
		})
	}
}

func TestScopedGrantsAndConsoleClientsStaySeparate(t *testing.T) {
	s, h := trustServer(t, t.TempDir(), "fixture")
	key, grant := trustEnroll(t, h)
	phone := grant["access_token"].(string)
	web := trustRequest(t, h, "login", "", map[string]any{
		"password": "fixture", "device": map[string]string{"id": testLaptopID, "platform": "web"},
	}, 200)["access_token"].(string)
	clientKey := newTrustTestKey(t)
	body := map[string]string{"password": "fixture", "public_key": clientKey.public}
	trustRequest(t, h, "devices/trust", phone, body, 400)
	trustRequest(t, h, "devices/trust", web, body, 200)
	legacy := trustRequest(t, h, "devices", phone, nil, 200)["items"].([]any)
	if len(legacy) != 1 || legacy[0].(map[string]any)["current"] != true || legacy[0].(map[string]any)["last_used"] == nil {
		t.Fatal("scoped caller lost the original grant list")
	}
	all := trustRequest(t, h, "devices", web, nil, 200)
	if all["managed"] != true || len(all["items"].([]any)) != 2 {
		t.Fatal("identified client cannot manage both devices")
	}
	for _, row := range all["items"].([]any) {
		item := row.(map[string]any)
		if item["trusted"] != true || item["current"] != (item["id"] == s.sessions.DeviceOf(web)) {
			t.Fatal("wrong trust or current device")
		}
	}
	pending := trustProof(t, h, key, grant)
	trustRequest(t, h, "devices/revoke", web, map[string]bool{"others": true}, 200)
	trustRequest(t, h, "me", phone, nil, 401)
	trustRequest(t, h, "device/renew", "", pending, 401)
	trustRequest(t, h, "me", web, nil, 200)
	key, grant = trustEnroll(t, h)
	phone = grant["access_token"].(string)
	trustRequest(t, h, "devices/revoke", phone, map[string]bool{"others": true}, 200)
	trustRequest(t, h, "me", web, nil, 401)
	trustRequest(t, h, "device/renew", "", trustProof(t, h, key, grant), 200)
}

func TestLockedStartupDoesNotEraseScopedTrust(t *testing.T) {
	dir := t.TempDir()
	s, h := trustServer(t, dir, "fixture")
	key, grant := trustEnroll(t, h)
	ordinary := trustRequest(t, h, "login", "", map[string]string{"password": "fixture"}, 200)["access_token"].(string)
	s.sessions.Close()
	locked := &server{cfg: serveConfig{basePath: "/", authUnavailable: "unavailable"}, sessions: newSessionStore(dir)}
	t.Cleanup(func() { locked.sessions.Close() })
	h = locked.handler()
	trustRequest(t, h, "me", ordinary, nil, 200)
	trustRequest(t, h, "me", grant["access_token"].(string), nil, 401)
	trustRequest(t, h, "device/challenge", "", map[string]any{"id": grant["device_id"], "nonce": deviceRandom()}, 503)
	locked.sessions.Close()
	_, h = trustServer(t, dir, "fixture")
	trustRequest(t, h, "me", ordinary, nil, 200)
	proof := trustProof(t, h, key, grant)
	renew := trustRequest(t, h, "device/renew", "", proof, 200)
	// A newly generated signing key could still verify the phone's proof,
	// but its receipt would not match the installation pinned at enrollment.
	pub, err := base64.RawURLEncoding.DecodeString(grant["server_key"].(string))
	if err != nil || deviceKey(pub) == nil {
		t.Fatal("invalid server key")
	}
	message := "MorphHui/v1/console/renewed\n" + grant["device_id"].(string) + "\n" + proof["nonce"].(string) + "\n" + proof["challenge"].(string) +
		"\nhttp://127.0.0.1:8765/api\n" + renew["access_token"].(string) + "\n" + renew["expires_at"].(string)
	digest := sha256.Sum256([]byte(message))
	sig, err := base64.RawURLEncoding.DecodeString(renew["receipt"].(string))
	if err != nil || !ecdsa.VerifyASN1(deviceKey(pub), digest[:], sig) {
		t.Fatal("renewal receipt does not match the original pin")
	}
}
