package consolecmd

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/channelruntime/wecom"
	"github.com/quailyquaily/mistermorph/internal/configstore"
	"github.com/quailyquaily/mistermorph/internal/secref"
	"github.com/spf13/viper"
)

type wecomTestTransport func(*http.Request) (*http.Response, error)

func (fn wecomTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestWeComSettingsAndTestMessage(t *testing.T) {
	const (
		firstKey    = "ft2-fixture-first"
		secondKey   = "ft2-fixture-second"
		base        = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key="
		settings    = "/api/settings/console"
		testMessage = "/api/settings/wecom/test"
		wechatToken = "independent-personal-wechat-token"
	)
	path := configstore.DBConfigPath(t.TempDir())
	if err := configstore.WriteFile(path, []byte("wechat:\n  bot_id: test-personal-bot\n  bot_token: "+wechatToken+"\n")); err != nil {
		t.Fatal(err)
	}
	prev := viper.Get("config")
	viper.Set("config", path)
	t.Cleanup(func() { viper.Set("config", prev) })

	store := &consoleSettingsTestOSStore{}
	var sent []string
	var transportErr error
	status, reply, redirect := http.StatusOK, `{"errcode":0}`, ""
	transport := wecomTestTransport(func(r *http.Request) (*http.Response, error) {
		sent = append(sent, r.URL.String())
		body, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
			!strings.Contains(string(body), `"msgtype":"text"`) || !strings.Contains(string(body), "WeCom test message") {
			t.Errorf("unexpected test request: %s %s", r.Method, body)
		}
		if transportErr != nil {
			return nil, transportErr
		}
		header := http.Header{}
		if redirect != "" {
			header.Set("Location", redirect)
		}
		return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(reply))}, nil
	})
	makeHandler := func() http.Handler {
		return (&server{cfg: serveConfig{configPath: path, basePath: "/"}, secretStore: store, wecomTransport: transport}).handler()
	}
	handler := makeHandler()
	call := func(method, uri, body string, wantStatus int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(method, uri, strings.NewReader(body)))
		got := rec.Body.String()
		if rec.Code != wantStatus {
			t.Fatalf("%s %s status = %d, want %d: %s", method, uri, rec.Code, wantStatus, got)
		}
		for _, secret := range []string{firstKey, secondKey, wechatToken} {
			if strings.Contains(got, secret) {
				t.Fatal("HTTP response exposed a fixture secret")
			}
		}
		return got
	}
	checkConfigured := func(payload string, want bool) {
		t.Helper()
		var view struct {
			WeCom  map[string]bool `json:"wecom"`
			WeChat struct {
				BotID string `json:"bot_id"`
			} `json:"wechat"`
		}
		if err := json.Unmarshal([]byte(payload), &view); err != nil {
			t.Fatal(err)
		}
		got, ok := view.WeCom["configured"]
		if !ok || got != want || len(view.WeCom) != 1 || view.WeChat.BotID != "test-personal-bot" {
			t.Fatalf("unexpected WeCom or personal WeChat state: %+v", view)
		}
	}
	update := func(value string, wantCode int) string {
		t.Helper()
		raw, _ := json.Marshal(map[string]string{"wecom_webhook": value})
		return call(http.MethodPut, settings, string(raw), wantCode)
	}

	emptyState := readWeComReloadState(path)
	checkConfigured(call(http.MethodGet, settings, "", 200), false)
	call(http.MethodPost, testMessage, "{}", 409)
	update("http://qyapi.weixin.qq.com/cgi-bin/webhook/send?key="+firstKey, 400)
	update(base+firstKey+"&key="+secondKey, 400)
	if len(store.puts) != 0 || len(sent) != 0 {
		t.Fatal("invalid and missing webhooks should never be stored or sent")
	}
	store.putErr = errors.New("storage refused " + base + firstKey)
	update(base+firstKey, 503)
	checkConfigured(call(http.MethodGet, settings, "", 200), false)
	store.putErr = nil
	checkConfigured(update(base+firstKey, 200), true)
	firstID := store.puts[0]
	update("  ", 400)
	firstState := readWeComReloadState(path)
	if !emptyState.sameRuntimeSettings(firstState) {
		t.Fatal("saving the webhook would restart the scheduler")
	}
	reader, err := loadConsoleRuntimeConfig(path, nil)
	if err != nil {
		t.Fatalf("load runtime config without a real keyring: %v", err)
	}
	if wecom.ConfigPath(reader) != path || reader.GetString(secref.WeComWebhookPath) != "" {
		t.Fatal("runtime did not retain the config location or resolved the private webhook")
	}
	for _, value := range []string{base + firstKey, firstKey} {
		raw, err := configstore.ReadFile(path)
		if err != nil || strings.Contains(string(raw), value) {
			t.Fatalf("config did not retain only a keyring reference: %v", err)
		}
	}
	handler = makeHandler()
	checkConfigured(call(http.MethodGet, settings, "", 200), true)
	if got := call(http.MethodGet, "/api/secrets/keys", "", 200); strings.Contains(got, firstID) ||
		strings.Contains(got, secref.WeComWebhookPath) {
		t.Fatal("WeCom webhook was listed in the secret picker")
	}
	call(http.MethodPost, "/api/secrets/reveal", `{"path":"secrets.wecom_group_webhook"}`, 400)
	call(http.MethodPut, "/api/setup/secret", `{"field_path":["secrets","wecom_group_webhook"],"value":"replacement"}`, 400)

	call(http.MethodPost, testMessage, "{}", 200)
	reply = `{"errcode":93000,"errmsg":"rejected ` + base + firstKey + `"}`
	if got := call(http.MethodPost, testMessage, "{}", 502); !strings.Contains(got, "93000") {
		t.Fatal("WeCom rejection code was missing")
	}
	status, reply, redirect = http.StatusTemporaryRedirect, "", "https://example.invalid/?key="+firstKey
	call(http.MethodPost, testMessage, "{}", 502)
	transportErr = errors.New("connection failed for " + base + firstKey)
	if got := call(http.MethodPost, testMessage, "{}", 502); !strings.Contains(got, "could not reach WeCom") {
		t.Fatal("redacted transport error was missing")
	}
	transportErr = nil
	if len(sent) != 4 {
		t.Fatalf("test attempts = %d, want 4", len(sent))
	}
	status, reply, redirect = http.StatusOK, `{"errcode":0}`, ""

	checkConfigured(update(base+secondKey, 200), true)
	secondState := readWeComReloadState(path)
	if !firstState.sameRuntimeSettings(secondState) {
		t.Fatal("rotating the webhook would restart the scheduler")
	}
	if len(store.deletes) != 1 || store.deletes[0] != firstID {
		t.Fatal("replacing the webhook did not remove its former secret")
	}
	call(http.MethodPost, testMessage, "{}", 200)
	if len(sent) != 5 || sent[0] != base+firstKey || sent[4] != base+secondKey {
		t.Fatal("test did not use the saved destination")
	}
	checkConfigured(update("", 200), false)
	if !secondState.sameRuntimeSettings(readWeComReloadState(path)) {
		t.Fatal("removing the webhook would restart the scheduler")
	}
	handler = makeHandler()
	checkConfigured(call(http.MethodGet, settings, "", 200), false)
	call(http.MethodPost, testMessage, "{}", 409)
	raw, err := configstore.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), wechatToken) || len(store.values) != 0 || len(sent) != 5 {
		t.Fatalf("removal should clear only the WeCom destination: %v", err)
	}

	call(http.MethodPut, settings, `{"wecom_webhook":"`+base+firstKey+`","telegram":{"allowed_chat_ids":["42"]}}`, 200)
	if emptyState.sameRuntimeSettings(readWeComReloadState(path)) {
		t.Fatal("a concurrent change to another channel was swallowed")
	}
}
