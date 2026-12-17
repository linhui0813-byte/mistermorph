package wecom

import (
	"context"
	"maps"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func replaySeed(t *testing.T, r *Runtime, edit func(*installationState)) {
	t.Helper()
	if err := r.store.update(t.Context(), func(s *installationState) error {
		edit(s)
		return nil
	}, nil); err != nil {
		t.Fatal(err)
	}
}

func replayKeys(s installationState, c callback) [2]string {
	return [2]string{messageReceipt(s.Key, c), fingerprint(s.Key, "direct-callback\x00"+c.RequestID)}
}

func requireDirectPair(t *testing.T, s installationState, c callback) {
	t.Helper()
	for i, key := range replayKeys(s, c) {
		_, temporary := s.Receipts[key]
		if _, permanent := s.DirectReceipts[key]; !permanent || temporary {
			t.Fatalf("key %d: permanent=%v temporary=%v", i, permanent, temporary)
		}
	}
}

// Use a new writer each time. A per-socket gate must not mask a duplicate
// attempt, and a silent task launch is just as much a failure as a reply.
func requireInert(t *testing.T, r *Runtime, c callback) {
	t.Helper()
	before := loadState(t, r.store)
	r.receive(t.Context(), r.generation, c)
	r.workers.Wait()
	oneShotWire(t, r, r.generation)("")
	if !maps.Equal(before.Tasks, loadState(t, r.store).Tasks) || len(r.replies) != 0 || r.quickReply != nil {
		t.Fatal("replay changed tasks or queued a reply")
	}
}

func TestDirectReplay(t *testing.T) {
	for _, mode := range []string{"callback", "message", "reconnect", "restart", "re-pair"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			r := consoleFixture(t)
			first := chatMessage(t, "first", "status")
			r.receive(ctx, r.generation, first)
			oneShotWire(t, r, r.generation)(first.RequestID, "No active task")
			switch mode {
			case "reconnect":
				r.reportConnection(displaced)
				r.reportConnection(connected)
				r.tick(ctx, "new", func(frame) error { t.Fatal("late write"); return nil })
			case "restart":
				r = restartDirect(t, r)
			case "re-pair":
				if err := r.Control(ctx, "unpair", ""); err != nil {
					t.Fatal(err)
				}
				if err := r.store.bind(ctx, candidate{User: first.From.User, Bot: first.Bot}, time.Now()); err != nil {
					t.Fatal(err)
				}
				enableMemory(t, r)
				if err := r.SetConsole(ctx, consoleAccessForTest(t, r, false), true); err != nil {
					t.Fatal(err)
				}
			}
			second := chatMessage(t, "second", "status")
			third := chatMessage(t, "third", "start a job")
			if mode == "message" {
				second.MessageID = first.MessageID
				third.RequestID = second.RequestID
			} else {
				second.RequestID = first.RequestID
				third.MessageID = second.MessageID
				if mode == "restart" {
					second.Text.Content = "start a job"
				}
			}
			requireInert(t, r, second)
			r = restartDirect(t, r)
			requireInert(t, r, third)
			s := loadState(t, r.store)
			for _, c := range []callback{first, second, third} {
				requireDirectPair(t, s, c)
			}
			if len(s.DirectReceipts) != 4 || len(s.Tasks) != 0 {
				t.Fatal("wrong receipt cost or unexpected task")
			}
			fresh := chatMessage(t, "fresh", "status")
			r.receive(ctx, r.generation, fresh)
			oneShotWire(t, r, r.generation)(fresh.RequestID, "No active task")
		})
	}
}

