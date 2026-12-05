package consolecmd

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/quailyquaily/mistermorph/agent"
	"github.com/quailyquaily/mistermorph/internal/agentlink"
	"github.com/quailyquaily/mistermorph/internal/audience"
	busruntime "github.com/quailyquaily/mistermorph/internal/bus"
	agentlinkruntime "github.com/quailyquaily/mistermorph/internal/channelruntime/agentlink"
	"github.com/quailyquaily/mistermorph/internal/contextcheckpoint"
	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
	"github.com/quailyquaily/mistermorph/internal/llmselect"
	"github.com/quailyquaily/mistermorph/internal/llmutil"
	"github.com/quailyquaily/mistermorph/internal/memories"
	"github.com/quailyquaily/mistermorph/internal/runtimecontrol"
	"github.com/quailyquaily/mistermorph/internal/runtimepaths"
	"github.com/quailyquaily/mistermorph/internal/topiccontext"
	"github.com/quailyquaily/mistermorph/internal/workspace"
	"github.com/quailyquaily/mistermorph/llm"
)

func TestConsoleConfirmedModelResetSurvivesClearAndReplay(t *testing.T) {
	testConsoleModelSelectionSurvivesClearAndReplay(t, false)
}

func TestConsoleConfirmedModelSetSurvivesClearAndReplay(t *testing.T) {
	testConsoleModelSelectionSurvivesClearAndReplay(t, true)
}

