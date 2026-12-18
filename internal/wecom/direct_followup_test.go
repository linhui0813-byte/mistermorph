package wecom

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestDirectFollow(t *testing.T) {
	for _, mode := range []string{"one-shot", "success", "timeout", "failure", "revoke", "disconnect"} {
		t.Run(mode, func(t *testing.T) {
			r := consoleFixture(t)
			ctx := t.Context()
			release := make(chan struct{})
			started := make(chan Request, 2)
			r.config.Console.Run = func(ctx context.Context, r *Runtime, q Request) (string, error) {
				if err := r.StartConsole(ctx, q, func(topic string) error { return nil }); err != nil {
					return "", err
				}
				if err := r.CheckConsole(ctx, q, false); err != nil {
					return "", err
				}
				started <- q
				select {
				case <-ctx.Done():
					return "", ctx.Err()
				case <-release:
				}
				switch mode {
				case "timeout":
					return "", context.DeadlineExceeded
				case "failure":
					return "", errors.New("sensitive detail")
				}
				return "monitor finished", nil
			}
			sideRelease := make(chan struct{})
			r.config.Console.Chat = func(ctx context.Context, text string) (string, error) {
				if text != "What is 2+2?" {
					t.Error("wrong side text")
				}
				select {
				case <-sideRelease:
					return "four", nil
				case <-ctx.Done():
					return "", ctx.Err()
				}
			}
			plain := mode == "one-shot"
			single := oneShotWire(t, r, "session")
			gate := make(requestGate)
			wire := func(request string, parts ...string) {
				t.Helper()
				if plain {
					if request != "" {
						request = "req-" + request
					}
					single(request, parts...)
					return
				}
				count := 0
				put := func(f frame) error {
					count++
					if f.Command != respond || f.Headers.RequestID != "req-"+request {
						t.Errorf("wrong destination %q", f.Headers.RequestID)
					}
					for _, part := range parts {
						if !strings.Contains(string(f.Body), part) {
							t.Errorf("missing %q in %s", part, f.Body)
						}
					}
					return nil
				}
				r.streamTick(ctx, "session", func(f frame) error { return gate.write(f, put) }, gate.ready)
				if request == "" && count != 0 || request != "" && count != 1 {
					t.Fatalf("unexpected writes %d for %q", count, request)
				}
			}
			main := chatMessage(t, "main", "monitor build")
			r.receive(ctx, "session", main)
			eventually(t, func() bool { return len(started) > 0 })
			q := <-started
			if plain {
				wire("")
			} else {
				wire("main", q.ID, `"finish":false`, "Working")
			}
			r.receive(ctx, "session", main)
			r.receive(ctx, "session", chatMessage(t, "status", "any updates?"))
			wire("status", "running", q.ID)
			side := chatMessage(t, "math", "What is 2+2?")
			r.receive(ctx, "session", side)
			r.mu.Lock()
			r.replies[side.RequestID].created = time.Now().Add(-time.Second)
			r.mu.Unlock()
			if plain {
				wire("")
			} else {
				wire("math", "Working", `"finish":false`)
			}
			close(sideRelease)
			eventually(t, func() bool {
				r.mu.Lock()
				defer r.mu.Unlock()
				p := r.replies[side.RequestID]
				return p != nil && p.content != ""
			})
			if !plain {
				wire("") // A deferred side final must remain available.
				gate.consumeAck(streamAck(side.RequestID, 0))
			}
			wire("math", "four", `"finish":true`)
			side.MessageID += "changed"
			r.receive(ctx, "session", side)
			wire("")
			r.receive(ctx, "session", chatMessage(t, "conflict", "run another job"))
			wire("conflict", "not started")
			r.ConsoleDecision(ctx, q, true)
			wire("") // Still waiting for the receipt ACK.
			r.receive(ctx, "session", chatMessage(t, "decision", "status"))
			wire("decision", q.ID, "Waiting for approval")
			if !plain {
				gate.consumeAck(streamAck(main.RequestID, 0))
				wire("main", q.ID, "Approval required", `"finish":false`)
			}
			r.ConsoleDecision(ctx, q, true)
			wire("")
			if mode == "disconnect" {
				r.reportConnection(displaced)
			}
			close(release)
			r.workers.Wait()
			if !plain && mode != "disconnect" {
				wire("")
				if r.quickReply == nil {
					t.Fatal("lost final while waiting for approval notice ACK")
				}
			}
			if mode == "revoke" {
				if err := r.SetConsole(ctx, consoleAccessForTest(t, r, true), false); err != nil {
					t.Fatal(err)
				}
			}
			gate.consumeAck(streamAck(main.RequestID, 0))
			switch mode {
			case "one-shot", "success":
				wire("main", q.ID, "monitor finished", `"finish":true`)
			case "timeout":
				wire("main", q.ID, "timed out")
			case "failure":
				wire("main", q.ID, "failed")
			case "disconnect":
				r.reportConnection(connected)
				r.receive(ctx, "new", main)
				r.workers.Wait()
			}
			wire("")
			if len(started) != 0 || len(loadState(t, r.store).Tasks) != 1 {
				t.Fatal("replay or side action")
			}
		})
	}
}

func TestDirectFollowSocket(t *testing.T) {
	r := consoleFixture(t)
	started := make(chan Request, 1)
	release := make(chan struct{})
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
			return "finished", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	r.config.Console.Chat = func(context.Context, string) (string, error) { return "four", nil }
	ctx, ws := streamSocket(t, r)
	pushFrame(t, ws, undated("main", "monitor build"))
	receipt := expectStream(t, ctx, ws, "req-main", "Working", `"finish":false`)
	var q Request
	select {
	case q = <-started:
	case <-ctx.Done():
		t.Fatal("missing owner run")
	}
	stream := `"id":"` + q.ID + `"`
	if !strings.Contains(string(receipt.Body), stream) {
		t.Fatal("wrong receipt stream")
	}
	r.ConsoleDecision(ctx, q, true)
	pushFrame(t, ws, undated("status", "status"))
	expectStream(t, ctx, ws, "req-status", q.ID, "Waiting for approval", `"finish":true`)
	pushFrame(t, ws, undated("side", "What is 2+2?"))
	expectStream(t, ctx, ws, "req-side", "four", `"finish":true`)
	ackFrame(t, ws, receipt)
	notice := expectStream(t, ctx, ws, "req-main", stream, "Approval required", `"finish":false`)
	r.ConsoleDecision(ctx, q, false)
	close(release)
	r.workers.Wait()
	pushFrame(t, ws, undated("other", "status"))
	expectStream(t, ctx, ws, "req-other", q.ID, "reply_pending")
	ackFrame(t, ws, notice)
	final := expectStream(t, ctx, ws, "req-main", stream, "finished", `"finish":true`)
	ackFrame(t, ws, receipt)
	ackFrame(t, ws, final)
	pushFrame(t, ws, undated("after", "status"))
	expectStream(t, ctx, ws, "req-after", "No active task")
	if s := loadState(t, r.store); s.Tasks[q.ID].State != "sent_unverified" || len(s.Deliveries) != 0 || len(s.Turns) != 0 {
		t.Fatal("unexpected direct delivery or history")
	}
}
