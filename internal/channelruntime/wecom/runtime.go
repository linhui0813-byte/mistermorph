// Package wecom runs text conversations on a WeCom Intelligent Bot long connection.
package wecom

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/quailyquaily/mistermorph/contacts"
	"github.com/quailyquaily/mistermorph/internal/channels"
	"github.com/quailyquaily/mistermorph/internal/chathistory"
)

const (
	StatusConnecting = "connecting"
	StatusOnline     = "online"
	StatusRetrying   = "retrying"
	StatusRejected   = "credentials_rejected"
	StatusReplaced   = "connection_replaced"
	StatusError      = "error"

	initialBackoff = time.Second
	maxBackoff     = 30 * time.Second
	maxTaskTime    = 5 * time.Minute
	maxChatHistory = 16
	maxConcurrent  = 8
	maxReplyBytes  = 16 << 10
)

type Options struct {
	BotID           string
	Secret          string
	AllowedUserIDs  []string
	AllowedGroupIDs []string
	TaskTimeout     time.Duration
	OnStatus        func(string)
}

type inbound struct {
	MsgID    string `json:"msgid"`
	BotID    string `json:"aibotid"`
	ChatID   string `json:"chatid"`
	ChatType string `json:"chattype"`
	Type     string `json:"msgtype"`
	From     struct {
		UserID string `json:"userid"`
	} `json:"from"`
	Text struct {
		Content string `json:"content"`
	} `json:"text"`
}

// normalize accepts only verified message callbacks for this bot. WeCom sends group
// message callbacks to Intelligent Bots when a group member @mentions the bot.
func (o Options) normalize(f frame) (inbound, string, bool) {
	var m inbound
	if f.Command != message || strings.TrimSpace(f.Headers.RequestID) == "" || f.ErrCode != nil || json.Unmarshal(f.Body, &m) != nil {
		return m, "", false
	}
	m.Text.Content = strings.TrimSpace(m.Text.Content)
	user := m.From.UserID
	if m.BotID != o.BotID || strings.TrimSpace(m.MsgID) == "" || m.Type != "text" || m.Text.Content == "" ||
		strings.TrimSpace(user) == "" || user == o.BotID || !slices.Contains(o.AllowedUserIDs, user) {
		return m, "", false
	}
	prefix := channels.WeCom + ":" + o.BotID + ":"
	switch m.ChatType {
	case "single":
		if m.ChatID == "" {
			return m, prefix + "dm:" + user, true
		}
	case "group":
		if strings.TrimSpace(m.ChatID) != "" && slices.Contains(o.AllowedGroupIDs, m.ChatID) {
			return m, prefix + "group:" + m.ChatID, true
		}
	}
	return m, "", false
}

type agentReply func(context.Context, string, chathistory.ChatHistoryItem, []chathistory.ChatHistoryItem) (string, error)

type inbox interface {
	ClaimBusInboxRecord(context.Context, contacts.BusInboxRecord) (bool, error)
}

type runtime struct {
	opts   Options
	logger *slog.Logger
	dial   dialFunc
	inbox  inbox
	reply  agentReply
	pause  func(context.Context, time.Duration) bool

	// Conversation keys belong to the exact bot and an approved user or group.
	history sync.Map
}

