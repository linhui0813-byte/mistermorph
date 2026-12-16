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

func TestFollowPassiveStreamAndAdmission(t *testing.T) {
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
	for id := range state.Tasks {
		followWire(t, r, "g", "first", id, `"finish":false`)
		r.receive(ctx, "g", followMessage(t, "conflict", "run job"))
		followWire(t, r, "g", "conflict", "not started")
		r.work(ctx)
		r.workers.Wait()
		followWire(t, r, "g", "first", id, `"finish":true`, "finished")
		followWire(t, r, "g", "")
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
