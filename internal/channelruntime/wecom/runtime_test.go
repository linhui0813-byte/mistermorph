package wecom

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/quailyquaily/mistermorph/contacts"
	"github.com/quailyquaily/mistermorph/internal/chathistory"
)

type mockSocket struct {
	incoming chan []byte
	outgoing chan frame
	done     chan struct{}
	once     sync.Once
}

func newMockSocket() *mockSocket {
	return &mockSocket{incoming: make(chan []byte, 32), outgoing: make(chan frame, 32), done: make(chan struct{})}
}

func (c *mockSocket) ReadMessage() (int, []byte, error) {
	select {
	case data := <-c.incoming:
		return websocket.TextMessage, data, nil
	case <-c.done:
		return 0, nil, io.EOF
	}
}

func (c *mockSocket) WriteJSON(value any) error {
	select {
	case c.outgoing <- value.(frame):
		return nil
	case <-c.done:
		return io.ErrClosedPipe
	}
}

func (*mockSocket) SetWriteDeadline(time.Time) error { return nil }

func (c *mockSocket) Close() error {
	c.once.Do(func() { close(c.done) })
	return nil
}

func receive[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case value := <-ch:
		return value
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for mock WeCom")
		var zero T
		return zero
	}
}

func (c *mockSocket) send(f frame) {
	data, _ := json.Marshal(f)
	c.incoming <- data
}

func (c *mockSocket) acknowledge(f frame, code int) {
	c.send(frame{Headers: f.Headers, ErrCode: &code})
}

func messageCallback(command, requestID, msgID, bot, user, kind, chat, contentType, text string) frame {
	m := inbound{MsgID: msgID, BotID: bot, ChatID: chat, ChatType: kind, Type: contentType}
	m.From.UserID = user
	m.Text.Content = text
	body, _ := json.Marshal(m)
	return frame{Command: command, Headers: header{RequestID: requestID}, Body: body}
}

func botMessage(requestID, msgID, chatType, chatID, text string) frame {
	return messageCallback(message, requestID, msgID, "bot", "alice", chatType, chatID, "text", text)
}

func expectStream(t *testing.T, socket *mockSocket, reqID, content string, final bool) (frame, stream) {
	t.Helper()
	f := receive(t, socket.outgoing)
	if f.Command != respond || f.Headers.RequestID != reqID {
		t.Fatalf("reply command/header = %q/%q, want %q/%q", f.Command, f.Headers.RequestID, respond, reqID)
	}
	var body streamReply
	if err := json.Unmarshal(f.Body, &body); err != nil || body.Type != "stream" ||
		body.Stream.ID == "" || body.Stream.Finish != final || body.Stream.Content != content {
		t.Fatalf("unexpected reply payload: %s", f.Body)
	}
	return f, body.Stream
}

