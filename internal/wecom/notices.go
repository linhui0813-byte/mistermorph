package wecom

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync/atomic"
	"time"
)

type FactoryAccess struct {
	Enabled  bool   `json:"enabled"`
	Revision string `json:"revision"`
	Reason   string `json:"reason"`
}

type noticeRuntime struct {
	boardRuntime
	noticesPaused        atomic.Bool
	factory, completions noticeWorker
	inbox                atomic.Pointer[completionInbox]
	answers              []noticeAnswer
}

// Except for inbox publication and its buffered handoff, Runtime.mu protects
// all volatile work. The sealed record is authoritative across connections.
type noticeWorker struct {
	nonce, problem string
	due            time.Time
	pending        *preparedNotice
}

type preparedNotice struct {
	grant, generation string
	cursor, next      factoryCheckpoint
	facts             noticeFacts
	expires           time.Time
}

// PauseNotices fences a replaced policy immediately, even during a pending
// store write. Only a newly configured runtime may deliver again.
func (r *Runtime) PauseNotices() { r.noticesPaused.Store(true) }

func (r *Runtime) resetNotices() {
	r.factory, r.completions = noticeWorker{}, noticeWorker{}
	r.resetBoards()
	r.answers = nil
	r.setInbox(nil)
}

func (r *Runtime) transportPrerequisite(s *installationState) string {
	b := s.Binding
	if !r.config.Enabled || !s.Enabled || b == nil || b.Bot != r.config.Bot ||
		!identifier(b.User) || b.User == b.Bot || r.noticeStopped() || !r.noticeAuthorized(s) || r.config.FactoryCheck == nil {
		return "authorization"
	}
	if r.config.FactoryLimit < 256 || r.config.FactoryLimit > passiveLimit {
		return "transport"
	}
	if r.status != connected || r.generation == "" {
		return "disconnected"
	}
	return "ready"
}

func (r *Runtime) noticeAccess(s *installationState, source noticeSource, w *noticeWorker) *FactoryAccess {
	b := s.Binding
	if b == nil {
		return nil
	}
	if w.nonce == "" {
		w.nonce = randomToken()
	}
	a := &FactoryAccess{Reason: r.noticePrerequisite(s)}
	id := ""
	if source == factorySourceID && r.config.BoardReader != nil {
		a.Reason = "legacy"
	}
	if g := b.grant(source); g != nil {
		id, a.Enabled = g.ID, true
		switch {
		case g.Rejected:
			a.Reason = "rejected"
		case g.Request != "":
			a.Reason = "uncertain"
			if age := time.Since(g.Started); r.status == connected && g.Generation == r.generation && age >= 0 && age < ackBudget {
				a.Reason = "awaiting"
			}
		case a.Reason == "ready" && w.problem != "":
			a.Reason = w.problem
		case a.Reason == "ready" && (g.InFlight != nil || g.Sending.ID != ""):
			a.Reason = "retrying"
		case a.Reason == "ready" && g.Tasks != nil && (g.Tasks.Overflow || len(g.Tasks.Pending) >= maxCompletions || len(g.Tasks.Seen) >= maxCompletionIDs):
			a.Reason = "full"
		case a.Reason == "ready" && g.Accepted:
			a.Reason = "accepted"
		}
	} else if a.Reason == "ready" && w.problem == "source" {
		a.Reason = "source"
	}
	a.Revision = fingerprint(s.Key, strings.Join([]string{"notice-choice:v2", string(source), s.noticeScope(), r.generation, w.nonce, id}, "\x00"))
	return a
}

func (r *Runtime) validChoice(s *installationState, source noticeSource, w *noticeWorker, revision string, enable bool) bool {
	a := r.noticeAccess(s, source, w)
	return a != nil && a.Enabled != enable && revision != "" && hmac.Equal([]byte(a.Revision), []byte(revision)) && (!enable || r.noticePrerequisite(s) == "ready")
}

func (r *Runtime) SetTaskAlerts(ctx context.Context, revision string, enable bool) error {
	return r.setNoticeGrant(ctx, taskSourceID, &r.completions, revision, enable, factoryCheckpoint{})
}

func (r *Runtime) setNoticeGrant(ctx context.Context, source noticeSource, w *noticeWorker, revision string, enable bool, high factoryCheckpoint) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var grant *noticeGrant
	err := r.store.update(ctx, func(s *installationState) error {
		if !r.validChoice(s, source, w, revision, enable) {
			return errScope
		}
		if enable {
			grant = &noticeGrant{ID: randomToken(), Cursor: high}
			if source == taskSourceID {
				grant.Tasks = &completionQueue{Since: time.Now().UTC(), Seen: make(map[string]bool)}
			}
		}
		switch source {
		case factorySourceID:
			s.Binding.factory = grant
		case taskSourceID:
			s.Binding.completions = grant
		default:
			return errScope
		}
		return nil
	}, nil)
	if err == nil {
		*w = noticeWorker{}
		if source == taskSourceID {
			r.setInbox(grant)
		}
		slog.Info("wecom_"+string(source)+"_consent", "enabled", enable, "actor", "console:owner")
	}
	return err
}

func factsFor(grant, key, summary string) noticeFacts {
	hash := sha256.Sum256([]byte(grant + "\x00" + key))
	return noticeFacts{Ref: fmt.Sprintf("#N-%X", hash[:6]), Summary: summary}
}