func TestDirectReplayHistory(t *testing.T) {
	for _, mode := range []string{"legacy-message", "legacy-callback", "both", "task", "pause", "temporary"} {
		t.Run(mode, func(t *testing.T) {
			r := consoleFixture(t)
			c := chatMessage(t, "old", "status")
			legacy := time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
			replaySeed(t, r, func(s *installationState) {
				keys := replayKeys(*s, c)
				switch mode {
				case "legacy-message":
					s.Receipts[keys[0]] = legacy
				case "legacy-callback":
					s.Receipts[keys[1]] = legacy
				case "both":
					for _, key := range keys {
						s.Receipts[key] = legacy
					}
				case "temporary":
					s.Receipts[keys[0]] = time.Now().Add(time.Hour)
				case "task":
					s.Tasks["older"] = task{ID: "older", Request: c.RequestID, Generation: "previous", State: "sent_unverified"}
				case "pause":
					// SuspendOwner sets this flag before it can acquire Runtime.mu.
					r.config.Console.Valid = func(string) bool { r.ownerSuspended.Store(true); return true }
				}
			})
			requireInert(t, r, c)
			r.config.Console.Valid = func(string) bool { return true }
			if mode != "temporary" {
				requireDirectPair(t, loadState(t, r.store), c)
			}
			replaySeed(t, r, func(s *installationState) {
				clear(s.Tasks)
				s.pruneReceipts(time.Now().Add(8 * 24 * time.Hour))
			})
			r = restartDirect(t, r)
			requireDirectPair(t, loadState(t, r.store), c)
			c.MessageID += "-retry"
			c.Text.Content = "start a job"
			requireInert(t, r, c)
		})
	}
}

func TestDirectReplayRejected(t *testing.T) {
	r := consoleFixture(t)
	for _, mode := range []string{"message", "callback", "text", "sender", "stale"} {
		c := chatMessage(t, mode, "status")
		switch mode {
		case "message":
			c.MessageID = ""
		case "callback":
			c.RequestID = ""
		case "text":
			c.Text.Content = " "
		case "sender":
			c.From.User = "other"
		case "stale":
			c.Created = time.Now().Add(-time.Hour).Unix()
		}
		requireInert(t, r, c)
	}
	s := loadState(t, r.store)
	if len(s.DirectReceipts)+len(s.Receipts) != 0 {
		t.Fatal("invalid callback consumed receipts")
	}
}

func TestDirectReplayWriteFailure(t *testing.T) {
	for _, text := range []string{"status", "start a job"} {
		t.Run(text, func(t *testing.T) {
			r := consoleFixture(t)
			c := chatMessage(t, "write", text)
			attempted := false
			r.store.save = func(string, installationState) error { attempted = true; return errState }
			r.receive(t.Context(), r.generation, c)
			r.workers.Wait()
			if !attempted || r.owner != nil || len(r.replies) != 0 || r.quickReply != nil {
				t.Fatal("missing write attempt or work escaped failed commit")
			}
			s := loadState(t, newStore(filepath.Dir(r.store.path)))
			if len(s.DirectReceipts)+len(s.Receipts)+len(s.Tasks) != 0 {
				t.Fatal("partial admission")
			}
		})
	}
}

func TestDirectReplayCapacity(t *testing.T) {
	for _, tc := range []struct {
		name  string
		free  int
		known int // index of a migrated receipt, or -1 for a fresh pair
	}{
		{"two", 2, -1}, {"one", 1, -1}, {"full", 0, -1},
		{"known-message", 1, 0}, {"known-callback", 1, 1}, {"full-replay", 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := consoleFixture(t)
			c := chatMessage(t, "capacity", "status")
			replaySeed(t, r, func(s *installationState) {
				s.DirectReceipts = make(map[string]time.Time)
				now := time.Now().UTC()
				if tc.known >= 0 {
					s.Receipts[replayKeys(*s, c)[tc.known]] = time.Date(9999, 12, 31, 0, 0, 0, 0, time.UTC)
				}
				for i := 0; i < maxDirectReceipts-tc.free-len(s.Receipts); i++ {
					s.DirectReceipts[strconv.Itoa(i)] = now
				}
			})
			before := loadState(t, r.store)
			if tc.free == 2 {
				r.receive(t.Context(), r.generation, c)
				oneShotWire(t, r, r.generation)(c.RequestID, "No active task")
			} else {
				requireInert(t, r, c)
			}
			after := loadState(t, r.store)
			if tc.free == 0 || (tc.free == 1 && tc.known < 0) {
				if !maps.Equal(before.DirectReceipts, after.DirectReceipts) || !maps.Equal(before.Receipts, after.Receipts) || before.Revision != after.Revision {
					t.Fatal("overflow committed partial admission or migration")
				}
				return
			}
			requireDirectPair(t, after, c)
			if len(after.DirectReceipts) != maxDirectReceipts {
				t.Fatal("wrong quota charge")
			}
			for id, at := range before.DirectReceipts {
				if after.DirectReceipts[id] != at {
					t.Fatal("prior receipt evicted or overwritten")
				}
			}
		})
	}
}

