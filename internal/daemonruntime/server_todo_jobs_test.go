package daemonruntime

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	cronstore "github.com/quailyquaily/mistermorph/internal/cron"
	"github.com/spf13/viper"
)

func todoJobsMux(t *testing.T, stateDir string) *http.ServeMux {
	t.Helper()
	mux := http.NewServeMux()
	settings := viper.New()
	settings.Set("file_state_dir", stateDir)
	settings.Set("llm.inference_provider", "openai")
	settings.Set("llm.model", "default-model")
	RegisterRoutes(mux, RoutesOptions{Mode: "serve", AuthToken: "token", AgentSettingsReader: settings, RuntimePaths: testRuntimePaths(stateDir)})
	return mux
}

type todoJobsPayload struct {
	Revision int64            `json:"revision"`
	Tasks    []cronstore.Task `json:"tasks"`
}

func todoJobsCall(t *testing.T, mux *http.ServeMux, method, body string) (int, todoJobsPayload, string) {
	t.Helper()
	req := httptest.NewRequest(method, "/todo/tasks", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var payload todoJobsPayload
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
	}
	return rec.Code, payload, rec.Body.String()
}

// The Console saves the list it read: a save of an older revision is refused, so a job a tool
// added meanwhile (in this process or another) is not dropped.
func TestTodoTasksSaveRefusesAListThatChangedSinceItWasRead(t *testing.T) {
	stateDir := t.TempDir()
	mux := todoJobsMux(t, stateDir)
	code, read, body := todoJobsCall(t, mux, http.MethodGet, "")
	if code != http.StatusOK || len(read.Tasks) != 0 {
		t.Fatalf("GET = %d %s", code, body)
	}
	code, saved, body := todoJobsCall(t, mux, http.MethodPut,
		`{"revision":0,"tasks":[{"id":"job-11111111-2222-4333-8444-555555555555","cron":"0 9 * * *","content":"a"},{"cron":"0 10 * * *","content":"no id yet"}]}`)
	if code != http.StatusOK || saved.Revision != 1 || len(saved.Tasks) != 2 {
		t.Fatalf("PUT = %d %s", code, body)
	}
	// A new job sent without an ID gets a generated one; the one sent keeps its own.
	_, read, _ = todoJobsCall(t, mux, http.MethodGet, "")
	if read.Tasks[0].ID != "job-11111111-2222-4333-8444-555555555555" || !cronstore.IsGeneratedJobID(read.Tasks[1].ID) || read.Revision != 1 {
		t.Fatalf("GET after save = %+v", read)
	}

	// A tool adds a job.
	if _, err := cronstore.NewStore(filepath.Join(stateDir, "cron.yaml")).AddRecurring(cronstore.Task{Cron: "* * * * *", Content: "from a tool"}); err != nil {
		t.Fatal(err)
	}
	stale := `{"revision":1,"tasks":[{"id":"job-11111111-2222-4333-8444-555555555555","cron":"0 9 * * *","content":"edited"}]}`
	if code, _, body := todoJobsCall(t, mux, http.MethodPut, stale); code != http.StatusConflict || !strings.Contains(body, "changed since it was read") {
		t.Fatalf("stale PUT = %d %s", code, body)
	}
	_, read, _ = todoJobsCall(t, mux, http.MethodGet, "")
	if len(read.Tasks) != 3 || read.Tasks[2].Content != "from a tool" || read.Revision != 2 {
		t.Fatalf("list after a refused save = %+v", read)
	}
	// A client that sends no revision (an earlier Console) still saves.
	if code, _, body := todoJobsCall(t, mux, http.MethodPut, `{"tasks":[]}`); code != http.StatusOK {
		t.Fatalf("PUT without revision = %d %s", code, body)
	}
}