func TestWeComChatReconnectAndRedelivery(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	sockets := make(chan *mockSocket, 3)
	first, second, third := newMockSocket(), newMockSocket(), newMockSocket()
	for _, socket := range []*mockSocket{first, second, third} {
		sockets <- socket
	}
	statuses := make(chan string, 12)
	runs := make(chan string, 12)
	delays := make(chan time.Duration, 3)
	state := t.TempDir()
	r := &runtime{
		opts:   Options{BotID: "bot", Secret: "mock", AllowedUserIDs: []string{"alice", "bot"}, AllowedGroupIDs: []string{"alice"}, TaskTimeout: time.Second, OnStatus: func(s string) { statuses <- s }},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		dial: func(ctx context.Context) (connection, error) {
			select {
			case conn := <-sockets:
				return conn, nil
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		},
		inbox: contacts.NewStoreInStateDir(state, filepath.Join(state, "contacts")),
		pause: func(_ context.Context, delay time.Duration) bool {
			delays <- delay
			return true
		},
		reply: func(_ context.Context, key string, m chathistory.ChatHistoryItem, history []chathistory.ChatHistoryItem) (string, error) {
			parts := []string{key, m.Text}
			for _, item := range history {
				parts = append(parts, item.Text)
			}
			runs <- m.MessageID
			return strings.Join(parts, "|"), nil
		},
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		r.run(ctx)
	}()

	authenticate := func(socket *mockSocket) {
		t.Helper()
		if status := receive(t, statuses); status != StatusConnecting {
			t.Fatalf("status = %s, want connecting", status)
		}
		auth := receive(t, socket.outgoing)
		var body credentials
		if err := json.Unmarshal(auth.Body, &body); err != nil || body.BotID != "bot" || body.Secret != "mock" ||
			auth.Command != subscribe || auth.Headers.RequestID == "" {
			t.Fatal("invalid subscribe request")
		}
		socket.acknowledge(auth, 0)
		if status := receive(t, statuses); status != StatusOnline {
			t.Fatalf("status = %s, want online", status)
		}
	}
	retry := func() {
		t.Helper()
		if status := receive(t, statuses); status != StatusRetrying {
			t.Fatalf("status = %s, want retrying", status)
		}
		if delay := receive(t, delays); delay != initialBackoff {
			t.Fatalf("reconnect delay = %s", delay)
		}
	}
	turn := func(socket *mockSocket, f frame, want string, ackFinal bool) {
		t.Helper()
		socket.send(f)
		start, placeholder := expectStream(t, socket, f.Headers.RequestID, "Working on it…", false)
		socket.acknowledge(start, 0)
		finish, answer := expectStream(t, socket, f.Headers.RequestID, want, true)
		if answer.ID != placeholder.ID {
			t.Fatal("final reply did not replace its placeholder")
		}
		if ackFinal {
			socket.acknowledge(finish, 0)
		}
	}

	first.send(botMessage("pre-auth", "pre-auth", "single", "", "must not run"))
	authenticate(first)
	// The platform delivers an @mention as a group message callback. Ordinary
	// group chatter is absent from the stream, even if its plain text contains '@'.
	for _, f := range []frame{
		messageCallback("other", "ordinary", "ordinary", "bot", "alice", "group", "alice", "text", "email @ example"),
		messageCallback(event, "event", "event", "bot", "alice", "group", "alice", "text", "not a message"),
		messageCallback(message, "self", "self", "bot", "bot", "single", "", "text", "my own message"),
		messageCallback(message, "bot-id", "bot-id", "second-bot", "alice", "single", "", "text", "wrong bot"),
		messageCallback(message, "user-case", "user-case", "bot", "Alice", "single", "", "text", "wrong user"),
		messageCallback(message, "user", "user", "bot", "bob", "group", "alice", "text", "wrong user"),
		botMessage("group", "group", "group", "Alice", "wrong group"),
		messageCallback(message, "media", "media", "bot", "alice", "single", "", "image", "caption"),
		botMessage("empty", "empty", "single", "", "  \n "),
		botMessage("bad-key", "", "single", "", "missing message ID"),
		botMessage("", "bad-req", "single", "", "missing request ID"),
		botMessage("bad-chat", "bad-chat", "unknown", "", "unknown chat type"),
		{Command: message, Headers: header{RequestID: "malformed"}, Body: json.RawMessage(`"invalid shape"`)},
	} {
		first.send(f)
	}
	dm := "wecom:bot:dm:alice"
	group := "wecom:bot:group:alice"
	turn(first, botMessage("dm-request", "dm1", "single", "", "direct"), dm+"|direct", true)
	turn(first, botMessage("group-request", "group1", "group", "alice", "group"), group+"|group", true)
	// The final frame was written but WeCom closes before acknowledging it.
	turn(first, botMessage("lost-request", "lost", "group", "alice", "ambiguous"), group+"|ambiguous|group|"+group+"|group", false)
	_ = first.Close()
	retry()

	authenticate(second)
	second.send(botMessage("new-dm-request", "dm1", "single", "", "direct"))
	second.send(botMessage("new-group-request", "group1", "group", "alice", "group"))
	second.send(botMessage("new-lost-request", "lost", "group", "alice", "ambiguous"))
	turn(second, botMessage("dm2-request", "dm2", "single", "", "direct again"), dm+"|direct again|direct|"+dm+"|direct", true)
	turn(second, botMessage("group2-request", "group2", "group", "alice", "group again"), group+"|group again|group|"+group+"|group", true)
	_ = second.Close()
	retry()

	authenticate(third)
	third.send(frame{Command: event, Body: json.RawMessage(`{"event":{"eventtype":"disconnected_event"}}`)})
	if status := receive(t, statuses); status != StatusReplaced {
		t.Fatalf("status = %s, want replaced", status)
	}
	cancel()
	receive(t, done)
	close(runs)
	var got []string
	for id := range runs {
		got = append(got, id)
	}
	if want := []string{"dm1", "group1", "lost", "dm2", "group2"}; !slices.Equal(got, want) {
		t.Fatalf("agent runs = %v, want %v", got, want)
	}
	for n, c := range []*mockSocket{first, second, third} {
		if len(c.outgoing) != 0 {
			t.Fatalf("socket %d sent extra replies", n+1)
		}
	}
}

func TestWeComDenyByDefault(t *testing.T) {
	dm := botMessage("req", "dm", "single", "", "hello")
	group := botMessage("req", "group", "group", "alice", "hello")
	for _, f := range []frame{dm, group} {
		if _, _, ok := (Options{BotID: "bot"}).normalize(f); ok {
			t.Fatal("empty allowlists accepted a message")
		}
	}
	if _, _, ok := (Options{BotID: "bot", AllowedUserIDs: []string{"alice"}}).normalize(group); ok {
		t.Fatal("an allowed user was able to message from a group with no allowlist")
	}
}

func TestWeComConnectBackoff(t *testing.T) {
	var delays []time.Duration
	r := runtime{
		dial: func(context.Context) (connection, error) { return nil, errors.New("raw network error") },
		pause: func(_ context.Context, d time.Duration) bool {
			delays = append(delays, d)
			return len(delays) < 7
		},
		logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	r.run(t.Context())
	want := []time.Duration{1, 2, 4, 8, 16, 30, 30}
	for i := range want {
		want[i] *= time.Second
	}
	if !slices.Equal(delays, want) {
		t.Fatalf("reconnect delays = %v, want %v", delays, want)
	}
}