func testConsoleModelSelectionSurvivesClearAndReplay(t *testing.T, setAfterReset bool) {
	t.Helper()
	f := newEditRuntimeFixture(t)
	selection := llmselect.ProcessStore()
	previous := selection.Get()
	t.Cleanup(func() { selection.SetProfile(previous.ManualProfile) })
	generation := f.rt.generation
	generation.llmValues = llmutil.RuntimeValues{
		Provider: "openai",
		Model:    "base-model",
		Profiles: map[string]llmutil.ProfileConfig{
			"automatic": {Model: "automatic-model"},
			"chosen":    {Model: "chosen-model"},
			"other":     {Model: "other-model"},
			"Named":     {Model: "named-model"},
		},
	}
	generation.commonDeps.ResolveLLMRoute = func(purpose string) (llmutil.ResolvedRoute, error) {
		return llmselect.ResolveMainRoute(generation.llmValues, selection.Get())
	}
	generation.commonDeps.ResolveLLMRouteWithProfile = func(purpose, profile string) (llmutil.ResolvedRoute, error) {
		return llmutil.ResolveRouteWithProfileOverride(generation.llmValues, purpose, profile)
	}
	register := func() *http.ServeMux {
		mux := http.NewServeMux()
		daemonruntime.RegisterRoutes(mux, daemonruntime.RoutesOptions{Mode: "console", AuthToken: "token", TaskTopic: daemonruntime.TaskTopicRoutes{
			TaskReader: f.rt.store, TopicReader: f.rt.store, Submit: f.rt.submitTask, ClearTopic: f.rt.clearTopic,
		}})
		return mux
	}
	mux := register()
	replay := func() {
		// Use the same journal with a fresh projection so the test reads the events.
		f.stateRoot = t.TempDir()
		f.rt.store = f.openStore(t)
		mux = register()
	}
	request := func(method, path, body string, out any) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer token")
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code >= 300 || json.Unmarshal(rec.Body.Bytes(), out) != nil {
			t.Fatalf("%s %s = %d: %s", method, path, rec.Code, rec.Body)
		}
	}
	post := func(body daemonruntime.SubmitTaskRequest) daemonruntime.SubmitTaskResponse {
		t.Helper()
		if body.TopicID == "" {
			body.TopicID = f.topicID
		}
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		var response daemonruntime.SubmitTaskResponse
		request(http.MethodPost, "/tasks", string(raw), &response)
		return response
	}
	take := func(id string) consoleLocalTaskJob {
		t.Helper()
		job, ok := f.rt.takePendingJob(id)
		if !ok {
			t.Fatalf("no model turn for %s", id)
		}
		job.Generation.release()
		return job
	}
	profile := func(wantGeneration uint64) string {
		t.Helper()
		var history struct {
			Generation uint64  `json:"topic_generation"`
			Current    *string `json:"current_llm_profile"`
		}
		request(http.MethodGet, "/tasks?limit=1&topic_id="+f.topicID, "", &history)
		if history.Generation != wantGeneration || history.Current == nil {
			t.Fatalf("history = %+v, want a profile for generation %d", history, wantGeneration)
		}
		return *history.Current
	}

	zero := uint64(0)
	named := post(daemonruntime.SubmitTaskRequest{Task: "Use a named model", TopicGeneration: &zero, LLMProfile: "chosen"})
	if job := take(named.ID); job.Model != "chosen-model" {
		t.Fatalf("named turn used %q", job.Model)
	}
	if got := profile(0); got != "chosen" {
		t.Fatalf("current profile = %q, want chosen", got)
	}
	selection.SetProfile("chosen")
	generation.llmValues.Routes.PurposeRoutes.MainLoop.Profile = "missing"
	failed := post(daemonruntime.SubmitTaskRequest{Task: "/models reset", TopicGeneration: &zero})
	if failed.ModelProfileReset == nil || *failed.ModelProfileReset || selection.Get().ManualProfile != "chosen" {
		t.Fatalf("failed reset changed the model selection: %+v, selection = %+v", failed, selection.Get())
	}
	if got := profile(0); got != "chosen" {
		t.Fatalf("current profile = %q, want chosen", got)
	}
	generation.llmValues.Routes.PurposeRoutes.MainLoop.Profile = "automatic"
	reset := post(daemonruntime.SubmitTaskRequest{Task: "/MoDeLs@Console RESET", TopicGeneration: &zero})
	if reset.Status != daemonruntime.TaskDone || reset.ModelProfileReset == nil || !*reset.ModelProfileReset {
		t.Fatalf("reset = %+v", reset)
	}
	wantProfile, wantRoute, wantModel := llmutil.RouteProfileDefault, "automatic", "automatic-model"
	if setAfterReset {
		set := post(daemonruntime.SubmitTaskRequest{Task: "/MoDeLs@Console SET Named", TopicGeneration: &zero})
		if set.Status != daemonruntime.TaskDone || set.TopicID != f.topicID || set.TopicGeneration != zero ||
			set.ModelProfileSet != "Named" || selection.Get().ManualProfile != "Named" {
			t.Fatalf("set = %+v, selection = %+v", set, selection.Get())
		}
		wantProfile, wantRoute, wantModel = "Named", "Named", "named-model"
	}
	for _, command := range []string{"/models set missing", "/models set Named extra", "/models list"} {
		response := post(daemonruntime.SubmitTaskRequest{Task: command, TopicGeneration: &zero})
		if response.ModelProfileSet != "" {
			t.Fatalf("%s reported a named selection: %+v", command, response)
		}
	}
	replay()
	savedProfile := profile(0)
	var cleared daemonruntime.TopicInfo
	request(http.MethodPost, "/topics/"+f.topicID+"/clear", `{"topic_generation":0}`, &cleared)
	if cleared.Generation != 1 || cleared.LastLLMProfile != savedProfile {
		t.Fatalf("clear = %+v", cleared)
	}
	replay()
	other, err := f.rt.store.CreateNamedTopic("Another topic")
	if err != nil {
		t.Fatal(err)
	}
	post(daemonruntime.SubmitTaskRequest{TopicID: other.ID, Task: "/models set other"})
	next := post(daemonruntime.SubmitTaskRequest{
		Task: "First turn after clear", TopicGeneration: &cleared.Generation, LLMProfile: profile(1),
	})
	job := take(next.ID)
	if job.TopicGeneration != 1 || job.Model != wantModel {
		t.Fatalf("first turn admitted in generation %d using %q, want generation 1 and %s", job.TopicGeneration, job.Model, wantModel)
	}
	if job.Route == nil || job.Route.Profile != wantRoute || job.Route.ClientConfig.Model != wantModel {
		t.Fatalf("first turn route = %+v, want %q", job.Route, wantRoute)
	}
	unselected := post(daemonruntime.SubmitTaskRequest{TopicID: other.ID, Task: "Use the inherited selection"})
	if job := take(unselected.ID); job.Model != "other-model" {
		t.Fatalf("unselected turn used %q, want other-model", job.Model)
	}
	if savedProfile != wantProfile {
		t.Fatalf("saved profile = %q, want %q", savedProfile, wantProfile)
	}
}

