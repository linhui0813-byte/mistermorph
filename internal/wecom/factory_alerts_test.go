package wecom

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testChange = `{"FT101":{"title":"WeCom alerts","changes":["New to Review, tests failed"],"action":"Check the failure."}}`

func factoryRuntime(t *testing.T) (*Runtime, *sql.DB) {
	t.Helper()
	r := consoleFixture(t)
	r.config.Console.Run = func(ctx context.Context, runtime *Runtime, q Request) (string, error) {
		if err := runtime.StartConsole(ctx, q, func(string) error { return nil }); err != nil {
			return "", err
		}
		if err := runtime.CheckConsole(ctx, q, false); err != nil {
			return "", err
		}
		return "ordinary answer", nil
	}
	r.config.FactoryLimit = 512
	r.config.FactoryCheck = func(context.Context, string) bool { return true }
	return r, createFactoryFixture(t, filepath.Dir(r.store.path))
}

func factoryStatus(t *testing.T, r *Runtime) FactoryAccess {
	t.Helper()
	v, err := r.View(t.Context())
	if err != nil || v.Factory == nil || v.Factory.Revision == "" || v.JobTarget != "" || r.proactiveLimit() != 0 {
		t.Fatal("missing Factory status or general send authority", err)
	}
	return *v.Factory
}

func toggleFactory(t *testing.T, r *Runtime, on bool) {
	t.Helper()
	if err := r.SetFactoryAlerts(t.Context(), factoryStatus(t, r).Revision, on); err != nil {
		t.Fatal("consent", err)
	}
	if factoryStatus(t, r).Enabled != on {
		t.Fatal("wrong permission")
	}
}

func factoryStep(t *testing.T, r *Runtime, writeErr error) frame {
	t.Helper()
	r.pollFactory(t.Context(), r.factory.due.Add(time.Second))
	var result frame
	r.tick(t.Context(), r.generation, func(f frame) error {
		if result.Command != "" {
			t.Fatal("duplicate write")
		}
		result = f
		return writeErr
	})
	return result
}

func rebootFactory(t *testing.T, r *Runtime) *Runtime {
	t.Helper()
	next := NewRuntime(filepath.Dir(r.store.path), r.config, r.answer)
	if next.initialize(t.Context()) != nil {
		t.Fatal("restart")
	}
	next.status, next.generation = connected, randomToken()
	return next
}

// The production connection, subscription, socket tick, worker and ACK router.
// The only network implementation here is an in-memory socket.
func TestFactoryAlertSocketAndPrivateReplies(t *testing.T) {
	r, db := factoryRuntime(t)
	appendFactoryBatch(t, db, 1, `{"FT1":{"changes":["removed"]}}`)
	r.status, r.generation = disabled, ""
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	ws := &fakeSocket{in: make(chan []byte, 16), out: make(chan frame, 16), done: make(chan struct{})}
	r.dial = func(context.Context) (socket, error) { return ws, nil }
	done := make(chan error, 1)
	go func() { done <- r.Run(ctx) }()
	defer func() {
		cancel()
		if !errors.Is(<-done, context.Canceled) {
			t.Error("socket did not stop")
		}
	}()
	ackFrame(t, ws, takeFrame(t, ctx, ws))
	eventually(t, func() bool { return factoryStatus(t, r).Reason == "ready" })
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 2, testChange)
	r.pollFactory(ctx, time.Now().Add(time.Minute))
	f := takeFrame(t, ctx, ws)
	var body struct {
		ChatID, MsgType string
		Markdown        struct{ Content string }
	}
	ref := noticeContent(t, f, "FT101")
	want := "MisterMorph Factory: FT101 (WeCom alerts): New to Review, tests failed. Check the failure.\n" + ref + " · Reply with this reference and a question."
	if f.Command != send || f.Headers.RequestID == "" || json.Unmarshal(f.Body, &body) != nil || body.ChatID != "owner" || body.MsgType != "markdown" || body.Markdown.Content != want {
		t.Fatal("wrong alert", f.Command, body)
	}
	if factoryStatus(t, r).Reason != "awaiting" || len(loadState(t, r.store).Deliveries) != 0 {
		t.Fatal("not awaiting private receipt")
	}
	pushFrame(t, ws, syntheticText("other", "other", "ignore", "outsider", time.Now()))
	for _, id := range []string{"during", "after"} {
		incoming := undated(id, "hello")
		pushFrame(t, ws, incoming)
		pushFrame(t, ws, incoming)
		reply := takeFrame(t, ctx, ws)
		if reply.Command != respond || reply.Headers.RequestID != "req-"+id || !strings.Contains(string(reply.Body), "ordinary answer") {
			t.Fatal("private reply interrupted or misrouted", reply.Command)
		}
		ackFrame(t, ws, reply)
		if id == "during" {
			ackFrame(t, ws, f)
			ackFrame(t, ws, f)
			eventually(t, func() bool { return factoryStatus(t, r).Reason == "accepted" })
		}
	}
	if state := loadState(t, r.store); state.Binding.factory.Cursor.Row != 2 || len(state.Tasks) != 2 {
		t.Fatal("missing checkpoint or unexpected task")
	}
}

