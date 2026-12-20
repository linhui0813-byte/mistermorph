package consolecmd

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/wecom"
	"github.com/spf13/viper"
)

func TestWeComFactoryAlertPolicy(t *testing.T) {
	reader := viper.New()
	reader.Set("file_state_dir", t.TempDir())
	reader.Set("wecom.verified_factory_limit", 512)
	reader.Set("guard.enabled", true)
	reader.Set("guard.redaction.enabled", true)
	reader.Set("guard.redaction.patterns", []map[string]string{{"name": "fixture", "re": "FT101"}})
	var config wecom.Config
	configureFactoryAlerts(reader, &config, true)
	if config.FactoryLimit != 512 || config.ProactiveLimit != 0 || config.Heartbeat || config.FactoryCheck == nil {
		t.Fatal("wrong delivery policy")
	}
	if !config.FactoryCheck(t.Context(), "MisterMorph Factory: FT1: edited. No action needed.") || config.FactoryCheck(t.Context(), "MisterMorph Factory: FT101: edited. No action needed.") {
		t.Fatal("Guard output check")
	}
	configureFactoryAlerts(reader, &config, false)
	if config.FactoryCheck != nil {
		t.Fatal("unauthenticated delivery")
	}
	for _, key := range []string{"guard.enabled", "guard.redaction.enabled"} {
		reader.Set(key, false)
		configureFactoryAlerts(reader, &config, true)
		if config.FactoryCheck != nil {
			t.Fatal("missing policy", key)
		}
		reader.Set(key, true)
	}
	for _, action := range []string{"check_private_delivery", "confirm_private_delivery", "enable_board_alerts", "disable_board_alerts", "enable_factory_alerts", "disable_factory_alerts", "enable_task_alerts", "disable_task_alerts"} {
		req := httptest.NewRequest(http.MethodPost, "/settings/wecom", strings.NewReader(`{"action":"`+action+`","factory_revision":"test"}`))
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		(&server{}).handleWeCom(w, req)
		if w.Code != http.StatusForbidden {
			t.Fatal("anonymous control")
		}
	}
}
