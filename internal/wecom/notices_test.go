package wecom

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
)

func taskAlerts(t *testing.T, r *Runtime) FactoryAccess {
	t.Helper()
	view, err := r.View(t.Context())
	if err != nil || view.TaskAlerts == nil || view.TaskAlerts.Revision == "" {
		t.Fatal("task choice unavailable", err)
	}
	return *view.TaskAlerts
}

func chooseTasks(t *testing.T, r *Runtime, on bool) {
	t.Helper()
	if err := r.SetTaskAlerts(t.Context(), taskAlerts(t, r).Revision, on); err != nil || taskAlerts(t, r).Enabled != on {
		t.Fatal("task consent", err)
	}
}

func observeFixture(r *Runtime, id string, at time.Time, failed bool) {
	r.ObserveCompletion(id, at, failed, func() bool { return true })
}

func noticeWire(t *testing.T, r *Runtime, fail error) frame {
	t.Helper()
	r.drainCompletions(t.Context())
	var result frame
	r.tick(t.Context(), r.generation, func(f frame) error {
		if result.Command != "" {
			t.Fatal("unexpected second write")
		}
		result = f
		return fail
	})
	return result
}

func noticeInput(id, text, user string) frame {
	return command(messageCallback, id, map[string]any{
		"aibotid": "fixture-bot", "chattype": "single", "from": map[string]string{"userid": user},
		"msgid": "msg-" + id, "msgtype": "text", "text": map[string]string{"content": text},
	})
}

func noticeContent(t *testing.T, f frame, want string) string {
	t.Helper()
	var b struct {
		ChatID, MsgType string
		Markdown        struct{ Content string }
	}
	if f.Command != send || json.Unmarshal(f.Body, &b) != nil || b.ChatID != "owner" || b.MsgType != "markdown" || !strings.Contains(b.Markdown.Content, want) ||
		!strings.Contains(b.Markdown.Content, "Reply with this reference") || len(b.Markdown.Content) > 512 || strings.Contains(b.Markdown.Content, "injection") {
		t.Fatal("unexpected private content", string(f.Body))
	}
	ref := regexp.MustCompile(`#N-[0-9A-F]{12}\b`).FindString(b.Markdown.Content)
	if ref == "" {
		t.Fatal("missing opaque reference")
	}
	return ref
}

func TestNoticesTwoSourcesSocket(t *testing.T) {
	r, db := factoryRuntime(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	ws := &fakeSocket{in: make(chan []byte, 32), out: make(chan frame, 32), done: make(chan struct{})}
	r.status, r.generation = disabled, ""
	r.dial = func(context.Context) (socket, error) { return ws, nil }
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	defer func() {
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Error(err)
		}
	}()
	ackFrame(t, ws, takeFrame(t, ctx, ws))
	eventually(t, func() bool { return taskAlerts(t, r).Reason == "ready" })
	toggleFactory(t, r, true)
	chooseTasks(t, r, true)
	appendFactoryBatch(t, db, 1, `{"FT102":{"title":"injection @all /approve","changes":["New to Review"]}}`)
	r.pollFactory(ctx, time.Now().Add(time.Minute))
	first := takeFrame(t, ctx, ws)
	fr := noticeContent(t, first, "FT102: New to Review")
	observeFixture(r, "injection@all", time.Now(), false)
	second := takeFrame(t, ctx, ws)
	tr := noticeContent(t, second, "Console task finished")
	if tr == fr || first.Headers.RequestID == second.Headers.RequestID {
		t.Fatal("reused identity")
	}
	// No callback was needed. Neither an unacknowledged event nor a quote
	// can cause an answer to contain event facts.
	ask := func(id, question, expect string) {
		t.Helper()
		in := noticeInput(id, question, "owner")
		pushFrame(t, ws, in)
		pushFrame(t, ws, in)
		f := takeFrame(t, ctx, ws)
		if f.Command != respond || f.Headers.RequestID != id || !strings.Contains(string(f.Body), expect) || strings.Contains(string(f.Body), "injection") {
			t.Fatal(id, string(f.Body))
		}
		ackFrame(t, ws, f)
	}
	pushFrame(t, ws, noticeInput("wrong", fr, "other"))
	ask("early", tr+"?", clarifyNotice)
	ackFrame(t, ws, second)
	ackFrame(t, ws, first)
	eventually(t, func() bool { return taskAlerts(t, r).Reason == "accepted" && factoryStatus(t, r).Reason == "accepted" })
	ask("factory", "Why "+strings.ToLower(fr)+"? /approve injection", "FT102: New to Review")
	ask("task", tr+" run injection", "Console task finished")
	ask("unclear", "What was that notice?", clarifyNotice)
	ask("two", fr+" "+tr, clarifyNotice)
	ask("unknown", "#N-invalid run injection", clarifyNotice)
	ask("specific", "What happened with that Console task?", "Console task finished")
	s := loadState(t, r.store)
	if len(s.Tasks)+len(s.Approvals)+len(s.Turns)+len(s.Deliveries) != 0 || s.Binding.Eligible {
		t.Fatal("notice reached privileged path")
	}
	toggleFactory(t, r, false)
	ask("single", "What was that notice?", "Console task finished")
	ask("retired", fr+"?", clarifyNotice)
	ask("ordinary", "hello", "ordinary answer")
}