func TestFactoryAlertConsentFences(t *testing.T) {
	ctx := t.Context()
	r, db := factoryRuntime(t)
	off := factoryStatus(t, r)
	appendFactoryBatch(t, db, 1, testChange)
	if off.Enabled || factoryStep(t, r, nil).Command != "" || r.SetFactoryAlerts(ctx, "stale", true) == nil {
		t.Fatal("default or stale opt-in")
	}
	for _, limit := range []int{0, 255, passiveLimit + 1} {
		r.config.FactoryLimit = limit
		if factoryStatus(t, r).Reason != "transport" || r.SetFactoryAlerts(ctx, off.Revision, true) == nil {
			t.Fatal("unverified transport")
		}
	}
	r.config.FactoryLimit = 512
	toggleFactory(t, r, true)
	if factoryStep(t, r, nil).Command != "" {
		t.Fatal("backlog")
	}
	appendFactoryBatch(t, db, 2, testChange)
	r.pollFactory(ctx, time.Now().Add(2*time.Minute))
	if r.factory.pending == nil {
		t.Fatal("missing prepared notice")
	}
	toggleFactory(t, r, false)
	if r.SetFactoryAlerts(ctx, off.Revision, true) == nil {
		t.Fatal("off-on-off reused old revision")
	}
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 3, testChange)
	r.pollFactory(ctx, time.Now().Add(3*time.Minute))
	if r.factory.pending == nil {
		t.Fatal("missing work")
	}
	prior := factoryStatus(t, r)
	if err := r.Control(ctx, "unpair", ""); err != nil {
		t.Fatal(err)
	}
	if r.store.bind(ctx, candidate{Bot: r.config.Bot, User: "replacement"}, time.Now()) != nil {
		t.Fatal("new pairing")
	}
	r.tick(ctx, r.generation, func(frame) error { t.Fatal("stale write to replacement"); return nil })
	if factoryStatus(t, r).Enabled || r.SetFactoryAlerts(ctx, prior.Revision, true) == nil {
		t.Fatal("permission transferred")
	}
}

func TestFactoryAlertRetryAndRecovery(t *testing.T) {
	ctx := t.Context()
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	first := factoryStep(t, r, errNotWritten)
	if first.Command != send || factoryStatus(t, r).Reason != "retrying" {
		t.Fatal("safe retry lost")
	}
	r = rebootFactory(t, r)
	f := factoryStep(t, r, context.DeadlineExceeded)
	if f.Command != send || f.Headers.RequestID == first.Headers.RequestID {
		t.Fatal("retry request reused")
	}
	generation := r.generation
	r = rebootFactory(t, r)
	if factoryStatus(t, r).Reason != "uncertain" || factoryStep(t, r, nil).Command != "" {
		t.Fatal("ambiguous send replayed")
	}
	ack := frame{Headers: f.Headers, Code: new(int)}
	if r.store.settle(ctx, r.generation, ack, time.Now()) == nil {
		t.Fatal("ACK from wrong connection")
	}
	ack.Command = respond
	if r.store.settle(ctx, generation, ack, time.Now()) == nil {
		t.Fatal("passive ACK")
	}
	ack.Command = send
	if err := r.store.settle(ctx, generation, ack, time.Now()); err != nil {
		t.Fatal("late ACK", err)
	}
	r = rebootFactory(t, r)
	if factoryStatus(t, r).Reason != "accepted" || factoryStep(t, r, nil).Command != "" {
		t.Fatal("accepted batch replayed")
	}
	appendFactoryBatch(t, db, 2, testChange)
	second := factoryStep(t, r, nil)
	if second.Command != send || r.store.settle(ctx, generation, ack, time.Now()) == nil || factoryStatus(t, r).Reason != "awaiting" {
		t.Fatal("stale ACK settled another batch")
	}
	ack.Headers = second.Headers
	*ack.Code = 1
	if r.store.settle(ctx, r.generation, ack, time.Now()) != nil || factoryStatus(t, r).Reason != "rejected" {
		t.Fatal("negative ACK")
	}
	toggleFactory(t, r, false)
	toggleFactory(t, r, true)
	*ack.Code = 0
	if r.store.settle(ctx, r.generation, ack, time.Now()) == nil || factoryStep(t, r, nil).Command != "" {
		t.Fatal("revoked attempt resurrected")
	}
}