func (f noticeFacts) message() string {
	return f.Summary + "\n" + f.Ref + " · Reply with this reference and a question."
}

func (r *Runtime) checkNotice(ctx context.Context, text string) bool {
	return r.bridgeAvailable() && r.config.Console.Valid(text) && len(text) <= min(1024, r.config.FactoryLimit) && r.config.FactoryCheck != nil && r.config.FactoryCheck(ctx, text) && ctx.Err() == nil
}

func (r *Runtime) writeNotices(ctx context.Context, generation string, write func(frame) error) {
	r.writeProbe(ctx, generation, write)
	r.writeBoard(ctx, generation, write)
	if r.factory.pending != nil && r.config.BoardReader == nil {
		p := r.factory.pending
		r.factory.pending = nil
		r.writeNotice(ctx, generation, factorySourceID, &r.factory, p, write)
	}
	if r.store.completionReady.Load() && r.inbox.Load() != nil && !time.Now().Before(r.completions.due) {
		r.writeNotice(ctx, generation, taskSourceID, &r.completions, nil, write)
	}
}

// The sole socket writer selects a sealed event and persists the exact
// attempt before I/O. Factory prepares outside the lock. Task events are
// already in the queue and have only two possible renderings.
func (r *Runtime) writeNotice(ctx context.Context, generation string, source noticeSource, w *noticeWorker, p *preparedNotice, write func(frame) error) {
	if generation == "" || generation != r.generation {
		return
	}
	var out frame
	err := r.store.update(ctx, func(s *installationState) error {
		g := s.Binding.grant(source)
		if g == nil || g.Request != "" || r.noticePrerequisite(s) != "ready" {
			return errScope
		}
		if source == taskSourceID {
			if box := r.inbox.Load(); box == nil || g.ID != box.grant || len(g.Tasks.Pending) == 0 {
				return errNoChange
			}
			head := g.Tasks.Pending[0]
			p = &preparedNotice{facts: factsFor(g.ID, head.Key, head.summary()), expires: time.Now().Add(ackBudget)}
		} else if g.Board != nil {
			if r.config.BoardReader == nil || len(g.Board.Pending) == 0 {
				return errScope
			}
			head := g.Board.Pending[0]
			p = &preparedNotice{facts: factsFor(g.ID, head.ID, head.Text), expires: time.Now().Add(ackBudget)}
		} else if p == nil || p.generation != generation || p.grant != g.ID || p.cursor != g.Cursor ||
			(g.Sending.ID != "" && p.next != g.Sending) {
			return errScope
		}
		if g.InFlight != nil && *g.InFlight != p.facts {
			return errScope
		}
		content := p.facts.message()
		if !time.Now().Before(p.expires) || !r.checkNotice(ctx, content) {
			w.due = time.Now().Add(3 * time.Second)
			w.problem = "authorization"
			return errScope
		}
		if g.Board == nil || w.problem != "source" {
			w.problem = ""
		}
		g.Request, g.Generation, g.Started, g.Sending = randomToken(), generation, time.Now().UTC(), p.next
		g.InFlight = &p.facts
		out = command(send, g.Request, map[string]any{"chat_type": 1, "chatid": s.Binding.User, "msgtype": "markdown", "markdown": map[string]string{"content": content}})
		return nil
	}, func() error {
		if ctx.Err() != nil || !time.Now().Before(p.expires) || r.noticeStopped() {
			return errNotWritten
		}
		slog.Info("wecom_"+string(source)+"_write", "recipient", "paired_owner")
		return write(out)
	})
	if !errors.Is(err, errNotWritten) || out.Headers.RequestID == "" {
		return
	}
	retry, cancel := context.WithTimeout(context.WithoutCancel(ctx), ackBudget)
	defer cancel()
	_ = r.store.update(retry, func(s *installationState) error {
		g := s.Binding.grant(source)
		if g == nil || g.Request != out.Headers.RequestID || g.Generation != generation || g.Rejected {
			return errScope
		}
		g.Request, g.Generation, g.Started = "", "", time.Time{}
		return nil
	}, nil)
	w.due = time.Now().Add(3 * time.Second)
}

func (g *noticeGrant) settle(source noticeSource, generation string, f frame, now time.Time) error {
	if g.Generation != generation || g.Rejected || (f.Command != "" && f.Command != send) {
		return errFrame
	}
	if *f.Code != 0 {
		g.Rejected = true
		slog.Warn("wecom_" + string(source) + "_rejected")
		return nil
	}
	if source == taskSourceID {
		if len(g.Tasks.Pending) == 0 || g.InFlight == nil {
			return errFrame
		}
		g.Tasks.Pending = g.Tasks.Pending[1:]
	} else if g.Board != nil {
		if len(g.Board.Pending) == 0 || g.InFlight == nil {
			return errFrame
		}
		g.Board.Pending = g.Board.Pending[1:]
	} else {
		g.Cursor = g.Sending
	}
	if g.InFlight != nil {
		facts := *g.InFlight
		facts.Expires = now.UTC().Add(summaryLifetime)
		g.Recent = append(g.Recent, facts)
		if len(g.Recent) > maxSummaries {
			g.Recent = g.Recent[1:]
		}
	}
	g.Accepted, g.Request, g.Generation, g.Started, g.Sending, g.InFlight = true, "", "", time.Time{}, factoryCheckpoint{}, nil
	slog.Info("wecom_" + string(source) + "_accepted")
	return nil
}