func wait(ctx context.Context, duration time.Duration) bool {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (r *runtime) run(ctx context.Context) {
	delay := initialBackoff
	for ctx.Err() == nil {
		r.status(StatusConnecting)
		online, err := r.connect(ctx)
		if ctx.Err() != nil {
			return
		}
		switch {
		case errors.Is(err, errRejected):
			r.status(StatusRejected)
			// Restart with updated credentials through Console Settings.
			<-ctx.Done()
			return
		case errors.Is(err, errReplaced):
			r.status(StatusReplaced)
			// Do not fight another instance for the bot's single active socket.
			<-ctx.Done()
			return
		default:
			r.status(StatusRetrying)
			r.logger.Warn("wecom_connection_retry", "error", err)
		}
		if online {
			delay = initialBackoff
		}
		if !r.pause(ctx, delay) {
			return
		}
		delay = min(delay*2, maxBackoff)
	}
}

func (r *runtime) status(value string) {
	if r.opts.OnStatus != nil {
		r.opts.OnStatus(value)
	}
}

func (r *runtime) connect(ctx context.Context) (bool, error) {
	conn, err := r.dial(ctx)
	if err != nil {
		return false, errDial
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &session{conn: conn, ctx: ctx, pending: make(map[string]chan int)}
	stopClose := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stopClose()

	readResult := make(chan error, 1)
	readerDone := make(chan struct{})
	var workers sync.WaitGroup
	slots := make(chan struct{}, maxConcurrent)
	var queueMu sync.Mutex
	tails := make(map[string]chan struct{})
	subscribeID := uuid.NewString()
	go func() {
		defer close(readerDone)
		readResult <- s.read(subscribeID, func(f frame) {
			if ctx.Err() != nil {
				return
			}
			m, key, ok := r.opts.normalize(f)
			if !ok {
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				r.logger.Warn("wecom_conversation_capacity_reached")
				return
			}
			done := make(chan struct{})
			queueMu.Lock()
			previous := tails[key]
			tails[key] = done
			queueMu.Unlock()
			workers.Go(func() {
				defer func() {
					queueMu.Lock()
					if tails[key] == done {
						delete(tails, key)
					}
					close(done)
					queueMu.Unlock()
					<-slots
				}()
				r.handle(s, f.Headers.RequestID, key, m, previous)
			})
		})
		cancel()
	}()
	defer func() {
		cancel()
		_ = conn.Close()
		<-readerDone // No more workers can be started.
		workers.Wait()
	}()
	// The reader records the close reason before canceling the session. Preserve a
	// server takeover even if the close interrupts a subscription or heartbeat.
	closeReason := func(fallback error) error {
		select {
		case err := <-readResult:
			return err
		default:
			return fallback
		}
	}
	if err := s.request(subscribe, subscribeID, credentials{BotID: r.opts.BotID, Secret: r.opts.Secret}, controlTimeout); err != nil {
		return false, closeReason(err)
	}
	r.status(StatusOnline)
	ticks := time.NewTicker(heartbeat)
	defer ticks.Stop()
	for {
		select {
		case err := <-readResult:
			return true, err
		case <-ctx.Done():
			return true, closeReason(errConnection)
		case <-ticks.C:
			if err := s.ping(); err != nil {
				return true, closeReason(errConnection)
			}
		}
	}
}

func (r *runtime) handle(s *session, requestID, key string, m inbound, previous <-chan struct{}) {
	// An early return must still wait its turn before releasing subsequent messages.
	if previous != nil {
		defer func() {
			select {
			case <-previous:
			case <-s.ctx.Done():
			}
		}()
	}
	taskCtx, cancel := context.WithTimeout(s.ctx, r.opts.TaskTimeout)
	defer cancel()
	claimCtx, stopClaim := context.WithTimeout(s.ctx, time.Second)
	now := time.Now().UTC()
	claimed, err := r.inbox.ClaimBusInboxRecord(claimCtx, contacts.BusInboxRecord{
		Channel: channels.WeCom, PlatformMessageID: r.opts.BotID + ":" + m.MsgID,
		ConversationKey: key, SeenAt: now,
	})
	stopClaim()
	if err != nil {
		if s.ctx.Err() == nil {
			r.logger.Warn("wecom_inbox_unavailable")
		}
		return
	}
	if !claimed {
		return
	}

	// Claim before sending anything. A lost acknowledgement never causes another attempt.
	streamID := uuid.NewString()
	if err := s.reply(requestID, streamID, "Working on it…", false); err != nil {
		r.logger.Warn("wecom_reply_start_failed", "error", err)
		return
	}
	if previous != nil {
		select {
		case <-previous:
		case <-taskCtx.Done():
		}
	}
	if s.ctx.Err() != nil {
		return
	}
	item := chathistory.ChatHistoryItem{
		Channel: channels.WeCom, Kind: chathistory.KindInboundUser, ChatID: key,
		ChatType: m.ChatType, MessageID: m.MsgID, SentAt: now,
		Sender: chathistory.ChatHistorySender{UserID: m.From.UserID, DisplayRef: m.From.UserID},
		Text:   m.Text.Content,
	}
	var history []chathistory.ChatHistoryItem
	text := ""
	err = taskCtx.Err()
	if err == nil {
		loaded, _ := r.history.Load(key)
		history, _ = loaded.([]chathistory.ChatHistoryItem)
		text, err = r.reply(taskCtx, key, item, history)
	}
	if taskCtx.Err() != nil {
		err = taskCtx.Err()
	}
	if s.ctx.Err() != nil {
		return
	}
	answer := err == nil && strings.TrimSpace(text) != ""
	if !answer {
		r.logger.Warn("wecom_agent_reply_failed")
		text = "I couldn't finish this reply. Please send a new message to try again."
	}
	text = limitText(text)
	if err := s.reply(requestID, streamID, text, true); err != nil {
		r.logger.Warn("wecom_reply_finish_failed", "error", err)
		return
	}
	if !answer {
		return
	}
	history = append(history, item, chathistory.ChatHistoryItem{
		Channel: channels.WeCom, Kind: chathistory.KindOutboundAgent, ChatID: key,
		ChatType: m.ChatType, ReplyToMessageID: m.MsgID, SentAt: time.Now().UTC(), Text: text,
	})
	r.history.Store(key, slices.Clone(history[max(0, len(history)-maxChatHistory):]))
}

func limitText(text string) string {
	if len(text) <= maxReplyBytes {
		return text
	}
	const suffix = "\n\n[Reply shortened]"
	end := maxReplyBytes - len(suffix)
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return text[:end] + suffix
}
