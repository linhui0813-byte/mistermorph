package wecom

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
)

var noticeRef = regexp.MustCompile(`(?i)#n-[0-9a-z_-]*`)

func (s *installationState) hasNoticeContext() bool {
	for _, source := range []noticeSource{factorySourceID, taskSourceID} {
		if g := s.Binding.grant(source); g != nil && (len(g.Recent) > 0 || g.Request != "") {
			return true
		}
	}
	return false
}

func (s *installationState) expireSummaries(now time.Time) bool {
	changed := false
	for _, source := range []noticeSource{factorySourceID, taskSourceID} {
		if g := s.Binding.grant(source); g != nil {
			before := len(g.Recent)
			g.Recent = slices.DeleteFunc(g.Recent, func(f noticeFacts) bool { return !now.Before(f.Expires) })
			changed = changed || len(g.Recent) != before
		}
	}
	return changed
}

const clarifyNotice = "Which notice? Include one recent #N- reference with your question. No action was taken."

type noticeAnswer struct {
	generation, request, binding, epoch string
	source                              noticeSource
	grant, ref, content                 string
	expires                             time.Time
}

// Reserve explicit references (even malformed ones) on a non-acting path.
// Implicit questions have deliberately narrow syntax. Status, commands and
// ordinary chat keep their own routes. Provider quotes never supply facts.
func (s *installationState) noticeReply(text, generation, request string, now time.Time) *noticeAnswer {
	b := s.Binding
	refs := noticeRef.FindAllString(text, 2)
	var source noticeSource
	if len(refs) == 0 {
		switch strings.Trim(strings.ToLower(strings.TrimSpace(text)), " ?？!！。.") {
		case "what happened with that factory alert", "what changed in factory", "explain the factory notice", "what was that factory notice", "factory 通知怎么了":
			source = factorySourceID
		case "what happened with that console task", "what was that task notice", "explain the console notice", "what was that console notice", "任务通知怎么了":
			source = taskSourceID
		case "what happened", "what changed", "tell me more", "what does that mean", "发生了什么", "什么意思":
			if !s.hasNoticeContext() {
				return nil
			}
		case "what was that notice", "what was that alert", "what happened with that notice", "explain that alert", "explain that notice", "tell me more about that notice", "刚才的通知是什么意思":
		default:
			return nil
		}
	}
	answer := &noticeAnswer{generation: generation, request: request, binding: b.Handle, epoch: s.Epoch, content: clarifyNotice, expires: now.Add(ackBudget)}
	if len(refs) > 1 {
		return answer
	}
	var match *noticeAnswer
	for _, kind := range []noticeSource{factorySourceID, taskSourceID} {
		g := b.grant(kind)
		if g == nil || source != "" && source != kind {
			continue
		}
		if len(refs) == 0 && g.Request != "" {
			return answer
		}
		for _, f := range g.Recent {
			if len(refs) == 1 && !strings.EqualFold(refs[0], f.Ref) {
				continue
			}
			if !now.Before(f.Expires) || now.Before(f.Expires.Add(-summaryLifetime)) || match != nil {
				return answer
			}
			selected := *answer
			selected.source, selected.grant, selected.ref = kind, g.ID, f.Ref
			selected.content = f.Ref + " " + f.Summary + " No action was taken."
			match = &selected
		}
	}
	if match != nil {
		return match
	}
	return answer
}

func (r *Runtime) queueNoticeAnswer(a noticeAnswer) {
	if len(r.answers) < 8 {
		r.answers = append(r.answers, a)
	}
}

// Called after receipt commit. No prompt, transcript, task, action grant,
// approval, proactive resend or durable callback reply is created.
func (r *Runtime) writeNoticeAnswer(ctx context.Context, generation string, write func(frame) error, ready streamReady) {
	if len(r.answers) == 0 {
		return
	}
	a := r.answers[0]
	r.answers = r.answers[1:]
	if generation != a.generation || generation != r.generation || !time.Now().Before(a.expires) ||
		ready != nil && !ready(a.request, true) {
		return
	}
	body, err := finishedReply(a.request, randomToken(), a.content)
	if err != nil {
		return
	}
	_ = r.store.access(ctx, func(s *installationState) error {
		if r.noticePrerequisite(s) != "ready" || s.Binding.Handle != a.binding || s.Epoch != a.epoch {
			return errScope
		}
		if a.ref != "" {
			current := s.noticeReply(a.ref, generation, a.request, time.Now())
			if current == nil || current.grant != a.grant || current.content != a.content {
				return errScope
			}
		}
		if !r.checkNotice(ctx, a.content) {
			return errScope
		}
		return nil
	}, func() error {
		if r.noticeStopped() || !time.Now().Before(a.expires) {
			return errScope
		}
		slog.Info("wecom_notice_answer", "source", a.source, "clarification", a.ref == "")
		return write(body)
	}, false)
}