func TestDirectReplayBudgets(t *testing.T) {
	fill := func(s *installationState) {
		for i := 0; i < maxChatReceipts; i++ {
			s.Receipts[strconv.Itoa(i)] = time.Now().Add(time.Hour)
		}
	}
	r := consoleFixture(t)
	replaySeed(t, r, fill)
	c := chatMessage(t, "independent", "status")
	r.receive(t.Context(), r.generation, c)
	oneShotWire(t, r, r.generation)(c.RequestID, "No active task")
	s := loadState(t, r.store)
	requireDirectPair(t, s, c)
	if len(s.Receipts) != maxChatReceipts {
		t.Fatal("direct admission changed confirmed quota")
	}
	confirmed := chatRuntime(t)
	replaySeed(t, confirmed, fill)
	requireInert(t, confirmed, c)
	if confirmed.chat != nil || len(loadState(t, confirmed.store).Receipts) != maxChatReceipts {
		t.Fatal("confirmed quota bypassed")
	}
}

func TestDirectReplayBusy(t *testing.T) {
	r := consoleFixture(t)
	ctx := t.Context()
	started, release := make(chan struct{}), make(chan struct{})
	r.config.Console.Run = func(ctx context.Context, ch *Runtime, q Request) (string, error) {
		if err := ch.StartConsole(ctx, q, func(string) error { return nil }); err != nil {
			return "", err
		}
		if err := ch.CheckConsole(ctx, q, false); err != nil {
			return "", err
		}
		close(started)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-release:
			return "finished", nil
		}
	}
	r.config.Console.Chat = func(context.Context, string) (string, error) { return "four", nil }
	main := chatMessage(t, "main", "monitor build")
	r.receive(ctx, r.generation, main)
	select {
	case <-started:
	case <-time.After(ackBudget):
		t.Fatal("monitor never started")
	}
	wire := oneShotWire(t, r, r.generation)
	busy := chatMessage(t, "busy", "run another job")
	side := chatMessage(t, "side", "What is 2+2?")
	r.receive(ctx, r.generation, busy)
	wire(busy.RequestID, "not started")
	r.receive(ctx, r.generation, side)
	eventually(t, func() bool {
		r.mu.Lock()
		defer r.mu.Unlock()
		p := r.replies[side.RequestID]
		return p != nil && p.content != ""
	})
	wire(side.RequestID, "four")
	for _, c := range []callback{busy, side} {
		c.MessageID += "-duplicate"
		r.receive(ctx, r.generation, c)
		r.mu.Lock()
		pending := len(r.replies)
		r.mu.Unlock()
		if pending != 0 {
			t.Error("replay scheduled another side reply")
		}
	}
	close(release)
	r.workers.Wait()
	wire(main.RequestID, "finished")
	wire("")
	replaySeed(t, r, func(s *installationState) { clear(s.Tasks) })
	r = restartDirect(t, r)
	r.config.Console.Run = func(context.Context, *Runtime, Request) (string, error) {
		t.Error("replayed task")
		return "", errScope
	}
	for _, c := range []callback{main, busy, side} {
		c.MessageID += "-retry"
		requireInert(t, r, c)
		requireDirectPair(t, loadState(t, r.store), c)
	}
}
