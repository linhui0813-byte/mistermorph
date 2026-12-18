package wecom

import (
	"context"
	"strings"
	"time"
)

// Only the socket owner writes. Side requests never carry an owner grant,
// a Console topic, a transcript or a tool registry. Protected by Runtime.mu.
type directReply struct {
	consent                              *consoleConsent
	scope                                authorization
	generation, request, stream, content string
	created                              time.Time
	cancel                               context.CancelFunc
	acknowledged                         bool
}

func (r *Runtime) dropReplies() {
	for _, p := range r.replies {
		if p.cancel != nil {
			p.cancel()
		}
	}
	r.replies = nil
}

func (r *Runtime) directCurrent(s *installationState, p *directReply) bool {
	return !r.blocked && !r.OwnerSuspended() && r.status == connected && r.generation == p.generation &&
		r.console == p.consent && p.consent.matches(s) && s.authorized(p.scope) && time.Since(p.created) < MaxPrivateInference+PrivateReplyGrace && time.Now().UTC().Before(p.created.UTC().Add(MaxPrivateInference+PrivateReplyGrace))
}

func (r *Runtime) startReply(ctx context.Context, p *directReply, text string) {
	if r.replies == nil {
		r.replies = make(map[string]*directReply)
	}
	r.replies[p.request] = p
	if p.content != "" {
		return
	}
	n := 0
	for _, other := range r.replies {
		if other.cancel != nil {
			n++
		}
	}
	if n >= 2 || r.config.Console.Chat == nil || !chatQuestion(text) || monitorRequest(text) {
		p.content = "Busy. This request was not started or queued."
		return
	}
	child, cancel := context.WithDeadline(ctx, p.created.Add(MaxPrivateInference))
	p.cancel = cancel
	r.workers.Add(1)
	go func() {
		defer r.workers.Done()
		defer cancel()
		r.mu.Lock()
		err := r.store.view(child, func(s *installationState) error {
			if r.replies[p.request] != p || !r.directCurrent(s, p) {
				return errScope
			}
			return nil
		})
		r.mu.Unlock()
		var answer string
		if err == nil {
			answer, err = r.config.Console.Chat(child, text)
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.replies[p.request] != p {
			return
		}
		if child.Err() == context.DeadlineExceeded {
			answer = "Question timed out."
		} else if err != nil || strings.TrimSpace(answer) == "" || len(answer) > passiveLimit {
			answer = "Could not answer that question."
		}
		p.content = answer
	}()
}

// Called only for the exact task observed by the Console bridge.
func (r *Runtime) ConsoleDecision(ctx context.Context, q Request, waiting bool) {
	_ = r.checkOwnerRun(ctx, q, func() error {
		if q.console && r.owner.consoleRunning && r.owner.console == r.console {
			r.owner.waiting = waiting
		}
		return nil
	})
}

func (r *Runtime) writeDirect(ctx context.Context, generation string, write func(frame) error, ready streamReady) {
	if r.console == nil || generation == "" || r.status != connected {
		return
	}
	// Prefer completed side answers. Each tick rechecks the original consent
	// and scope, even when an earlier tick was waiting for a progress ACK.
	for _, done := range []bool{true, false} {
		for key, p := range r.replies {
			if (p.content != "") != done || (!done && (ready == nil || p.acknowledged || time.Since(p.created) < 400*time.Millisecond)) {
				continue
			}
			if ready != nil && !ready(p.request, done) {
				continue
			}
			content := p.content
			if done {
				delete(r.replies, key)
			} else {
				p.acknowledged = true
				content = "Working on it."
			}
			body, err := streamReply(p.request, p.stream, content, done)
			if err != nil {
				continue
			}
			_ = r.store.access(ctx, func(s *installationState) error {
				if generation != p.generation || !r.directCurrent(s, p) {
					return errScope
				}
				return nil
			}, func() error {
				if r.OwnerSuspended() {
					return errScope
				}
				return write(body)
			}, false)
			break
		}
	}
	if ready == nil {
		return
	}
	var f frame
	_ = r.store.access(ctx, func(s *installationState) error {
		g := r.owner
		if g == nil || g.console != r.console || !g.console.matches(s) || g.generation != generation || g.memory != s.Binding.memoryConsent {
			return errScope
		}
		t := s.Tasks[g.id]
		if t.State != "running" || !r.ownerLive(t) || !s.authorized(t.Scope) || !ready(t.Request, false) {
			return errScope
		}
		approval := g.waiting && !g.reported
		var content string
		switch {
		case approval:
			content = "Approval required. Review in Console."
		case !g.acknowledged && (g.monitor || time.Since(t.Created) >= 400*time.Millisecond):
			content = "Working on it."
		default:
			return errNoChange
		}
		var err error
		f, err = streamReply(t.Request, t.ID, taskLabel(t.ID)+content, false)
		if err != nil {
			return err
		}
		f.approvalUpdate = approval
		g.reported = g.reported || approval
		g.acknowledged = true
		return nil
	}, func() error {
		if r.OwnerSuspended() {
			return errScope
		}
		return write(f)
	}, false)
}