// An older Console sends no WeCom field. Keep the choice by job ID, even when the
// client is also changing the list's order, membership and schedules.
func TestTodoTasksSavePreservesOmittedWeComChoice(t *testing.T) {
	for _, withRevision := range []bool{false, true} {
		t.Run(fmt.Sprintf("revision=%t", withRevision), func(t *testing.T) {
			stateDir := t.TempDir()
			mux := todoJobsMux(t, stateDir)
			code, initial, body := todoJobsCall(t, mux, http.MethodPut, `{"tasks":[
				{"id":"keep-on","cron":"0 9 * * *","content":"a","notify_wecom":true},
				{"id":"keep-off","cron":"0 9 * * *","content":"b"},
				{"id":"turn-off","cron":"0 9 * * *","content":"c","notify_wecom":true},
				{"id":"turn-on","cron":"0 9 * * *","content":"d","notify_wecom":false},
				{"id":"remove","cron":"0 9 * * *","content":"e","notify_wecom":true}
			]}`)
			if code != http.StatusOK {
				t.Fatalf("initial PUT = %d %s", code, body)
			}

			revision := ""
			if withRevision {
				revision = fmt.Sprintf(`"revision":%d,`, initial.Revision)
			}
			code, saved, body := todoJobsCall(t, mux, http.MethodPut, "{"+revision+`"tasks":[
				{"id":"keep-off","cron":"0 9 * * *","content":"b"},
				{"id":"new-default","cron":"0 9 * * *","content":"new job"},
				{"id":"keep-on","cron":"0 10 * * *","content":"edited"},
				{"id":"turn-on","cron":"0 9 * * *","content":"d","notify_wecom":true},
				{"id":"turn-off","cron":"0 9 * * *","content":"c","notify_wecom":false},
				{"id":"new-on","cron":"0 9 * * *","content":"new opt-in","notify_wecom":true}
			]}`)
			if code != http.StatusOK || saved.Revision != initial.Revision+1 {
				t.Fatalf("mixed PUT = %d %s", code, body)
			}

			check := func(source string, tasks []cronstore.Task) {
				t.Helper()
				wantIDs := []string{"keep-off", "new-default", "keep-on", "turn-on", "turn-off", "new-on"}
				wantChoices := []bool{false, false, true, true, false, true}
				if len(tasks) != len(wantIDs) {
					t.Fatalf("%s: got %d tasks, want %d", source, len(tasks), len(wantIDs))
				}
				for i, task := range tasks {
					if task.ID != wantIDs[i] || task.NotifyWeCom != wantChoices[i] {
						t.Errorf("%s: task %d = (%s, %t), want (%s, %t)", source, i, task.ID, task.NotifyWeCom, wantIDs[i], wantChoices[i])
					}
				}
				if task := tasks[2]; task.Cron != "0 10 * * *" || task.Content != "edited" {
					t.Errorf("%s: schedule and content edit not saved: %+v", source, task)
				}
			}
			check("PUT", saved.Tasks)

			// Reopen the database before reading via the API again.
			cronstore.NewStore(filepath.Join(stateDir, "cron.yaml")).Close()
			code, read, body := todoJobsCall(t, mux, http.MethodGet, "")
			if code != http.StatusOK || read.Revision != saved.Revision {
				t.Fatalf("GET after save = %d %s", code, body)
			}
			check("GET", read.Tasks)
		})
	}
}

// A cron.yaml that cannot be imported whole is reported, with every rejected record, rather than
// shown as an empty list.
func TestTodoTasksReportsAFailedImport(t *testing.T) {
	stateDir := t.TempDir()
	raw := "version: 1\ntasks:\n  - cron: \"* * * * *\"\n    content: no id\n"
	if err := os.WriteFile(filepath.Join(stateDir, "cron.yaml"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	mux := todoJobsMux(t, stateDir)
	code, _, body := todoJobsCall(t, mux, http.MethodGet, "")
	if code != http.StatusConflict || !strings.Contains(body, "record 1: task id is missing") {
		t.Fatalf("GET = %d %s", code, body)
	}
	if code, _, _ := todoJobsCall(t, mux, http.MethodPut, `{"tasks":[]}`); code != http.StatusConflict {
		t.Fatalf("PUT during a failed import = %d", code)
	}
}
