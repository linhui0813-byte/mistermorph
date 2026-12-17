package wecom

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/quailyquaily/mistermorph/guard"
)

func followRuntime(t *testing.T, answer func(context.Context, Request) (string, error)) *Runtime {
	t.Helper()
	r := NewRuntime(t.TempDir(), Config{Bot: "fixture-bot", Enabled: true, FreshnessVerified: true, ProactiveLimit: 512}, answer)
	if err := r.initialize(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := r.store.bind(t.Context(), candidate{Bot: r.config.Bot, User: "owner"}, time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	r.status = connected
	return r
}

func followMessage(t *testing.T, id, text string) callback {
	t.Helper()
	c, err := privateCallback(syntheticText(id, "msg-"+id, text, "owner", time.Now()), "fixture-bot")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func followWire(t *testing.T, r *Runtime, generation string, request string, parts ...string) {
	t.Helper()
	var frames []frame
	r.tick(t.Context(), generation, func(f frame) error { frames = append(frames, f); return nil })
	if len(parts) == 0 && len(frames) == 0 {
		return
	}
	if len(frames) != 1 || len(parts) == 0 {
		t.Fatalf("got %d frames, expected %v", len(frames), parts)
	}
	f := frames[0]
	if request != "" && (f.Command != respond || f.Headers.RequestID != request) {
		t.Fatalf("wrong callback %v", f.Headers)
	}
	if request == "" && (f.Command != send || !strings.Contains(string(f.Body), `"chatid":"owner"`)) {
		t.Fatalf("wrong destination %s", f.Body)
	}
	for _, part := range parts {
		if !strings.Contains(string(f.Body), part) {
			t.Fatalf("missing %q in %s", part, f.Body)
		}
	}
}

func TestFollowMonitor(t *testing.T) {
	ctx := t.Context()
	started := make(chan Request, 6)
	release := make(chan struct{})
	r := followRuntime(t, func(ctx context.Context, q Request) (string, error) {
		started <- q
		if q.Text == "monitor build" {
			select {
			case <-release:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			return "build passed", nil
		}
		if q.Text == "What is 2+2?" {
			if !q.ChatOnly || len(q.History) > 0 {
				t.Error("side received privilege or history")
			}
			return "four", nil
		}
		return "done", nil
	})
	first := followMessage(t, "main", "monitor build")
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() { r.receive(ctx, "g", first) })
	}
	wg.Wait()
	r.work(ctx)
	eventually(t, func() bool { return len(started) > 0 })
	primary := <-started
	followWire(t, r, "g", "main", primary.ID, "Working")
	r.receive(ctx, "g", followMessage(t, "status", "怎么样了？"))
	followWire(t, r, "g", "status", primary.ID, "running")
	for _, id := range []string{"one", "two"} {
		r.receive(ctx, "g", followMessage(t, id, "run "+id))
		followWire(t, r, "g", id, "Queued")
	}
	r.receive(ctx, "g", followMessage(t, "math", "What is 2+2?"))
	r.work(ctx)
	eventually(t, func() bool { return len(started) > 0 })
	side := <-started
	eventually(t, func() bool { return loadState(t, r.store).Tasks[side.ID].State == "completed" })
	followWire(t, r, "g", "math", "four", side.ID)
	followWire(t, r, "g", "")
	close(release)
	r.workers.Wait()
	r.generation = "" // connection reset before the first new callback
	r.receive(ctx, "next", first)
	followWire(t, r, "next", "", primary.ID, "build passed")
	followWire(t, r, "next", "")
	for _, id := range []string{"one", "two"} {
		r.work(ctx)
		r.workers.Wait()
		select {
		case q := <-started:
			if q.Text != "run "+id || q.ChatOnly {
				t.Fatalf("order %q", q.Text)
			}
		default:
			t.Fatal("missing queued work")
		}
	}
	if len(started) != 0 || len(loadState(t, r.store).Tasks) != 4 {
		t.Fatal("duplicate execution")
	}
}

func TestFollowOutcomes(t *testing.T) {
	for _, kind := range []string{"approval", "timeout", "failure", "revoke"} {
		t.Run(kind, func(t *testing.T) {
			var r *Runtime
			ctx := t.Context()
			r = followRuntime(t, func(ctx context.Context, q Request) (string, error) {
				switch kind {
				case "approval":
					_, err := r.Approvals(q).Create(ctx, guard.ApprovalRecord{Status: guard.ApprovalPending, ActionHash: "digest", ExpiresAt: time.Now().Add(time.Minute)})
					return "", err
				case "timeout":
					return "", context.DeadlineExceeded
				case "revoke":
					<-ctx.Done()
					return "late", nil
				}
				return "", errors.New("private detail")
			})
			c := followMessage(t, "owner-request", "monitor test")
			r.receive(ctx, "g", c)
			followWire(t, r, "g", c.RequestID, "Working")
			r.work(ctx)
			if kind == "revoke" {
				if err := r.Control(ctx, "unpair", ""); err != nil {
					t.Fatal(err)
				}
			}
			r.workers.Wait()
			switch kind {
			case "approval":
				followWire(t, r, "g", "", "Approval required")
				for id := range loadState(t, r.store).Approvals {
					if err := r.Decide(ctx, id, false, "console"); err != nil {
						t.Fatal(err)
					}
					followWire(t, r, "g", "", "denied")
				}
			case "timeout":
				followWire(t, r, "g", "", "timed out")
			case "failure":
				followWire(t, r, "g", "", "failed")
			}
			followWire(t, r, "g", "")
		})
	}
}

func TestFollowPassiveOneShotAndAdmission(t *testing.T) {
	ctx := t.Context()
	r := followRuntime(t, func(context.Context, Request) (string, error) { return "finished", nil })
	r.config.ProactiveLimit = 0
	first := followMessage(t, "first", "monitor tests")
	for _, kind := range []string{"old", "foreign", "empty", "group"} {
		c := followMessage(t, kind, "monitor")
		switch kind {
		case "old":
			c.Created -= 600
		case "foreign":
			c.From.User = "other"
		case "empty":
			c.Text.Content = "   "
		case "group":
			c.ChatType = "group"
		}
		r.receive(ctx, "g", c)
	}
	followWire(t, r, "g", "")
	r.receive(ctx, "g", first)
	first.MessageID = "another"
	r.receive(ctx, "g", first)
	state := loadState(t, r.store)
	if len(state.Tasks) != 1 {
		t.Fatal("bad admission")
	}
	wire := oneShotWire(t, r, "g")
	for id := range state.Tasks {
		wire("")
		r.receive(ctx, "g", followMessage(t, "conflict", "run job"))
		wire("conflict", "not started")
		r.work(ctx)
		r.workers.Wait()
		wire("first", id, "finished")
		wire("")
	}
}

func TestFollowDeadline(t *testing.T) {
	r := followRuntime(t, nil)
	r.answer = func(context.Context, Request) (string, error) { t.Error("expired work started"); return "", nil }
	c := followMessage(t, "deadline", "monitor test")
	r.receive(t.Context(), "g", c)
	now := time.Now()
	if err := r.store.maintain(t.Context(), "g", now.Add(time.Hour), true); err != nil {
		t.Fatal(err)
	}
	for id, entry := range loadState(t, r.store).Tasks {
		if entry.State != "expired" {
			t.Fatal(entry.State)
		}
		if err := r.store.startTask(t.Context(), id, now, func(task) error { t.Fatal("replayed expired work"); return nil }); err == nil {
			t.Fatal("expired task admitted")
		}
	}
}

func TestFollowReconnectBeforeFirstWrite(t *testing.T) {
	for _, sent := range []bool{true, false} {
		r := followRuntime(t, func(context.Context, Request) (string, error) { return "answer", nil })
		c := followMessage(t, "fast", "hello")
		r.receive(t.Context(), "old", c)
		r.work(t.Context())
		r.workers.Wait()
		if sent {
			followWire(t, r, "old", "fast", "answer")
		}
		r.generation = ""
		r.receive(t.Context(), "new", c)
		if !sent {
			followWire(t, r, "new", "", "answer")
		}
		followWire(t, r, "new", "")
		if len(loadState(t, r.store).Tasks) != 1 {
			t.Fatal("replayed task")
		}
	}
}

func TestFollowSideCapacityAndRevocation(t *testing.T) {
	ctx := t.Context()
	started := make(chan Request, 4)
	var r *Runtime
	r = followRuntime(t, func(ctx context.Context, q Request) (string, error) {
		if q.ChatOnly {
			if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > 900*time.Second {
				t.Error("missing side deadline")
			}
			if err := r.StartAction(ctx, q, func() error { t.Error("side action"); return nil }); err == nil {
				t.Error("side grant")
			}
			if _, err := r.Approvals(q).Create(ctx, guard.ApprovalRecord{ActionHash: "forbidden"}); err == nil {
				t.Error("side approval")
			}
		}
		started <- q
		<-ctx.Done()
		return "revoked", nil
	})
	r.receive(ctx, "g", followMessage(t, "primary", "monitor"))
	r.work(ctx)
	followWire(t, r, "g", "primary", "Working")
	var wg sync.WaitGroup
	for _, id := range []string{"a", "b", "c"} {
		c := followMessage(t, id, "What is "+id+"?")
		wg.Go(func() { r.receive(ctx, "g", c) })
	}
	wg.Wait()
	admitted := map[string]bool{}
	for _, entry := range loadState(t, r.store).Tasks {
		admitted[entry.Request] = true
	}
	if len(admitted) != 3 {
		t.Fatalf("unexpected admissions %v", admitted)
	}
	for _, id := range []string{"a", "b", "c"} {
		if !admitted[id] {
			followWire(t, r, "g", id, "not started")
		}
	}
	r.work(ctx)
	r.work(ctx)
	eventually(t, func() bool { return len(started) == 3 })
	if err := r.Control(ctx, "unpair", ""); err != nil {
		t.Fatal(err)
	}
	r.workers.Wait()
	followWire(t, r, "g", "")
	state := loadState(t, r.store)
	if len(state.Tasks) != 0 || len(state.Deliveries) != 0 {
		t.Fatal("revoked work survived")
	}
}

func TestFollowPassiveOneShotApprovalAndSlowSide(t *testing.T) {
	ctx := t.Context()
	var r *Runtime
	r = followRuntime(t, func(ctx context.Context, q Request) (string, error) {
		if q.ChatOnly {
			return "four", nil
		}
		_, err := r.Approvals(q).Create(ctx, guard.ApprovalRecord{
			Status: guard.ApprovalPending, ActionHash: "digest", ExpiresAt: time.Now().Add(time.Minute),
		})
		return "", err
	})
	r.config.ProactiveLimit = 0
	wire := oneShotWire(t, r, "g")
	r.receive(ctx, "g", followMessage(t, "main", "monitor build"))
	wire("")
	r.work(ctx)
	r.workers.Wait()
	wire("main", "Approval required")
	r.receive(ctx, "g", followMessage(t, "status", "status"))
	wire("status", "approval_wait")
	r.receive(ctx, "g", followMessage(t, "side", "What is 2+2?"))
	if err := r.store.update(ctx, func(s *installationState) error {
		for id, task := range s.Tasks {
			if task.Side {
				task.Created = time.Now().Add(-time.Second)
				s.Tasks[id] = task
			}
		}
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	wire("")
	r.work(ctx)
	r.workers.Wait()
	wire("side", "four")
	for id := range loadState(t, r.store).Approvals {
		if r.Decide(ctx, id, true, "console") == nil || r.Decide(ctx, id, false, "console") != nil {
			t.Fatal("passive approval policy changed")
		}
	}
	wire("")
}

func TestFollowPassiveSocket(t *testing.T) {
	release := make(chan struct{})
	r := followRuntime(t, func(ctx context.Context, q Request) (string, error) {
		if q.ChatOnly {
			return "four", nil
		}
		select {
		case <-release:
			return "build passed", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	r.config.ProactiveLimit = 0
	ctx, ws := streamSocket(t, r)
	push := func(id, text string) {
		pushFrame(t, ws, syntheticText(id, "msg-"+id, text, "owner", time.Now()))
	}
	push("main", "monitor build")
	receipt := expectStream(t, ctx, ws, "main", "Working", `"finish":false`)
	var main string
	for id := range loadState(t, r.store).Tasks {
		main = id
	}
	if main == "" || !strings.Contains(string(receipt.Body), `"id":"`+main+`"`) {
		t.Fatal("missing original stream")
	}
	r.work(ctx)
	push("status", "status")
	expectStream(t, ctx, ws, "status", main, "running", `"finish":true`)
	push("side", "What is 2+2?")
	eventually(t, func() bool { return len(loadState(t, r.store).Tasks) == 2 })
	r.work(ctx)
	expectStream(t, ctx, ws, "side", "four", `"finish":true`)
	ackFrame(t, ws, receipt)
	ackFrame(t, ws, receipt)
	close(release)
	final := expectStream(t, ctx, ws, "main", "build passed", `"finish":true`, `"id":"`+main+`"`)
	ackFrame(t, ws, receipt)
	ackFrame(t, ws, final)
	push("after", "status")
	expectStream(t, ctx, ws, "after", "No active task")
	s := loadState(t, r.store)
	if d := s.Deliveries[main]; d.State != "sent_unverified" || len(d.Attempts) != 1 || d.AcceptedParts != 0 {
		t.Fatalf("ambiguous ACK or duplicate final: %+v", d)
	}
}

func TestFollowDeferredFinal(t *testing.T) {
	for _, outcome := range []string{"ack", "lost", "revoke", "expired"} {
		t.Run(outcome, func(t *testing.T) {
			ctx := t.Context()
			r := followRuntime(t, func(context.Context, Request) (string, error) { return "done", nil })
			r.config.ProactiveLimit = 0
			gate := make(requestGate)
			var frames []frame
			tick := func() {
				r.streamTick(ctx, "g", func(f frame) error {
					return gate.write(f, func(f frame) error { frames = append(frames, f); return nil })
				}, gate.ready)
			}
			r.receive(ctx, "g", followMessage(t, "main", "monitor"))
			tick()
			r.work(ctx)
			r.workers.Wait()
			tick()
			for _, d := range loadState(t, r.store).Deliveries {
				if d.State != "pending" || len(d.Attempts) != 0 {
					t.Fatal("pending progress ACK consumed the final")
				}
			}
			r.receive(ctx, "g", followMessage(t, "other", "status"))
			tick()
			if len(frames) != 2 || frames[1].Headers.RequestID != "other" {
				t.Fatal("pending ACK blocked another callback")
			}
			switch outcome {
			case "revoke":
				if err := r.Control(ctx, "unpair", ""); err != nil {
					t.Fatal(err)
				}
			case "expired":
				if err := r.store.reconcileDeliveries(ctx, "g", time.Now().Add(ackBudget)); err != nil {
					t.Fatal(err)
				}
			case "lost":
				u := gate["main"]
				u.waitUntil = time.Now().Add(-time.Second)
				gate["main"] = u
			}
			if outcome != "lost" {
				gate.consumeAck(streamAck("main", 0))
			}
			tick()
			gate.consumeAck(streamAck("main", 0))
			tick()
			if outcome == "revoke" || outcome == "expired" {
				if len(frames) != 2 {
					t.Fatal("stale final sent")
				}
			} else if len(frames) != 3 || !strings.Contains(string(frames[2].Body), "done") {
				t.Fatal("wrong deferred final count", len(frames))
			}
		})
	}
}

func TestFollowStoppedSideHistory(t *testing.T) {
	ctx := t.Context()
	requests := make(chan Request, 3)
	r := followRuntime(t, func(_ context.Context, q Request) (string, error) {
		requests <- q
		return "done", nil
	})
	r.receive(ctx, "g", followMessage(t, "main", "monitor build"))
	r.receive(ctx, "g", followMessage(t, "side", "What is 2+2?"))
	var side string
	for id, entry := range loadState(t, r.store).Tasks {
		if entry.Side {
			side = id
		}
	}
	if err := r.Control(ctx, "stop", side); err != nil {
		t.Fatal(err)
	}
	// History can outlive the task index. Keep the original turn for audit.
	if err := r.store.update(ctx, func(s *installationState) error {
		delete(s.Tasks, side)
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	r.work(ctx)
	r.workers.Wait()
	r.receive(ctx, "g", followMessage(t, "next", "run next"))
	r.work(ctx)
	r.workers.Wait()
	if len(requests) != 2 {
		t.Fatal("unexpected execution count")
	}
	<-requests
	if q := <-requests; q.ChatOnly || q.Text != "run next" || len(q.History) != 1 || q.History[0].Text != "monitor build" {
		t.Fatalf("wrong privileged history: %+v", q)
	}
}

func TestFollowBusyWithNotices(t *testing.T) {
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	observeFixture(r, "other", time.Now(), true)
	f := noticeWire(t, r, nil)
	ref := noticeContent(t, f, "task failed")
	if err := r.store.settle(t.Context(), r.generation, frame{Headers: f.Headers, Code: new(int)}, time.Now()); err != nil {
		t.Fatal(err)
	}
	r.receive(t.Context(), r.generation, followMessage(t, "monitor", "monitor build"))
	r.receive(t.Context(), r.generation, followMessage(t, "question", "why "+ref+"?"))
	followWire(t, r, r.generation, "question", "Console task failed")
	r.receive(t.Context(), r.generation, followMessage(t, "progress", "status"))
	followWire(t, r, r.generation, "progress", "pending")
	r.receive(t.Context(), r.generation, followMessage(t, "math", "What is 2+2?"))
	state := loadState(t, r.store)
	if len(state.Tasks) != 2 || len(state.Turns) != 2 {
		t.Fatal("notice displaced ordinary chat")
	}
	for _, task := range state.Tasks {
		if task.Request == "math" && !task.Side {
			t.Fatal("ordinary side question lost its route")
		}
	}
}

func TestFollowNoticeReplayPartners(t *testing.T) {
	r, _ := factoryRuntime(t)
	chooseTasks(t, r, true)
	c := followMessage(t, "original", "#N-unknown run command")
	r.receive(t.Context(), r.generation, c)
	followWire(t, r, r.generation, c.RequestID, clarifyNotice)
	r = rebootFactory(t, r)
	other := followMessage(t, "another", "run command")
	other.RequestID = c.RequestID
	r.receive(t.Context(), r.generation, other)
	other.RequestID = "third"
	r.receive(t.Context(), r.generation, other)
	followWire(t, r, r.generation, "")
	if len(loadState(t, r.store).Tasks) != 0 {
		t.Fatal("replayed callback or its partner launched work")
	}
}
