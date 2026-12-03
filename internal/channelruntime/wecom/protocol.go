package wecom

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	endpoint       = "wss://openws.work.weixin.qq.com"
	subscribe      = "aibot_subscribe"
	message        = "aibot_msg_callback"
	event          = "aibot_event_callback"
	respond        = "aibot_respond_msg"
	heartbeat      = 30 * time.Second
	controlTimeout = 10 * time.Second
	replyTimeout   = 4 * time.Second
)

var (
	errDial       = errors.New("could not connect to WeCom")
	errConnection = errors.New("WeCom connection lost")
	errWrite      = errors.New("could not send WeCom frame")
	errAck        = errors.New("WeCom did not acknowledge the request")
	errRejected   = errors.New("WeCom rejected the request")
	errReplaced   = errors.New("another connection took over this WeCom bot")
)

type header struct {
	RequestID string `json:"req_id"`
}

type frame struct {
	Command string          `json:"cmd,omitempty"`
	Headers header          `json:"headers"`
	Body    json.RawMessage `json:"body,omitempty"`
	ErrCode *int            `json:"errcode,omitempty"`
}

type credentials struct {
	BotID  string `json:"bot_id"`
	Secret string `json:"secret"`
}

type stream struct {
	ID      string `json:"id"`
	Finish  bool   `json:"finish"`
	Content string `json:"content"`
}

type streamReply struct {
	Type   string `json:"msgtype"`
	Stream stream `json:"stream"`
}

type connection interface {
	ReadMessage() (int, []byte, error)
	WriteJSON(any) error
	SetWriteDeadline(time.Time) error
	Close() error
}

type dialFunc func(context.Context) (connection, error)

func dialWeCom(ctx context.Context) (connection, error) {
	dialer := websocket.Dialer{Proxy: http.ProxyFromEnvironment, HandshakeTimeout: controlTimeout}
	conn, response, err := dialer.DialContext(ctx, endpoint, nil)
	if err != nil {
		if response != nil {
			_ = response.Body.Close()
		}
		return nil, errDial
	}
	conn.SetReadLimit(256 << 10)
	return conn, nil
}

type session struct {
	conn    connection
	ctx     context.Context
	writeMu sync.Mutex
	mu      sync.Mutex
	pending map[string]chan int
}

func (s *session) request(command, id string, body any, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(s.ctx, timeout)
	defer cancel()
	var raw json.RawMessage
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return errWrite
		}
		raw = encoded
	}
	ack := make(chan int, 1)
	s.mu.Lock()
	if _, exists := s.pending[id]; exists {
		s.mu.Unlock()
		return errWrite
	}
	s.pending[id] = ack
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
	}()
	if err := s.write(ctx, frame{Command: command, Headers: header{RequestID: id}, Body: raw}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return errAck
	case code := <-ack:
		if code != 0 {
			return errRejected
		}
		return nil
	}
}

func (s *session) write(ctx context.Context, f frame) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if ctx.Err() != nil {
		return errWrite
	}
	deadline, _ := ctx.Deadline()
	if s.conn.SetWriteDeadline(deadline) != nil || s.conn.WriteJSON(f) != nil {
		// A write failure can leave a partial frame. Close the socket and never retry it.
		_ = s.conn.Close()
		return errWrite
	}
	return nil
}

func (s *session) acknowledge(f frame) {
	if f.ErrCode == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if ack := s.pending[f.Headers.RequestID]; ack != nil {
		select {
		case ack <- *f.ErrCode:
		default:
		}
	}
}

func (s *session) reply(id, streamID, text string, finish bool) error {
	err := s.request(respond, id, streamReply{
		Type: "stream", Stream: stream{ID: streamID, Finish: finish, Content: text},
	}, replyTimeout)
	if errors.Is(err, errAck) {
		// The server might have accepted the frame. Invalidate this session and its reply handles.
		_ = s.conn.Close()
	}
	return err
}

func (s *session) read(subscribeID string, callback func(frame)) error {
	authenticated := false
	for {
		kind, data, err := s.conn.ReadMessage()
		if err != nil {
			return errConnection
		}
		var f frame
		if kind != websocket.TextMessage || json.Unmarshal(data, &f) != nil {
			continue
		}
		switch f.Command {
		case message:
			if authenticated {
				callback(f)
			}
		case event:
			var body struct {
				Event struct {
					Type string `json:"eventtype"`
				} `json:"event"`
			}
			if json.Unmarshal(f.Body, &body) == nil && body.Event.Type == "disconnected_event" {
				return errReplaced
			}
		default:
			if f.Headers.RequestID == subscribeID && f.ErrCode != nil && *f.ErrCode == 0 {
				authenticated = true
			}
			s.acknowledge(f)
		}
	}
}

func (s *session) ping() error {
	return s.request("ping", uuid.NewString(), nil, controlTimeout)
}
