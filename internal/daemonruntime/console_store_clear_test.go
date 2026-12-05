package daemonruntime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/quailyquaily/mistermorph/internal/llmselect"
	"github.com/quailyquaily/mistermorph/internal/llmutil"
	"github.com/quailyquaily/mistermorph/internal/pagination"
	"github.com/quailyquaily/mistermorph/internal/taskdomain"
)

func TestClearTopicKeepsRetainedTasksAndSurvivesReplay(t *testing.T) {
	root := t.TempDir()
	journal, err := taskdomain.NewJournal(filepath.Join(root, "journal"), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer journal.Close()
	open := func() *ConsoleFileStore {
		t.Helper()
		store, err := NewConsoleFileStore(ConsoleFileStoreOptions{RootDir: t.TempDir(), Persist: true, Journal: journal})
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	store := open()
	topic, err := store.CreateNamedTopic("Studio")
	if err != nil {
		t.Fatal(err)
	}
	other, err := store.CreateNamedTopic("Other")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	write := func(info TaskInfo, trigger TaskTrigger) {
		t.Helper()
		if err := store.UpsertWithTrigger(info, trigger, ""); err != nil {
			t.Fatal(err)
		}
	}
	write(TaskInfo{ID: "old", TopicID: topic.ID, CreatedAt: now, Task: "private prompt", LLMProfile: "chosen", Status: TaskRunning}, TaskTrigger{Source: "chat"})
	write(TaskInfo{ID: "command", TopicID: topic.ID, CreatedAt: now.Add(time.Second), Task: "/help", Status: TaskDone}, TaskTrigger{})
	write(TaskInfo{ID: "pending", TopicID: topic.ID, CreatedAt: now.Add(2 * time.Second), Task: "steered", SteerTargetTaskID: "old", Status: TaskPending}, TaskTrigger{})
	write(TaskInfo{ID: "other", TopicID: other.ID, CreatedAt: now, Task: "another topic", Status: TaskDone}, TaskTrigger{})
	updated, err := store.ClearTopic(topic.ID, topic.Generation)
	if err != nil || updated.ID != topic.ID || updated.Title != topic.Title || updated.Generation != 1 || updated.LastLLMProfile != "chosen" {
		t.Fatalf("clear = %+v, %v", updated, err)
	}
	assertEmpty := func(reader *ConsoleFileStore, generation uint64) {
		t.Helper()
		items, tp := reader.ListTopicTasks(TaskListOptions{TopicID: topic.ID})
		if len(items) != 0 || tp.Generation != generation || tp.LastLLMProfile != "chosen" {
			t.Fatalf("cleared topic = %+v, tasks = %+v", tp, items)
		}
	}
	assertEmpty(store, 1)
	if err := store.Update("old", func(task *TaskInfo) {
		task.Status = TaskDone
		task.Result = "late reply"
	}); err != nil {
		t.Fatal(err)
	}
	write(TaskInfo{ID: "pending", TopicID: topic.ID, Task: "late update", Status: TaskDone, CreatedAt: now}, TaskTrigger{})
	write(TaskInfo{
		ID: "late-steer", TopicID: topic.ID, Task: "follow-up to the old run",
		SteerTargetTaskID: "old", Status: TaskDone, CreatedAt: now.Add(3 * time.Second),
		Result: "late steering reply",
	}, TaskTrigger{Source: "chat", Event: "chat_steer"})
	reloaded := open()
	assertEmpty(reloaded, 1)
	if tasks := reloaded.List(TaskListOptions{TopicID: other.ID}); len(tasks) != 1 || tasks[0].ID != "other" {
		t.Fatalf("other topic changed: %+v", tasks)
	}
	for _, id := range []string{"old", "pending", "command", "late-steer"} {
		if task, ok := reloaded.Get(id); !ok || task.TopicGeneration != 0 {
			t.Fatalf("retained %s = %+v", id, task)
		}
	}
	fresh := TaskInfo{ID: "fresh", TopicID: topic.ID, CreatedAt: now.Add(-time.Hour), Task: "first turn", Status: TaskDone, LLMProfile: "chosen"}
	if err := reloaded.AdmitTask(&fresh, TaskTrigger{}, ""); err != nil || fresh.TopicGeneration != 1 {
		t.Fatalf("fresh task = %+v, %v", fresh, err)
	}
	if tasks := reloaded.List(TaskListOptions{TopicID: topic.ID}); len(tasks) != 1 || tasks[0].ID != fresh.ID {
		t.Fatalf("transcript = %+v", tasks)
	}
	if _, err := reloaded.ReplaceTopicTasks("old", fresh, TaskTrigger{}); !errors.Is(err, ErrMessageNotFound) {
		t.Fatalf("editing an archived turn: %v", err)
	}
	for _, generation := range []uint64{2, 3} {
		if _, err := reloaded.ClearTopic(topic.ID, generation-1); err != nil {
			t.Fatal(err)
		}
		assertEmpty(reloaded, generation)
	}
}

func TestConsoleTaskModelSetSelection(t *testing.T) {
	successOutput := llmselect.RenderSetText(llmselect.ProfileInfo{Name: "Named"})
	for _, tt := range []struct {
		name    string
		output  string
		profile string
		started bool
		want    bool
	}{
		{name: "journaled selection", profile: "Named", want: true},
		{name: "legacy success", output: successOutput, want: true},
		{name: "legacy failure", output: "error: unknown profile"},
		{name: "case mismatch", output: llmselect.RenderSetText(llmselect.ProfileInfo{Name: "named"})},
		{name: "model output", output: successOutput, started: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			task := TaskInfo{
				Task: "/MoDeLs@Console SET Named", Status: TaskDone, LLMProfile: tt.profile,
				Result: map[string]any{"final": map[string]any{"output": tt.output}},
			}
			if tt.started {
				now := time.Now()
				task.StartedAt = &now
			}
			profile, selected := consoleTaskLLMProfile(task)
			if selected != tt.want || (selected && profile != "Named") {
				t.Fatalf("selection = (%q, %v), want selected = %v", profile, selected, tt.want)
			}
		})
	}
}

func TestClearedTopicRecoversLegacyResetProfile(t *testing.T) {
	for _, inheritedTurn := range []bool{false, true} {
		name := "confirmed reset"
		if inheritedTurn {
			name = "later inherited turn"
		}
		t.Run(name, func(t *testing.T) {
			journal, err := taskdomain.NewJournal(filepath.Join(t.TempDir(), "journal"), 0)
			if err != nil {
				t.Fatal(err)
			}
			defer journal.Close()
			open := func() *ConsoleFileStore {
				t.Helper()
				store, err := NewConsoleFileStore(ConsoleFileStoreOptions{RootDir: t.TempDir(), Persist: true, Journal: journal})
				if err != nil {
					t.Fatal(err)
				}
				return store
			}
			store := open()
			topic, err := store.CreateNamedTopic("Studio")
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			reset := TaskInfo{
				ID: "reset", TopicID: topic.ID, Task: "/models reset", Status: TaskDone, CreatedAt: now,
				Result: map[string]any{"final": map[string]any{"output": llmselect.ResetTextHeading}},
			}
			if err := store.Upsert(reset); err != nil {
				t.Fatal(err)
			}
			if inheritedTurn {
				turn := TaskInfo{ID: "turn", TopicID: topic.ID, Task: "Inherit the model", Status: TaskDone, CreatedAt: now.Add(time.Second)}
				if err := store.Upsert(turn); err != nil {
					t.Fatal(err)
				}
			}
			// Simulate two clear events from before the journal stored explicit Default.
			unlock, err := store.lockShared()
			if err != nil {
				t.Fatal(err)
			}
			for topic.Generation < 2 && err == nil {
				topic.Generation++
				_, err = store.appendTopicEventLocked(taskdomain.JournalTypeTopicCleared, topic, now, TaskTrigger{})
			}
			unlock()
			if err != nil {
				t.Fatal(err)
			}
			replayed := open()
			items, tp, profile := replayed.readTopicHistory(TaskListOptions{TopicID: topic.ID})
			want := llmutil.RouteProfileDefault
			if inheritedTurn {
				want = ""
			}
			if len(items) != 0 || tp.Generation != 2 || profile != want {
				t.Fatalf("generation = %d, tasks = %d, profile = %q, want %q", tp.Generation, len(items), profile, want)
			}
		})
	}
}

func TestClearTopicRouteRefusalsAndEmptyTranscript(t *testing.T) {
	store, err := NewConsoleFileStore(ConsoleFileStoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateNamedTopic("Studio")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Upsert(TaskInfo{ID: "old", TopicID: topic.ID, Task: "/help", Status: TaskDone}); err != nil {
		t.Fatal(err)
	}
	refuse := true
	mux := http.NewServeMux()
	RegisterRoutes(mux, RoutesOptions{Mode: "console", AuthToken: "token", TaskTopic: TaskTopicRoutes{
		TaskReader: store, TopicReader: store,
		ClearTopic: func(id string, generation uint64) (TopicInfo, error) {
			if refuse && id == topic.ID {
				return TopicInfo{}, errors.New("journal unavailable")
			}
			return store.ClearTopic(id, generation)
		},
	}})
	request := func(method, path, token string, want int, body ...string) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, path, strings.NewReader(strings.Join(body, "")))
		req.Header.Set("Authorization", "Bearer "+token)
		mux.ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d, want %d: %s", method, path, rec.Code, want, rec.Body)
		}
		return rec
	}
	path := "/topics/" + topic.ID + "/clear"
	request(http.MethodPost, path, "wrong", http.StatusUnauthorized)
	request(http.MethodGet, path, "token", http.StatusMethodNotAllowed)
	request(http.MethodPost, "/topics/missing/clear", "token", http.StatusNotFound, `{"topic_generation":0}`)
	for _, body := range []string{
		"", `{}`, `{"topic_generation":null}`, `{"topic_generation":"0"}`, `{"topic_generation":-1}`,
		`{"topic_generation":0.5}`, `{"topic_generation":18446744073709551616}`, `{"topic_generation":0`,
		`{"topic_generation":0} {}`,
	} {
		request(http.MethodPost, path, "token", http.StatusBadRequest, body)
	}
	request(http.MethodPost, path, "token", http.StatusServiceUnavailable, `{"topic_generation":0}`)
	if tasks := store.List(TaskListOptions{TopicID: topic.ID}); len(tasks) != 1 || tasks[0].ID != "old" {
		t.Fatalf("failed clear changed history: %+v", tasks)
	}
	refuse = false
	for i := uint64(1); i <= 2; i++ {
		if i == 2 {
			fresh := TaskInfo{ID: "fresh", TopicID: topic.ID, Task: "new conversation", Status: TaskDone, LLMProfile: "fresh-model"}
			if err := store.Upsert(fresh); err != nil {
				t.Fatal(err)
			}
			for _, body := range []string{`{"topic_generation":0}`, `{"topic_generation":2}`} {
				request(http.MethodPost, path, "token", http.StatusConflict, body)
			}
			items, current := store.ListTopicTasks(TaskListOptions{TopicID: topic.ID})
			if len(items) != 1 || items[0].ID != fresh.ID || current.Generation != 1 || current.LastLLMProfile != "" {
				t.Fatalf("stale clear changed the current transcript or saved profile: %+v, %+v", items, current)
			}
		}
		request(http.MethodPost, path, "token", http.StatusOK, fmt.Sprintf(`{"topic_generation":%d}`, i-1))
		rec := request(http.MethodGet, "/tasks?topic_id="+topic.ID, "token", http.StatusOK)
		var page struct {
			Items      []TaskInfo `json:"items"`
			Generation uint64     `json:"topic_generation"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || len(page.Items) != 0 || page.Generation != i {
			t.Fatalf("history page = %+v, %v", page, err)
		}
		poll := request(http.MethodGet, "/tasks/old", "token", http.StatusOK)
		var detail struct {
			TaskInfo
			CurrentTopicGeneration uint64 `json:"current_topic_generation"`
		}
		if err := json.Unmarshal(poll.Body.Bytes(), &detail); err != nil || detail.ID != "old" ||
			detail.TopicGeneration != 0 || detail.CurrentTopicGeneration != i {
			t.Fatalf("retained task detail = %+v, %v", detail, err)
		}
	}
}

func TestClearTopicSerializesRequestsAcrossStores(t *testing.T) {
	root := t.TempDir()
	opts := ConsoleFileStoreOptions{RootDir: root, Persist: true, JournalDir: filepath.Join(root, "journal")}
	open := func() *ConsoleFileStore {
		t.Helper()
		store, err := NewConsoleFileStore(opts)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	first, second := open(), open()
	topic, err := first.CreateNamedTopic("Shared")
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	result := make(chan error, 2)
	for _, store := range []*ConsoleFileStore{first, second} {
		go func() {
			<-start
			_, err := store.ClearTopic(topic.ID, 0)
			result <- err
		}()
	}
	close(start)
	a, b := <-result, <-result
	if !(a == nil && errors.Is(b, ErrTopicGenerationChanged)) && !(b == nil && errors.Is(a, ErrTopicGenerationChanged)) {
		t.Fatalf("racing clears = %v and %v, want one success and one conflict", a, b)
	}

	// A stale clear must not append recovery events, even if refreshing discovers a dead session.
	session, release, err := first.AcquireChatSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	fresh := TaskInfo{ID: "fresh", TopicID: topic.ID, Status: TaskRunning, LLMProfile: "fresh-model"}
	err = first.AdmitTask(&fresh, TaskTrigger{Source: "chat", Ref: session}, "")
	release()
	if err != nil {
		t.Fatal(err)
	}
	written := first.projectionCursor
	if _, err := second.ClearTopic(topic.ID, 0); !errors.Is(err, ErrTopicGenerationChanged) {
		t.Fatalf("delayed clear = %v", err)
	}
	if second.projectionCursor != written || second.topics[topic.ID].Generation != 1 ||
		second.topics[topic.ID].LastLLMProfile != "" || second.items[fresh.ID].Status != TaskRunning {
		t.Fatalf("delayed clear changed journal, topic or task: cursor = %+v, topic = %+v, task = %+v",
			second.projectionCursor, second.topics[topic.ID], second.items[fresh.ID])
	}
}

func TestClearTopicPreservesInterruptedTaskInOtherTopic(t *testing.T) {
	root := t.TempDir()
	opts := ConsoleFileStoreOptions{RootDir: root, Persist: true, JournalDir: filepath.Join(root, "journal"), SkipRecovery: true}
	open := func() *ConsoleFileStore {
		t.Helper()
		store, err := NewConsoleFileStore(opts)
		if err != nil {
			t.Fatal(err)
		}
		return store
	}
	chat, console, history := open(), open(), open()
	selected, err := chat.CreateNamedTopic("Selected")
	if err != nil {
		t.Fatal(err)
	}
	other, err := chat.CreateNamedTopic("Other")
	if err != nil {
		t.Fatal(err)
	}
	const selectedTaskID = "selected-turn"
	const selectedProfile = "studio-model"
	if err := chat.Upsert(TaskInfo{ID: selectedTaskID, TopicID: selected.ID, Status: TaskRunning, LLMProfile: selectedProfile}); err != nil {
		t.Fatal(err)
	}
	session, release, err := chat.AcquireChatSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	interrupted := TaskInfo{
		ID: "interrupted-chat", TopicID: other.ID, Status: TaskRunning,
		Result: map[string]any{"final": map[string]any{"output": "recorded before interruption"}},
	}
	err = chat.AdmitTask(&interrupted, TaskTrigger{Source: "chat", Ref: session}, "")
	release()
	if err != nil {
		t.Fatal(err)
	}

	if cleared, err := console.ClearTopic(selected.ID, selected.Generation); err != nil || cleared.Generation != selected.Generation+1 {
		t.Fatalf("clear = %+v, %v", cleared, err)
	}
	assertOtherTaskUnchanged := func(stage string, replayed *ConsoleFileStore) {
		t.Helper()
		// Reading Get or List here would itself trigger store-wide recovery.
		got := replayed.items[interrupted.ID]
		if got.Status != interrupted.Status || !reflect.DeepEqual(got.Result, interrupted.Result) {
			t.Errorf("%s: other task status=%q result=%v, want status=%q result=%v",
				stage, got.Status, got.Result, interrupted.Status, interrupted.Result)
		}
	}
	replayed := open()
	assertOtherTaskUnchanged("after clear", replayed)
	if replayed.topics[selected.ID].Generation != selected.Generation+1 || replayed.topics[other.ID].Generation != other.Generation {
		t.Errorf("replayed generations: selected=%d other=%d",
			replayed.topics[selected.ID].Generation, replayed.topics[other.ID].Generation)
	}

	// The stopped run still records its cancellation in the old generation.
	if err := chat.Update(selectedTaskID, func(task *TaskInfo) { task.Status = TaskCanceled }); err != nil {
		t.Fatal(err)
	}
	replayed = open()
	assertOtherTaskUnchanged("after the archived run recorded its cancellation", replayed)
	if archived := replayed.items[selectedTaskID]; archived.Status != TaskCanceled || archived.TopicGeneration != selected.Generation {
		t.Errorf("retained task = %+v, want canceled in generation %d", archived, selected.Generation)
	}

	// The Console refreshes the first history page after clear. The history store
	// was opened before the clear, so this page must also reflect journal replay.
	mux := http.NewServeMux()
	RegisterRoutes(mux, RoutesOptions{Mode: "console", AuthToken: "token", TaskTopic: TaskTopicRoutes{TaskReader: history}})
	req := httptest.NewRequest(http.MethodGet, "/tasks?limit=100&topic_id="+selected.ID, nil)
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("history status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body)
	}
	var page struct {
		pagination.Page[TaskInfo]
		Generation     uint64 `json:"topic_generation"`
		LastProfile    string `json:"last_llm_profile"`
		CurrentProfile string `json:"current_llm_profile"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Items == nil || len(page.Items) != 0 || page.Limit != 100 || page.HasNext || page.NextCursor != "" ||
		page.Generation != selected.Generation+1 || page.LastProfile != selectedProfile || page.CurrentProfile != selectedProfile {
		t.Errorf("unexpected post-clear history page: %s", rec.Body)
	}
	assertOtherTaskUnchanged("after the Console refreshed history", open())

	req = httptest.NewRequest(http.MethodGet, "/tasks/"+selectedTaskID, nil)
	req.Header.Set("Authorization", "Bearer token")
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("task detail status = %d, want %d: %s", rec.Code, http.StatusOK, rec.Body)
	}
	var detail struct {
		TaskInfo
		CurrentTopicGeneration uint64 `json:"current_topic_generation"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &detail); err != nil {
		t.Fatal(err)
	}
	if detail.ID != selectedTaskID || detail.TopicID != selected.ID || detail.Status != TaskCanceled ||
		detail.TopicGeneration != selected.Generation || detail.CurrentTopicGeneration != selected.Generation+1 {
		t.Errorf("unexpected post-clear task detail: %s", rec.Body)
	}
	assertOtherTaskUnchanged("after the Console polled the retained task", open())
}

func TestAdmitTaskInCurrentGenerationStillRecoversInterruptedChat(t *testing.T) {
	f := newEditStoreFixture(t)
	store := f.store
	topic, err := store.ClearTopic(f.topicID, 0)
	if err != nil {
		t.Fatal(err)
	}
	reply := TaskInfo{ID: "live-reply", TopicID: topic.ID, Status: TaskQueued}
	trigger := TaskTrigger{Source: "agentlink", Event: "reply"}
	if err := store.AdmitTaskInGeneration(&reply, trigger, topic.Generation+1); !errors.Is(err, ErrTopicNotFound) {
		t.Fatalf("future generation admission = %v, want ErrTopicNotFound", err)
	}
	session, release, err := store.AcquireChatSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	chat := TaskInfo{ID: "active-chat", TopicID: topic.ID, Status: TaskRunning}
	admitErr := store.AdmitTask(&chat, TaskTrigger{Source: "chat", Ref: session}, "")
	busyErr := store.AdmitTaskInGeneration(&reply, trigger, topic.Generation)
	release()
	if admitErr != nil {
		t.Fatal(admitErr)
	}
	if !errors.Is(busyErr, ErrTopicBusy) {
		t.Fatalf("admission during a live chat = %v, want ErrTopicBusy", busyErr)
	}
	if err := store.AdmitTaskInGeneration(&reply, trigger, topic.Generation); err != nil || reply.TopicGeneration != topic.Generation {
		t.Fatalf("live admission after interruption = %+v, err=%v", reply, err)
	}
	recovered, _, err := store.PeekTaskWithTopic(chat.ID)
	if err != nil || recovered == nil || recovered.Status != TaskCanceled {
		t.Fatalf("interrupted chat should be recovered before live admission: %+v, err=%v", recovered, err)
	}
}

func TestClearTopicSavesLatestModelProfile(t *testing.T) {
	for _, tc := range []struct {
		task, profile, want string
	}{
		{"/update", "guide", "guide"},
		{"/update", "", ""},
		{"/init", "guide", "guide"},
		{"/init", "existing-guide", "earlier"},
		{"/ctx compact", "compact", "compact"},
		{"/think check it", "think", "think"},
	} {
		t.Run(tc.task+"/"+tc.profile, func(t *testing.T) {
			store, err := NewConsoleFileStore(ConsoleFileStoreOptions{})
			if err != nil {
				t.Fatal(err)
			}
			topic, err := store.CreateNamedTopic("Studio")
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			output := "Model reply"
			if tc.profile == "existing-guide" {
				output = "--- AGENTS.md ---\nExisting guide"
			}
			for _, task := range []TaskInfo{
				{ID: "earlier", Task: "Earlier question", LLMProfile: "earlier", CreatedAt: now},
				{ID: "latest", Task: tc.task, LLMProfile: tc.profile, CreatedAt: now.Add(time.Second),
					Result: map[string]any{"final": map[string]any{"output": output}}},
				{ID: "help", Task: "/help", CreatedAt: now.Add(2 * time.Second)},
			} {
				task.TopicID, task.Status = topic.ID, TaskDone
				if err := store.Upsert(task); err != nil {
					t.Fatal(err)
				}
			}
			cleared, err := store.ClearTopic(topic.ID, topic.Generation)
			if err != nil || cleared.LastLLMProfile != tc.want {
				t.Fatalf("cleared profile = %q, want %q, err = %v", cleared.LastLLMProfile, tc.want, err)
			}
		})
	}
}

func TestTopicHistoryProfileLooksPastNonModelPages(t *testing.T) {
	for _, profile := range []string{"new-model", ""} {
		name := profile
		if name == "" {
			name = "explicit Default"
		}
		t.Run(name, func(t *testing.T) {
			store, err := NewConsoleFileStore(ConsoleFileStoreOptions{})
			if err != nil {
				t.Fatal(err)
			}
			topic, err := store.CreateNamedTopic("Studio")
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now()
			add := func(task TaskInfo) {
				t.Helper()
				if err := store.AdmitTask(&task, TaskTrigger{}, ""); err != nil {
					t.Fatal(err)
				}
			}
			add(TaskInfo{ID: "old", TopicID: topic.ID, Task: "Old model turn", LLMProfile: "old-model", CreatedAt: now, Status: TaskDone})
			topic, err = store.ClearTopic(topic.ID, topic.Generation)
			if err != nil {
				t.Fatal(err)
			}
			add(TaskInfo{ID: "latest-model", TopicID: topic.ID, Task: "New model turn", LLMProfile: profile, CreatedAt: now.Add(time.Second), Status: TaskDone})
			add(TaskInfo{ID: "old-rejection", TopicID: topic.ID, Task: "Rejected follow-up", CreatedAt: now.Add(2 * time.Second), Status: TaskDone,
				Result: map[string]any{"steer_reply_status": "not_queued"}})

			// Check the legacy rejection before adding a still-running, newly marked rejection.
			mux := http.NewServeMux()
			RegisterRoutes(mux, RoutesOptions{Mode: "console", AuthToken: "token", TaskTopic: TaskTopicRoutes{TaskReader: store, TopicReader: store}})
			checkPage := func(wantID string) {
				t.Helper()
				rec := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodGet, "/tasks?limit=1&topic_id="+topic.ID, nil)
				req.Header.Set("Authorization", "Bearer token")
				mux.ServeHTTP(rec, req)
				var page struct {
					Items          []TaskInfo `json:"items"`
					NextCursor     string     `json:"next_cursor"`
					TopicGen       uint64     `json:"topic_generation"`
					LastProfile    string     `json:"last_llm_profile"`
					CurrentProfile *string    `json:"current_llm_profile"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || rec.Code != http.StatusOK ||
					len(page.Items) != 1 || page.Items[0].ID != wantID || page.NextCursor == "" ||
					page.TopicGen != 1 || page.LastProfile != "old-model" || page.CurrentProfile == nil || *page.CurrentProfile != profile {
					t.Fatalf("history = %s, profile = %q, err = %v", rec.Body, profile, err)
				}
			}
			checkPage("old-rejection")

			var rejected TaskInfo
			if err := json.Unmarshal([]byte(`{"steer_rejected":true}`), &rejected); err != nil {
				t.Fatal(err)
			}
			rejected.ID, rejected.TopicID, rejected.Task = "new-rejection", topic.ID, "Another rejected follow-up"
			rejected.CreatedAt, rejected.Status = now.Add(3*time.Second), TaskRunning
			add(rejected)
			checkPage("new-rejection")
			cleared, err := store.ClearTopic(topic.ID, topic.Generation)
			if err != nil || cleared.LastLLMProfile != profile {
				t.Fatalf("cleared history = %+v, profile = %q, err = %v", cleared, profile, err)
			}
		})
	}
}

func TestClearTopicRoutesLateUpdatesToArchivedObserver(t *testing.T) {
	var visible, archived []TaskStatus
	store, err := NewConsoleFileStore(ConsoleFileStoreOptions{
		OnTaskUpdate:         func(_, task TaskInfo, _ TaskTrigger) { visible = append(visible, task.Status) },
		OnArchivedTaskUpdate: func(_, task TaskInfo, _ TaskTrigger) { archived = append(archived, task.Status) },
	})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := store.CreateNamedTopic("Studio")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Upsert(TaskInfo{ID: "thread", TopicID: topic.ID, Status: TaskRunning}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ClearTopic(topic.ID, topic.Generation); err != nil {
		t.Fatal(err)
	}
	if err := store.Update("thread", func(task *TaskInfo) { task.Status = TaskFailed }); err != nil {
		t.Fatal(err)
	}
	if len(visible) != 1 || visible[0] != TaskRunning || len(archived) != 1 || archived[0] != TaskFailed {
		t.Fatalf("visible updates = %v, archived updates = %v", visible, archived)
	}
}
