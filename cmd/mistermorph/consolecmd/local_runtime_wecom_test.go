package consolecmd

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/quailyquaily/mistermorph/internal/configstore"
	cronstore "github.com/quailyquaily/mistermorph/internal/cron"
	"github.com/quailyquaily/mistermorph/internal/secref"
)

func TestConsoleLocalJobDeliversWeComCompletion(t *testing.T) {
	t.Setenv(secref.OSStoreDisabledEnv, "1")
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request struct{ Stream bool }
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			http.Error(w, "invalid model request", http.StatusBadRequest)
			return
		}
		const final = `{"type":"final","output":"No changes needed."}`
		if request.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "data: {\"id\":\"mock\",\"choices\":[{\"index\":0,\"delta\":{\"content\":%q},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", final)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"mock","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}]}`, final)
	}))
	t.Cleanup(model.Close)

	const token = "fixture-runtime-token"
	configPath := configstore.DBConfigPath(t.TempDir())
	config := fmt.Sprintf(`
llm:
  provider: openai
  model: test-model
  api_key: fixture-model-key
  endpoint: %q
file_cache_dir: %q
workspace_dir: %q
heartbeat:
  enabled: false
cron:
  enabled: true
  max_concurrency: 1
contacts:
  agent_link:
    enabled: false
server:
  auth_token: %q
`, model.URL+"/v1", t.TempDir(), t.TempDir(), token)
	writeConfig := func(extra string) {
		t.Helper()
		if err := configstore.WriteFile(configPath, []byte(config+extra)); err != nil {
			t.Fatal(err)
		}
	}
	writeConfig("")
	cfg := serveConfig{configPath: configPath}
	reader, err := loadConsoleRuntimeConfig(cfg.configPath, cfg.runtimeOverrides)
	if err != nil {
		t.Fatal(err)
	}
	previousLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	runtime, err := newConsoleLocalRuntime(cfg, reader)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(runtime.Close)

	// Substitute the I/O dependencies without setting the runtime's config path.
	runtime.stopAwarenessLoop()
	const ref = "fixture-wecom-reference"
	const webhook = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=fixture-group-bot"
	runtime.wecomChannel.Store = &consoleSettingsTestOSStore{values: map[string]string{ref: webhook}}
	var messages []string
	runtime.wecomChannel.Transport = wecomTestTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		var message struct {
			Type string `json:"msgtype"`
			Text struct{ Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&message); err != nil {
			return nil, err
		}
		if r.Method != http.MethodPost || r.URL.String() != webhook || message.Type != "text" {
			t.Error("unexpected request to the mock WeCom recipient")
		}
		messages = append(messages, message.Text.Content)
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0}`))}, nil
	})
	runtime.reloadAwarenessLoop()

	store := cronstore.NewStore(runtime.runtimePaths.CronPath)
	t.Cleanup(store.Close)
	jobs := []cronstore.Task{
		{ID: "unconfigured", Title: "Unconfigured check", Content: "Check for changes.", Triggers: []cronstore.Trigger{}, NotifyWeCom: true},
		{ID: "selected", Title: "Selected check", Content: "Check for changes.", Triggers: []cronstore.Trigger{}, NotifyWeCom: true},
		{ID: "unselected", Title: "Unselected check", Content: "Check for changes.", Triggers: []cronstore.Trigger{}},
	}
	if err := store.Write(cronstore.File{Tasks: jobs}); err != nil {
		t.Fatal(err)
	}
	runJob := func(id string) string {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		req := httptest.NewRequestWithContext(ctx, http.MethodPost, "/todo/tasks/"+id+"/run", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		runtime.currentHandler().ServeHTTP(rec, req)
		var accepted struct {
			RunID string `json:"run_id"`
		}
		if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &accepted) != nil || accepted.RunID == "" {
			t.Fatalf("start job %q: HTTP %d %s", id, rec.Code, rec.Body)
		}
		for ctx.Err() == nil {
			run, found, err := store.LatestRun(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if found && run.RunID == accepted.RunID && run.FinishedAt != "" {
				if run.Status != cronstore.RunStatusDone {
					t.Fatalf("job %q ended as %s: %s", id, run.Status, run.Error)
				}
				return run.RunID
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("job %q did not finish", id)
		return ""
	}

	runJob("unconfigured")
	runtime.stopAwarenessLoop() // Join the worker before checking for unexpected posts.
	if len(messages) != 0 {
		t.Fatalf("empty WeCom config sent %d messages", len(messages))
	}
	if err := (&server{cfg: cfg, localRuntime: runtime}).reloadRuntimeConfig(); err != nil {
		t.Fatal(err)
	}
	// Webhook-only saves do not reload the scheduler. The next job must see this save.
	writeConfig("secrets:\n  " + secref.WeComWebhookKey + ": " + secref.OSSecretRef(ref) + "\n")
	runID := runJob("selected")
	runJob("unselected")
	runtime.stopAwarenessLoop()
	want := "Mister Morph: Job completed\nRun: " + runID + "\nSelected check"
	if len(messages) != 1 || messages[0] != want {
		t.Fatalf("WeCom messages = %q, want exactly [%q]", messages, want)
	}
}
