package consolecmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/channelopts"
	"github.com/quailyquaily/mistermorph/internal/configsettings"
	"github.com/quailyquaily/mistermorph/internal/configutil"
	"github.com/quailyquaily/mistermorph/internal/secref"
	"github.com/spf13/viper"
)

func TestConsoleWeComSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const original = "console:\n  managed_runtimes: [telegram]\nwecom:\n  unrelated: preserve\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	prev := viper.Get("config")
	viper.Set("config", path)
	t.Cleanup(func() { viper.Set("config", prev) })
	store := &consoleSettingsTestOSStore{}
	srv := &server{secretStore: store}
	save := func(body string, wantCode int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.handleConsoleSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings/console", strings.NewReader(body)))
		if rec.Code != wantCode {
			t.Fatalf("PUT status = %d, want %d", rec.Code, wantCode)
		}
		return rec
	}

	const first = "mock-wecom-secret-first"
	const second = "mock-wecom-secret-second"
	assertView := func(rec *httptest.ResponseRecorder, enabled bool) {
		t.Helper()
		if strings.Contains(rec.Body.String(), first) || strings.Contains(rec.Body.String(), second) ||
			strings.Contains(rec.Body.String(), "${secret:") {
			t.Fatal("settings response exposes secret data")
		}
		var payload configsettings.ViewPayload
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Values["wecom.chat.enabled"] != enabled || payload.Values["wecom.chat.bot_id"] != "bot-example" ||
			payload.Values["wecom.chat.secret"] != "" || !payload.FieldStates["wecom.chat.secret"].Configured ||
			payload.FieldStates["wecom.chat.secret"].Source != configsettings.SourceConfigOSRef ||
			!reflect.DeepEqual(payload.Values["wecom.chat.allowed_user_ids"], []any{"Alice", "bob"}) ||
			!reflect.DeepEqual(payload.Values["wecom.chat.allowed_group_ids"], []any{"Group-A"}) {
			t.Fatal("WeCom settings round trip differs from saved values")
		}
	}

	assertView(save(`{"config_changes":{"wecom.chat.bot_id":"bot-example","wecom.chat.secret":"`+first+`","wecom.chat.allowed_user_ids":["Alice","bob"],"wecom.chat.allowed_group_ids":["Group-A"]}}`, http.StatusOK), false)
	assertView(save(`{"config_changes":{"wecom.chat.enabled":true}}`, http.StatusOK), true)
	assertView(save(`{"config_changes":{"wecom.chat.secret":"`+second+`"}}`, http.StatusOK), true)
	rec := httptest.NewRecorder()
	srv.handleConsoleSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings/console", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d", rec.Code)
	}
	assertView(rec, true)
	if len(store.puts) != 2 || len(store.deletes) != 1 || store.deletes[0] != store.puts[0] ||
		store.values[store.puts[1]] != second || revealableSecretPath("wecom.chat.secret") {
		t.Fatal("secret was exposed or incorrectly rotated")
	}

	read := func() string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	persisted := read()
	if strings.Contains(persisted, first) || strings.Contains(persisted, second) || !strings.Contains(persisted, "unrelated: preserve") ||
		!strings.Contains(persisted, secref.OSSecretRef(store.puts[1])) {
		t.Fatal("configuration did not preserve the opaque reference and unrelated fields")
	}
	reader := viper.New()
	source := secref.NewDefaultSourceWithOSStore(secref.AWSSecretsManagerConfig{}, store)
	if err := configutil.ReadExpandedConfigWithSource(reader, path, source, nil); err != nil {
		t.Fatal(err)
	}
	opts, _ := channelopts.WeComOptionsFromReader(reader)
	kinds, err := managedRuntimeKindsFromReader(reader)
	if err != nil || !reflect.DeepEqual(kinds, []string{"telegram", "wecom"}) ||
		opts.BotID != "bot-example" || opts.Secret != second ||
		!reflect.DeepEqual(opts.AllowedGroupIDs, []string{"Group-A"}) {
		t.Fatal("managed runtime did not receive the enabled bot and resolved settings")
	}
	reader.Set("wecom.chat.enabled", false)
	kinds, err = managedRuntimeKindsFromReader(reader)
	if err != nil || !reflect.DeepEqual(kinds, []string{"telegram"}) {
		t.Fatal("credentials enabled the bot without its opt-in")
	}

	store.putErr = secref.ErrOSStoreUnavailable
	failed := save(`{"config_changes":{"wecom.chat.secret":"mock-unavailable"}}`, http.StatusBadRequest)
	if strings.Contains(failed.Body.String(), "mock-unavailable") || read() != persisted {
		t.Fatal("a keyring failure leaked credentials or wrote the config")
	}
	srv.secretStore = nil
	save(`{"config_changes":{"wecom.chat.secret":"mock-no-store"}}`, http.StatusBadRequest)
	if read() != persisted {
		t.Fatal("a missing OS store let the credential fall back to plaintext")
	}
}
