package wecom

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// A writer without explicit stream support has exactly one opportunity to
// answer a callback. Count rejected attempts too, even if tick ignores errors.
func oneShotWire(t *testing.T, r *Runtime, generation string) func(string, ...string) {
	t.Helper()
	used := make(map[string]bool)
	return func(want string, parts ...string) {
		t.Helper()
		count := 0
		r.tick(t.Context(), generation, func(f frame) error {
			count++
			id := f.Headers.RequestID
			if used[id] {
				t.Errorf("repeated callback %q", id)
				return errFrame
			}
			used[id] = true
			if id != want || f.Command != respond || !strings.Contains(string(f.Body), `"finish":true`) {
				t.Errorf("unexpected frame %s %s %s", f.Command, id, f.Body)
			}
			for _, part := range parts {
				if !strings.Contains(string(f.Body), part) {
					t.Errorf("missing %q in %s", part, f.Body)
				}
			}
			return nil
		})
		if (want == "" && count != 0) || (want != "" && count != 1) {
			t.Fatalf("got %d writes for %q", count, want)
		}
	}
}

func streamAck(request string, code int) frame {
	f := command("", request, nil)
	f.Code = &code
	return f
}

func TestRequestGate(t *testing.T) {
	g := make(requestGate)
	first, _ := streamReply("callback", "stream", "one", false)
	approval, _ := streamReply("callback", "stream", "decision", false)
	approval.approvalUpdate = true
	final, _ := finishedReply("callback", "stream", "done")
	wrong, _ := finishedReply("callback", "different", "done")
	check := func(f frame, want bool) {
		t.Helper()
		written := false
		err := g.write(f, func(frame) error { written = true; return nil })
		if written != want || (err == nil) != want {
			t.Fatalf("write %q %s = %v, want %v", f.Command, f.Body, err, want)
		}
	}
	for _, cmd := range []string{subscribe, ping, send} {
		check(command(cmd, cmd, nil), true)
		check(command(cmd, cmd, nil), false)
		collision, _ := streamReply(cmd, "stream", "one", false)
		check(collision, false)
	}
	check(first, true)
	check(final, false)
	check(approval, false)
	ack := streamAck("callback", 0)
	ack.Command = send
	g.consumeAck(ack)
	check(final, false)
	g.consumeAck(streamAck("other", 0))
	check(final, false)
	ack.Command = respond
	g.consumeAck(ack)
	g.consumeAck(ack)
	check(wrong, false)
	check(command(send, "callback", nil), false)
	check(command(respond, "callback", map[string]string{"msgtype": "text"}), false)
	check(first, false)
	check(approval, true)
	check(final, false)
	g.consumeAck(streamAck("callback", 0))
	check(approval, false)
	check(final, true)
	if !g.consumeAck(ack) {
		t.Fatal("stream ACK reached final settlement")
	}
	check(final, false)
	check(first, false)

	g = make(requestGate)
	check(final, true)
	if g.consumeAck(ack) {
		t.Fatal("one-shot ACK did not reach final settlement")
	}
	check(first, false)
	check(final, false)

	g = make(requestGate)
	check(first, true)
	g.consumeAck(streamAck("callback", 1))
	g.consumeAck(ack)
	check(final, false)
	g = make(requestGate)
	if err := g.write(first, func(frame) error { return errors.New("uncertain write") }); err == nil {
		t.Fatal("ignored socket failure")
	}
	g.consumeAck(ack)
	check(first, false)
	check(final, false)

	g = make(requestGate)
	check(first, true)
	u := g["callback"]
	if u.waitUntil.IsZero() || time.Until(u.waitUntil) >= ackBudget {
		t.Fatal("progress wait does not reserve time for the final")
	}
	u.waitUntil = time.Now().Add(-time.Second)
	g["callback"] = u
	check(approval, false)
	check(final, true)
	g.consumeAck(ack)
	check(final, false)
}

// Exercise the production connection loop, including ACK routing and the
// per-connection request guard. No network or live credentials are used.
func streamSocket(t *testing.T, r *Runtime) (context.Context, *fakeSocket) {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 8*time.Second)
	ws := &fakeSocket{in: make(chan []byte, 16), out: make(chan frame, 16), done: make(chan struct{})}
	r.generation = ""
	c := connection{bot: r.config.Bot, tick: r.streamTick, acknowledge: func(ctx context.Context, generation string, ack frame) {
		_ = r.store.settle(ctx, generation, ack, time.Now())
	}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		c.serve(ctx, ws, func(connectionStatus) {}, func(generation string, cb callback) {
			r.receive(ctx, generation, cb)
		})
	}()
	t.Cleanup(func() {
		stop()
		<-done
		r.workers.Wait()
	})
	ackFrame(t, ws, takeFrame(t, ctx, ws))
	return ctx, ws
}

func expectStream(t *testing.T, ctx context.Context, ws *fakeSocket, request string, parts ...string) frame {
	t.Helper()
	f := takeFrame(t, ctx, ws)
	if f.Command != respond || f.Headers.RequestID != request {
		t.Fatalf("got %s %q, want reply to %q", f.Command, f.Headers.RequestID, request)
	}
	for _, part := range parts {
		if !strings.Contains(string(f.Body), part) {
			t.Fatalf("missing %q in %s", part, f.Body)
		}
	}
	return f
}