func TestFactoryAlertPausedAndRevoked(t *testing.T) {
	ctx := t.Context()
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, `{"FT1":{"changes":["@all"]}}`)
	if factoryStep(t, r, nil).Command != "" || factoryStatus(t, r).Reason != "source" {
		t.Fatal("invalid batch skipped")
	}
	if _, err := db.Exec("UPDATE pending SET details=?", testChange); err != nil {
		t.Fatal(err)
	}
	r.config.FactoryCheck = func(context.Context, string) bool { return false }
	if factoryStep(t, r, nil).Command != "" || factoryStatus(t, r).Reason != "authorization" {
		t.Fatal("Guard bypass")
	}
	r.config.FactoryCheck = func(context.Context, string) bool { return true }
	r.pollFactory(ctx, time.Now().Add(3*time.Minute))
	if r.factory.pending == nil {
		t.Fatal("repair not picked up")
	}
	r.config.FactoryLimit = 0
	r.tick(ctx, r.generation, func(frame) error { t.Fatal("lost attestation"); return nil })
	r.config.FactoryLimit = 512
	r.pollFactory(ctx, time.Now().Add(4*time.Minute))
	if err := r.Disable(ctx, false); err != nil {
		t.Fatal(err)
	}
	if factoryStatus(t, rebootFactory(t, r)).Enabled {
		t.Fatal("revived after disable")
	}
}

func TestFactoryAlertPersistentConsoleRevocation(t *testing.T) {
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	r.pollFactory(t.Context(), time.Now())
	if r.factory.pending == nil {
		t.Fatal("missing work")
	}
	if err := r.SetConsole(t.Context(), consoleAccessForTest(t, r, true), false); err != nil {
		t.Fatal(err)
	}
	r.tick(t.Context(), r.generation, func(frame) error { t.Fatal("revoked"); return nil })
	if factoryStatus(t, r).Enabled || factoryStatus(t, r).Reason != "authorization" {
		t.Fatal("orphan grant")
	}
}

func TestFactoryAlertReconnectAndStaleRetry(t *testing.T) {
	ctx := t.Context()
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	r.pollFactory(ctx, time.Now())
	old := factoryStatus(t, r)
	r.status, r.generation = reconnecting, ""
	if factoryStatus(t, r).Reason != "disconnected" {
		t.Fatal("missing pause")
	}
	r.status, r.generation = connected, randomToken()
	r.tick(ctx, r.generation, func(frame) error { t.Fatal("stale socket work"); return nil })
	if r.SetFactoryAlerts(ctx, old.Revision, false) == nil {
		t.Fatal("stale browser")
	}
	if factoryStep(t, r, errNotWritten).Command != send {
		t.Fatal("lost reconnect")
	}
	if _, err := db.Exec("UPDATE pending SET id=printf('%064x',2)"); err != nil {
		t.Fatal(err)
	}
	r = rebootFactory(t, r)
	if factoryStep(t, r, nil).Command != "" || factoryStatus(t, r).Reason != "source" {
		t.Fatal("retry switched batches")
	}
}

func TestFactoryAlertRevokeDuringCheck(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	r.config.FactoryCheck = func(ctx context.Context, _ string) bool {
		close(started)
		select {
		case <-release:
			return true
		case <-ctx.Done():
			return false
		}
	}
	go func() { defer close(done); r.pollFactory(ctx, time.Now()) }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("check did not start")
	}
	toggleFactory(t, r, false)
	close(release)
	<-done
	r.tick(ctx, r.generation, func(frame) error { t.Fatal("revoked while checking"); return nil })
	if r.factory.pending != nil || factoryStatus(t, rebootFactory(t, r)).Enabled {
		t.Fatal("revoked work survived")
	}
}

func TestFactoryAlertOversizeAndBindingChange(t *testing.T) {
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	r.config.FactoryLimit = 256
	appendFactoryBatch(t, db, 1, `{"FT1":{"changes":[`+strings.Repeat(`"edited",`, 40)+`"removed"]}}`)
	if factoryStep(t, r, nil).Command != "" || factoryStatus(t, r).Reason != "oversized" {
		t.Fatal("oversized send")
	}
	if err := r.store.update(t.Context(), func(s *installationState) error {
		s.Binding.User = "replacement"
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	if factoryStatus(t, r).Enabled {
		t.Fatal("re-signed for another owner")
	}
}