func TestDeleteClearedTopicRemovesAllGenerationSnapshots(t *testing.T) {
	rt, old, _ := newConsoleProgressPersistenceRuntime(t, nil, "work", false)
	defer old.Generation.release()
	ctx := context.Background()
	paths := runtimepaths.FromReader(old.Generation.reader)
	old.Generation.paths = paths
	snapshots := topiccontext.NewStore(paths.TopicContextPath)
	other := buildConsoleConversationKey("another-topic")
	for _, key := range []string{old.runKey(), daemonruntime.ConsoleRunKey(old.ConversationKey, 1), daemonruntime.ConsoleRunKey(old.ConversationKey, 2), other} {
		snapshots.ObserveRequest(topiccontext.WithScope(ctx, topiccontext.Scope{ConversationKey: key}),
			llm.Request{Model: "test"}, topiccontext.UsageSample{Scene: "console.loop", InputTokens: 20})
		if _, found, err := snapshots.Snapshot(key); err != nil || !found {
			t.Fatalf("snapshot fixture %q found = %v, err = %v", key, found, err)
		}
	}
	for _, generation := range []uint64{1, 2} {
		if topic, err := rt.clearTopic(old.TopicID, generation-1); err != nil || topic.Generation != generation {
			t.Fatalf("clear = %+v, err = %v", topic, err)
		}
	}
	if deleted, err := rt.deleteTopic(old.TopicID); err != nil || !deleted {
		t.Fatalf("delete = %v, err = %v", deleted, err)
	}
	for _, generation := range []uint64{0, 1, 2} {
		key := daemonruntime.ConsoleRunKey(old.ConversationKey, generation)
		if _, found, err := snapshots.Snapshot(key); err != nil || found {
			t.Errorf("deleted generation %d snapshot found = %v, err = %v", generation, found, err)
		}
	}
	if _, found, err := snapshots.Snapshot(other); err != nil || !found {
		t.Errorf("other topic snapshot found = %v, err = %v", found, err)
	}
}