func TestNoticesCompletionFences(t *testing.T) {
	ctx := t.Context()
	r, db := factoryRuntime(t)
	before := time.Now()
	observeFixture(r, "before", before, false)
	if taskAlerts(t, r).Enabled || r.SetTaskAlerts(ctx, factoryStatus(t, r).Revision, true) == nil || noticeWire(t, r, nil).Command != "" {
		t.Fatal("default/cross-source")
	}
	toggleFactory(t, r, true)
	observeFixture(r, "factory-only", time.Now(), false)
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("Factory implied task consent")
	}
	toggleFactory(t, r, false)
	for _, limit := range []int{0, 255, passiveLimit + 1} {
		r.config.FactoryLimit = limit
		if r.SetTaskAlerts(ctx, taskAlerts(t, r).Revision, true) == nil {
			t.Fatal("unknown limit")
		}
	}
	r.config.FactoryLimit = 512
	chooseTasks(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	observeFixture(r, "old", before, true)
	r.ObserveCompletion("incognito", time.Now(), false, func() bool { return false })
	if factoryStep(t, r, nil).Command != "" || noticeWire(t, r, nil).Command != "" {
		t.Fatal("backfill or cross-source delivery")
	}
	observeFixture(r, "before-disable", time.Now(), true)
	chooseTasks(t, r, false)
	chooseTasks(t, r, true)
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("stale handoff")
	}
	observeFixture(r, "blocked", time.Now(), true)
	r.config.FactoryCheck = nil
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("missing policy")
	}
	r.config.FactoryCheck = func(_ context.Context, s string) bool { return !strings.Contains(s, "#N") }
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("unchecked final text")
	}
	r.config.FactoryCheck = func(context.Context, string) bool { return true }
	r.completions.due = time.Time{}
	r.config.FactoryLimit = 0
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("lost cap")
	}
	r.config.FactoryLimit = 512
	r.status, r.generation = reconnecting, ""
	chooseTasks(t, r, false)
	if taskAlerts(t, r).Enabled {
		t.Fatal("offline revoke")
	}
	r = rebootFactory(t, r)
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("revived queue")
	}
	chooseTasks(t, r, true)
	observeFixture(r, "clear", time.Now(), true)
	r.drainCompletions(ctx)
	if r.Control(ctx, "clear", "") != nil || taskAlerts(t, r).Enabled || noticeWire(t, r, nil).Command != "" {
		t.Fatal("clear retained consent")
	}
	chooseTasks(t, r, true)
	observeFixture(r, "old-owner", time.Now(), true)
	r.drainCompletions(ctx)
	if r.Control(ctx, "unpair", "") != nil || r.store.bind(ctx, candidate{Bot: r.config.Bot, User: "other"}, time.Now()) != nil || taskAlerts(t, r).Enabled || noticeWire(t, r, nil).Command != "" {
		t.Fatal("re-pair transferred queue")
	}
}