func TestConsoleClearStopsOldRunAndIsolatesFirstModelRequest(t *testing.T) {
	rt, old, _ := newConsoleProgressPersistenceRuntime(t, nil, "work", false)
	defer old.Generation.release()
	ctx := context.Background()
	old.Generation.paths = runtimepaths.FromReader(old.Generation.reader)
	memoryPath := old.Generation.paths.MemoryDBPath
	memoryStore, err := memories.Open(ctx, memoryPath)
	if err != nil {
		t.Fatal(err)
	}
	owner := audience.Owner()
	saved, saveErr := memoryStore.Save(ctx, owner, memories.Draft{
		Subject: memories.SubjectGeneral, Name: "saved-preference", Type: memories.TypeFeedback,
		Description: "Work preference", Body: "Use metric units.",
	})
	closeErr := memoryStore.Close()
	if saveErr != nil || closeErr != nil {
		t.Fatalf("saving memory: %v, closing memory store: %v", saveErr, closeErr)
	}
	if err := rt.store.Upsert(daemonruntime.TaskInfo{
		ID: "previous", TopicID: old.TopicID, Task: "pre-clear user text",
		Status: daemonruntime.TaskDone, CreatedAt: old.CreatedAt.Add(-time.Minute),
		Result: map[string]any{"final": map[string]any{"output": "pre-clear reply text"}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := rt.store.Update(old.TaskID, func(task *daemonruntime.TaskInfo) {
		task.LLMProfile = "previous-profile"
	}); err != nil {
		t.Fatal(err)
	}
	if history := rt.loadConsoleRunHistory(old); len(history) == 0 {
		t.Fatal("fixture needs previous history")
	}
	checkpoint, err := contextcheckpoint.NewFileStore(old.Generation.reader.GetString("file_state_dir"), old.runKey())
	if err != nil {
		t.Fatal(err)
	}
	const oldSummary = "pre-clear compacted history"
	if err := checkpoint.Save(ctx, 0, agent.ContextCheckpoint{
		Version: 1, Revision: 1, Message: llm.Message{Role: "user", Content: oldSummary},
	}); err != nil {
		t.Fatal(err)
	}
	rt.workspaceStore = workspace.NewStore(filepath.Join(t.TempDir(), "workspace_attachments.json"))
	dir := t.TempDir()
	sentinel := filepath.Join(dir, "keep.txt")
	if err := os.WriteFile(sentinel, []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := rt.workspaceStore.Set(old.ConversationKey, workspace.Attachment{WorkspaceDir: dir}); err != nil {
		t.Fatal(err)
	}
	lease, err := rt.runControl.StartLease(ctx, time.Minute, runtimecontrol.ActiveRun{
		Runtime: "console", ConversationKey: old.runKey(), TopicID: old.TopicID, TaskID: old.TaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Finish()

	topic, err := rt.clearTopic(old.TopicID, 0)
	if err != nil || topic.Generation != 1 || topic.LastLLMProfile != "previous-profile" || lease.Context.Err() == nil {
		t.Fatalf("clear = %+v, err = %v, old lease = %v", topic, err, lease.Context.Err())
	}
	zero := uint64(0)
	for _, command := range []string{"/models reset", "/models set Named"} {
		if _, err := rt.submitTask(ctx, daemonruntime.SubmitTaskRequest{
			Task: command, TopicID: old.TopicID, TopicGeneration: &zero,
		}); err == nil || !strings.Contains(err.Error(), "cleared") {
			t.Fatalf("stale %s admission = %v", command, err)
		}
	}
	if err := rt.store.Update(old.TaskID, func(info *daemonruntime.TaskInfo) {
		info.Status = daemonruntime.TaskDone
		info.Result = "late reply from old run"
	}); err != nil {
		t.Fatal(err)
	}

	old.Generation.commonDeps.ResolveLLMRouteWithProfile = func(purpose, profile string) (llmutil.ResolvedRoute, error) {
		if profile != "explicit-profile" {
			t.Errorf("requested profile = %q", profile)
		}
		route, err := old.Generation.commonDeps.ResolveLLMRoute(purpose)
		route.ClientConfig.Model = "explicit-model"
		return route, err
	}
	old.Generation.acquire()
	job, submitted, err := rt.acceptTask(old.Generation, "first message after clear", "", "explicit-profile", time.Minute, old.TopicID, "", "", nil, daemonruntime.TaskTrigger{Source: "ui"})
	if err != nil {
		old.Generation.release()
		t.Fatal(err)
	}
	if job.WorkspaceDir != dir || job.TopicGeneration != 1 || job.runKey() == old.runKey() || job.ConversationKey != old.ConversationKey {
		t.Errorf("fresh task = %+v", job)
	}
	if submitted.TopicGeneration != job.TopicGeneration {
		t.Errorf("submission generation = %d, want %d", submitted.TopicGeneration, job.TopicGeneration)
	}
	freshLease, err := rt.runControl.StartLease(ctx, time.Minute, runtimecontrol.ActiveRun{
		Runtime: "console", ConversationKey: job.runKey(), TopicID: job.TopicID, TaskID: job.TaskID,
	})
	if err != nil {
		t.Fatal(err)
	}
	rt.notificationHub = newConsoleNotificationHub()
	notifications, unsubscribe := rt.notificationHub.Subscribe()
	defer unsubscribe()
	_, err = rt.clearTopic(old.TopicID, 0)
	freshRunErr := freshLease.Context.Err()
	freshLease.Finish()
	if !errors.Is(err, daemonruntime.ErrTopicGenerationChanged) || freshRunErr != nil {
		t.Fatalf("stale clear = %v, fresh run = %v", err, freshRunErr)
	}
	select {
	case event := <-notifications:
		t.Fatalf("stale clear published %+v", event)
	default:
	}
	var request llm.Request
	job.Generation.bundle.taskRuntime.ClientDecorator = func(llm.Client, llmutil.ResolvedRoute) llm.Client {
		return topicNamingClientFunc(func(_ context.Context, req llm.Request) (llm.Result, error) {
			request = req
			return llm.Result{Text: `{"type":"final","output":"fresh reply"}`}, nil
		})
	}
	rt.handleTaskJob(ctx, job.runKey(), job)
	if request.Model != "explicit-model" {
		t.Errorf("fresh model request used %q", request.Model)
	}
	raw, err := json.Marshal(request.Messages)
	if err != nil {
		t.Fatal(err)
	}
	messages := string(raw)
	if !strings.Contains(messages, "first message after clear") {
		t.Fatalf("no first user message: %s", messages)
	}
	for _, oldText := range []string{"pre-clear user text", "pre-clear reply text", "late reply from old run", old.Task, oldSummary} {
		if strings.Contains(messages, oldText) {
			t.Errorf("model request contained old text %q", oldText)
		}
	}
	if tasks := rt.store.List(daemonruntime.TaskListOptions{TopicID: old.TopicID}); len(tasks) != 1 || tasks[0].ID != job.TaskID || tasks[0].Status != daemonruntime.TaskDone {
		t.Fatalf("new transcript = %+v", tasks)
	}
	if retained, found, err := checkpoint.Load(ctx); err != nil || !found || retained.Message.Content != oldSummary {
		t.Fatalf("previous checkpoint was changed: %+v, %v", retained, err)
	}
	if b, err := os.ReadFile(sentinel); err != nil || string(b) != "keep" {
		t.Fatalf("workspace changed: %q, %v", b, err)
	}
	reopened, err := memories.Open(ctx, memoryPath)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if memory, found, err := reopened.Get(ctx, owner, saved.Memory.ID); err != nil || !found ||
		memory.Body != saved.Memory.Body || memory.UpdatedAt != saved.Memory.UpdatedAt {
		t.Fatalf("saved memory changed: %+v, %v", memory, err)
	}
}

func TestConsoleClearDropsStaleQueuedJobWithoutRecoveringOtherTopic(t *testing.T) {
	f := newEditRuntimeFixture(t)
	ctx := context.Background()
	accepted, err := f.rt.submitTask(ctx, daemonruntime.SubmitTaskRequest{Task: "Queued before clear", TopicID: f.topicID})
	if err != nil {
		t.Fatal(err)
	}
	job, ok := f.rt.takePendingJob(accepted.ID)
	if !ok || job.TopicGeneration != 0 {
		t.Fatalf("expected a queued job in generation zero, got %+v", job)
	}
	// Another writer clears the topic while the job is still queued in the Console.
	writer := f.openStore(t)
	assertOtherTaskPreserved := interruptTaskInOtherTopic(t, writer)
	cleared, err := writer.ClearTopic(f.topicID, job.TopicGeneration)
	if err != nil {
		job.Generation.release()
		t.Fatal(err)
	}
	assertOtherTaskPreserved("after clear")

	f.rt.handleTaskJob(ctx, job.runKey(), job)
	assertOtherTaskPreserved("after dequeuing the stale job")
	archived, topic, err := writer.PeekTaskWithTopic(accepted.ID)
	if err != nil || archived == nil || archived.TopicGeneration != job.TopicGeneration ||
		topic.Generation != cleared.Generation || archived.Status != daemonruntime.TaskCanceled || archived.StartedAt != nil {
		t.Fatalf("stale job should be dropped without starting: task=%+v, topic=%+v, err=%v", archived, topic, err)
	}
}

func TestConsoleClearArchivesLateAgentLinkReply(t *testing.T) {
	f := newEditRuntimeFixture(t)
	writer := f.openStore(t)
	assertOtherTaskPreserved := interruptTaskInOtherTopic(t, writer)
	topic, err := f.rt.clearTopic(f.topicID, 0)
	if err != nil {
		t.Fatal(err)
	}
	assertOtherTaskPreserved("after clear")
	key := buildConsoleConversationKey(f.topicID)
	ctx := context.Background()
	fresh, err := f.rt.runControl.StartLease(ctx, time.Minute, runtimecontrol.ActiveRun{
		Runtime: "console", ConversationKey: daemonruntime.ConsoleRunKey(key, topic.Generation), TaskID: "fresh",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Finish()
	reply := agentlinkruntime.LateReply{
		Origin:    agentlink.Origin{Runtime: "console", TopicID: f.topicID, ConversationKey: key},
		ContactID: "peer",
		Message: agentlink.Message{
			MessageID: "old-reply", Envelope: busruntime.MessageEnvelope{Text: "Answer from the previous conversation"},
		},
	}
	if err := f.rt.deliverAgentLinkLateReply(ctx, reply); err != nil {
		t.Fatal(err)
	}
	assertOtherTaskPreserved("after archiving the late Agent Link reply")
	if got := fresh.SteerQueue.Drain(); len(got) != 0 {
		t.Fatalf("fresh run got old reply: %v", got)
	}
	mux := http.NewServeMux()
	daemonruntime.RegisterRoutes(mux, daemonruntime.RoutesOptions{Mode: "console", AuthToken: "token",
		TaskTopic: daemonruntime.TaskTopicRoutes{TaskReader: f.store}})
	req := httptest.NewRequest(http.MethodGet, "/tasks?topic_id="+f.topicID, nil)
	req.Header.Set("Authorization", "Bearer token")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var history struct {
		Generation uint64                   `json:"topic_generation"`
		Items      []daemonruntime.TaskInfo `json:"items"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &history) != nil ||
		history.Generation != topic.Generation || history.Items == nil || len(history.Items) != 0 {
		t.Fatalf("fresh transcript = %d %s", rec.Code, rec.Body)
	}
	archived, _, err := writer.PeekTaskWithTopic("agentlink-reply:old-reply")
	if err != nil || archived == nil || archived.TopicGeneration != 0 || archived.Status != daemonruntime.TaskDone ||
		!strings.Contains(archived.Task, reply.Message.Envelope.Text) {
		t.Fatalf("archived late reply = %+v, err=%v", archived, err)
	}
	reply.Origin.ConversationKey = daemonruntime.ConsoleRunKey(key, topic.Generation)
	reply.Message.MessageID = "fresh-reply"
	if err := f.rt.deliverAgentLinkLateReply(ctx, reply); err != nil {
		t.Fatal(err)
	}
	if got := fresh.SteerQueue.Drain(); len(got) != 1 {
		t.Fatalf("fresh run did not get its own reply: %v", got)
	}
}

func interruptTaskInOtherTopic(t *testing.T, store *daemonruntime.ConsoleFileStore) func(string) {
	t.Helper()
	other, err := store.CreateNamedTopic("Other topic")
	if err != nil {
		t.Fatal(err)
	}
	session, release, err := store.AcquireChatSession(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	interrupted := daemonruntime.TaskInfo{
		ID: "interrupted-chat", TopicID: other.ID, Status: daemonruntime.TaskRunning,
		Result: map[string]any{"final": map[string]any{"output": "recorded before interruption"}},
	}
	err = store.AdmitTask(&interrupted, daemonruntime.TaskTrigger{Source: "chat", Ref: session}, "")
	release()
	if err != nil {
		t.Fatal(err)
	}
	return func(stage string) {
		t.Helper()
		got, _, err := store.PeekTaskWithTopic(interrupted.ID)
		if err != nil || got == nil {
			t.Fatalf("%s: cannot read interrupted task: task=%+v err=%v", stage, got, err)
		}
		if got.Status != interrupted.Status || !reflect.DeepEqual(got.Result, interrupted.Result) {
			t.Errorf("%s: other task status=%q result=%v, want status=%q result=%v",
				stage, got.Status, got.Result, interrupted.Status, interrupted.Result)
		}
	}
}

func TestConsoleClearNotifiesDirectAndProxiedClientsFromEitherSide(t *testing.T) {
	remote, rt := newConsoleRuntimeMountTestServer("/morph", "runtime-token")
	rt.notificationHub = newConsoleNotificationHub()
	var err error
	rt.store, err = daemonruntime.NewConsoleFileStore(daemonruntime.ConsoleFileStoreOptions{})
	if err != nil {
		t.Fatal(err)
	}
	topic, err := rt.store.CreateNamedTopic("Shared")
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	daemonruntime.RegisterRoutes(mux, rt.routesOptions("runtime-token"))
	rt.handler = mux
	remote.streamTickets = newSessionStore("")
	upstream := httptest.NewServer(remote.handler())
	defer upstream.Close()
	defer remote.webSockets.CloseAndWait()

	const ref = "ep_remote"
	runtimeURL := upstream.URL + "/morph/runtime"
	client := newDaemonTaskClient(runtimeURL, "runtime-token")
	proxy, _ := newConsoleRuntimeMountTestServer("/", "")
	proxy.streamTickets = newSessionStore("")
	proxy.endpointByRef = map[string]runtimeEndpoint{ref: {Ref: ref, Client: client}}
	downstream := httptest.NewServer(proxy.handler())
	defer downstream.Close()
	defer proxy.webSockets.CloseAndWait()

	dial := func(base string, srv *server, prefix, endpoint string) *websocket.Conn {
		t.Helper()
		ticket, _, err := srv.streamTickets.Create(time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		query := url.Values{"ticket": {ticket}, "endpoint": {endpoint}}
		conn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(base, "http")+prefix+"/api/notifications/ws?"+query.Encode(), nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		return conn
	}
	direct := dial(upstream.URL, remote, "/morph", "")
	relayed := dial(downstream.URL, proxy, "", ref)
	clearPath := "/topics/" + topic.ID + "/clear"
	for _, generation := range []uint64{1, 2} {
		// One request goes directly to the runtime. The other takes the endpoint client
		// used by the Console's authenticated proxy.
		if generation == 1 {
			req, err := http.NewRequest(http.MethodPost, runtimeURL+clearPath, strings.NewReader(`{"topic_generation":0}`))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer runtime-token")
			resp, err := upstream.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("direct clear status = %d", resp.StatusCode)
			}
		} else {
			status, body, err := client.Proxy(context.Background(), http.MethodPost, clearPath, []byte(`{"topic_generation":1}`), "application/json")
			if err != nil || status != http.StatusOK {
				t.Fatalf("proxied clear = %d, %s, %v", status, body, err)
			}
		}
		for _, socket := range []*websocket.Conn{direct, relayed} {
			_ = socket.SetReadDeadline(time.Now().Add(3 * time.Second))
			var event consoleNotification
			if err := socket.ReadJSON(&event); err != nil || event.Type != "topic_cleared" || event.TopicID != topic.ID || event.Generation != generation {
				t.Fatalf("notification = %+v, %v", event, err)
			}
		}
	}
}