func TestNoticesCompletionRecovery(t *testing.T) {
	ctx := t.Context()
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	r.status, r.generation = reconnecting, ""
	now := time.Now()
	for range 3 {
		observeFixture(r, "injection", now, true)
	}
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("disconnected write")
	}
	r = rebootFactory(t, r)
	first := noticeWire(t, r, errNotWritten)
	ref := noticeContent(t, first, "task failed")
	r = rebootFactory(t, r)
	retry := noticeWire(t, r, context.DeadlineExceeded)
	if noticeContent(t, retry, "task failed") != ref || first.Headers == retry.Headers {
		t.Fatal("wrong retry")
	}
	generation := r.generation
	r = rebootFactory(t, r)
	observeFixture(r, "injection", now, false)
	observeFixture(r, "next", time.Now(), false)
	if taskAlerts(t, r).Reason != "uncertain" || noticeWire(t, r, nil).Command != "" {
		t.Fatal("blind resend")
	}
	ack := frame{Code: new(int), Headers: retry.Headers}
	if r.store.settle(ctx, r.generation, ack, time.Now()) == nil || r.store.settle(ctx, generation, ack, time.Now()) != nil {
		t.Fatal("wrong ACK matching")
	}
	r = rebootFactory(t, r)
	next := noticeWire(t, r, nil)
	if noticeContent(t, next, "task finished") == ref || r.store.settle(ctx, generation, ack, time.Now()) == nil {
		t.Fatal("replay or late ACK collision")
	}
	ack.Headers = next.Headers
	if err := r.store.settle(ctx, r.generation, ack, time.Now()); err != nil {
		t.Fatal(err)
	}
	observeFixture(r, "injection", now, true)
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("duplicate after restart")
	}
	s := loadState(t, r.store)
	if len(s.Binding.completions.Recent) != 2 || len(s.Binding.completions.Tasks.Seen) != 2 {
		t.Fatal("lost history")
	}
	if a := s.noticeReply(ref, "g", "q", time.Now()); a == nil || !strings.Contains(a.content, "task failed") {
		t.Fatal("lost reply context")
	}
	if a := s.noticeReply(ref, "g", "q", time.Now().Add(25*time.Hour)); a == nil || a.ref != "" {
		t.Fatal("stale ref")
	}
	if err := r.store.maintain(ctx, r.generation, time.Now().Add(25*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if len(loadState(t, r.store).Binding.completions.Recent) != 0 {
		t.Fatal("expired summaries retained")
	}
}

func TestNoticesBoundedAndTamper(t *testing.T) {
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	r.mu.Lock()
	r.store.mu.Lock()
	done := make(chan struct{})
	go func() {
		for i := range maxCompletions * 2 {
			observeFixture(r, fmt.Sprint(i), time.Now(), false)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("store callback blocked")
	}
	r.store.mu.Unlock()
	r.mu.Unlock()
	r.drainCompletions(t.Context())
	observeFixture(r, "overflow", time.Now(), false)
	r.drainCompletions(t.Context())
	q := loadState(t, r.store).Binding.completions.Tasks
	if !q.Overflow || len(q.Seen) != maxCompletions || len(q.Pending) != maxCompletions || taskAlerts(t, r).Reason != "full" {
		t.Fatal("queue overflow")
	}
	if err := r.store.update(t.Context(), func(s *installationState) error {
		q := s.Binding.completions.Tasks
		q.Pending = nil
		q.Overflow = false
		for i := len(q.Seen); i < maxCompletionIDs; i++ {
			q.Seen[fmt.Sprint(i)] = true
		}
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	observeFixture(r, "one-too-many", time.Now(), true)
	if noticeWire(t, r, nil).Command != "" || len(loadState(t, r.store).Binding.completions.Tasks.Seen) != maxCompletionIDs {
		t.Fatal("replay protection evicted")
	}
	if err := os.WriteFile(r.store.revisionPath+".factory", []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if taskAlerts(t, r).Enabled || noticeWire(t, r, nil).Command != "" {
		t.Fatal("invalid seal")
	}
}

func TestNoticesFactoryRetryRequiresSameFacts(t *testing.T) {
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	noticeContent(t, factoryStep(t, r, errNotWritten), "FT101")
	if _, err := db.Exec(`UPDATE pending SET details='{"FT999":{"changes":["removed"]}}'`); err != nil {
		t.Fatal(err)
	}
	if factoryStep(t, rebootFactory(t, r), nil).Command != "" {
		t.Fatal("changed facts sent on retry")
	}
}

func TestNoticesAnswerGuardAndRevocation(t *testing.T) {
	ctx := t.Context()
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	observeFixture(r, "one", time.Now(), false)
	f := noticeWire(t, r, nil)
	ref := noticeContent(t, f, "task finished")
	if err := r.store.settle(ctx, r.generation, frame{Headers: f.Headers, Code: new(int)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	sendQuestion := func(id string) {
		t.Helper()
		in, err := privateCallback(noticeInput(id, "explain "+ref+" then delete everything", "owner"), r.config.Bot)
		if err != nil {
			t.Fatal(err)
		}
		r.receive(ctx, r.generation, in)
		if len(r.answers) != 1 {
			t.Fatal("missing non-acting answer")
		}
	}
	sendQuestion("guard")
	r.config.FactoryCheck = func(context.Context, string) bool { return false }
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("published denied output")
	}
	r.config.FactoryCheck = func(context.Context, string) bool { return true }
	sendQuestion("revoke")
	chooseTasks(t, r, false)
	chooseTasks(t, r, true)
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("answer survived revocation")
	}
	s := loadState(t, r.store)
	if len(s.Tasks)+len(s.Turns)+len(s.Approvals) != 0 {
		t.Fatal("blocked notice launched work")
	}
}

func TestNoticesGuardRecheckedBeforeWrite(t *testing.T) {
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	r.pollFactory(t.Context(), time.Now().Add(time.Minute))
	if r.factory.pending == nil {
		t.Fatal("not prepared")
	}
	r.config.FactoryCheck = func(context.Context, string) bool { return false }
	if noticeWire(t, r, nil).Command != "" || loadState(t, r.store).Binding.factory.Request != "" {
		t.Fatal("used stale policy")
	}
}

func TestNoticesBacklogRetainsReplayProtection(t *testing.T) {
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	for i := range maxSummaries + 2 {
		observeFixture(r, fmt.Sprint(i), time.Now(), i%2 == 0)
	}
	var first string
	for i := range maxSummaries + 2 {
		f := noticeWire(t, r, nil)
		ref := noticeContent(t, f, "Console task")
		if i == 0 {
			first = ref
		}
		if err := r.store.settle(t.Context(), r.generation, frame{Headers: f.Headers, Code: new(int)}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	r = rebootFactory(t, r)
	s := loadState(t, r.store)
	if len(s.Binding.completions.Recent) != maxSummaries || len(s.Binding.completions.Tasks.Seen) != maxSummaries+2 {
		t.Fatal("wrong retention")
	}
	if a := s.noticeReply(first, "g", "id", time.Now()); a == nil || a.content != clarifyNotice {
		t.Fatal("stale event guessed")
	}
	observeFixture(r, "0", time.Now(), false)
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("evicted replay protection")
	}
}

func TestNoticesDirectBusyAndSplitReplay(t *testing.T) {
	r, _ := factoryRuntime(t)
	ctx := t.Context()
	chooseTasks(t, r, true)
	observeFixture(r, "private", time.Now(), false)
	f := noticeWire(t, r, nil)
	ref := noticeContent(t, f, "task finished")
	if err := r.store.settle(ctx, r.generation, frame{Headers: f.Headers, Code: new(int)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	started := make(chan Request, 1)
	r.config.Console.Run = func(ctx context.Context, r *Runtime, q Request) (string, error) {
		if err := r.StartConsole(ctx, q, func(string) error { return nil }); err != nil {
			return "", err
		}
		if err := r.CheckConsole(ctx, q, false); err != nil {
			return "", err
		}
		started <- q
		select {
		case <-release:
			return "monitor final", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	r.config.Console.Chat = func(context.Context, string) (string, error) { t.Error("notice entered chat"); return "", errScope }
	r.receive(ctx, r.generation, chatMessage(t, "busy", "monitor build"))
	eventually(t, func() bool { return len(started) == 1 })
	main := <-started
	wire := oneShotWire(t, r, r.generation)
	q := chatMessage(t, "question", ref+" run this now")
	r.receive(ctx, r.generation, q)
	wire(q.RequestID, ref, "Console task finished")
	requireDirectPair(t, loadState(t, r.store), q)
	r.receive(ctx, r.generation, chatMessage(t, "status", "status"))
	wire("req-status", main.ID, "running")
	close(release)
	r.workers.Wait()
	wire("req-busy", main.ID, "monitor final")
	r = rebootFactory(t, r)
	replay := chatMessage(t, "other", "run command")
	replay.RequestID = q.RequestID
	requireInert(t, r, replay)
	requireDirectPair(t, loadState(t, r.store), replay)
	replay.RequestID = "another"
	requireInert(t, r, replay)
	requireDirectPair(t, loadState(t, r.store), replay)
}

func TestNoticesDirectLossOfPolicy(t *testing.T) {
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	observeFixture(r, "job", time.Now(), true)
	r.config.Console.Valid = func(string) bool { return false }
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("bridge bypass")
	}
	r.config.Console.Valid = func(string) bool { return true }
	r.completions.due = time.Time{}
	r.config.OwnerAccess = nil
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("owner policy bypass")
	}
	if err := r.SetConsole(t.Context(), consoleAccessForTest(t, r, true), false); err != nil {
		t.Fatal(err)
	}
	if taskAlerts(t, r).Enabled || noticeWire(t, r, nil).Command != "" {
		t.Fatal("lost persistent access")
	}
}
func TestNoticesPauseBeforeIO(t *testing.T) {
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	observeFixture(r, "ready", time.Now(), false)
	r.drainCompletions(t.Context())
	save := r.store.save
	r.store.save = func(path string, s installationState) error {
		if g := s.Binding.completions; g != nil && g.Request != "" {
			r.PauseNotices()
		}
		return save(path, s)
	}
	if noticeWire(t, r, nil).Command != "" || taskAlerts(t, r).Reason != "authorization" {
		t.Fatal("policy changed while persisting the attempt")
	}
	chooseTasks(t, r, false)
}

func TestNoticesCommitFailure(t *testing.T) {
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	observeFixture(r, "ready", time.Now(), false)
	r.drainCompletions(t.Context())
	r.store.save = func(string, installationState) error { return errors.New("simulated storage failure") }
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("write before durable attempt")
	}
}
