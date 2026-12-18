package wecom

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"sort"
	"time"
	"unicode/utf8"
)

var errNotWritten = errors.New("WeCom frame was not written")

type attempt struct {
	Generation, Command, Request, State string
	Started                             time.Time
	Part                                int
}

type delivery struct {
	Scope                      authorization
	Final, Content, State      string
	Wire                       string
	NextAttempt                time.Time
	Generation, Request        string
	Expires                    time.Time
	SendBy                     time.Time
	Parts                      []string
	AcceptedParts              int
	Attempts                   []attempt
	ManualSpent, DuplicateRisk bool
	Notice                     bool
	NoHistory                  bool
	Job                        string
	Purpose                    string
}

func (s *store) completePassive(ctx context.Context, id, content string, now time.Time) error {
	return s.completeResult(ctx, id, content, now, 0, false)
}

func (s *store) complete(ctx context.Context, id, content string, now time.Time, proactiveLimit int) error {
	return s.completeResult(ctx, id, content, now, proactiveLimit, true)
}

func (s *store) completeResult(ctx context.Context, id, content string, now time.Time, proactiveLimit int, label bool) error {
	return s.update(ctx, func(state *installationState) error {
		t, ok := state.Tasks[id]
		if !ok || t.State != "running" || !state.authorized(t.Scope) || !now.Before(t.Created.Add(time.Hour)) {
			return errScope
		}
		d := delivery{
			Scope: t.Scope, Final: randomToken(), Content: content, State: "pending", NoHistory: t.Side,
			Generation: t.Generation, Request: t.Request, Expires: now.Add(24 * time.Hour),
		}
		d.Wire = content
		if label {
			d.Wire = taskLabel(id) + content
			d.SendBy = t.Created.Add(ackBudget)
		}
		if label && proactiveLimit == 0 && now.Sub(t.Created) >= ackBudget {
			return errFrame
		}
		if _, err := finishedReply(t.Request, d.Final, d.Wire); err != nil && proactiveLimit == 0 {
			return err
		}
		if proactiveLimit > 0 && (t.Delayed || now.Sub(t.Created) >= 2*time.Second || len(d.Wire) > passiveLimit || len(d.Wire) > proactiveLimit) {
			parts, err := planParts(taskLabel(id), content, proactiveLimit)
			if err != nil {
				return err
			}
			d.Parts = parts
			d.Generation, d.Request, d.Wire, d.SendBy = "", "", "", time.Time{}
			if !t.Delayed && now.Sub(t.Created) < ackBudget {
				state.Deliveries[id+":status"] = statusDelivery(t, now)
			}
		}
		state.Deliveries[id] = d
		t.State = "completed"
		state.Tasks[id] = t
		return nil
	}, nil)
}

func taskLabel(id string) string {
	return "[" + id + "] "
}

// The part count can change the label width. Reserve enough space for the
// maximum number of parts and reject results outside that bounded plan.
func planParts(label, text string, limit int) ([]string, error) {
	if text == "" || !utf8.ValidString(text) {
		return nil, errFrame
	}
	if len(label)+len(text) <= limit {
		return []string{label + text}, nil
	}
	budget := limit - len(label) - len("part 99/99\n")
	if budget < utf8.UTFMax {
		return nil, errFrame
	}
	var parts []string
	for len(text) > budget {
		end := budget
		for !utf8.RuneStart(text[end]) {
			end--
		}
		parts = append(parts, text[:end])
		if len(parts) == 99 {
			return nil, errFrame
		}
		text = text[end:]
	}
	parts = append(parts, text)
	for i := range parts {
		parts[i] = fmt.Sprintf("%spart %d/%d\n%s", label, i+1, len(parts), parts[i])
	}
	return parts, nil
}

func (s *store) writePassive(ctx context.Context, id, generation string, now time.Time, write func(frame) error) error {
	return s.writeDelivery(ctx, id, generation, now, 0, nil, write)
}

type resend struct {
	final string
	part  int
}

// writeDelivery is called exclusively by the subscribed socket owner. The
// authorization check and durable attempt precede the externally visible write.
func (s *store) writeDelivery(ctx context.Context, id, generation string, now time.Time, limit int, retry *resend, write func(frame) error) error {
	var outbound frame
	var streamed bool
	err := s.update(ctx, func(state *installationState) error {
		d, ok := state.Deliveries[id]
		if !ok || !state.authorized(d.Scope) || generation == "" || !now.Before(d.Expires) {
			return errScope
		}
		if retry == nil && (d.State != "pending" || now.Before(d.NextAttempt)) {
			return errScope
		}
		if retry != nil && (retry.final != d.Final || retry.part != d.AcceptedParts+1 || d.State != "unknown" || d.ManualSpent || d.Notice) {
			return errScope
		}
		var err error
		if retry != nil || len(d.Parts) != 0 {
			if limit <= 0 || !state.Binding.Eligible {
				return errScope
			}
			content := d.wireContent()
			if len(d.Parts) > 0 && d.AcceptedParts < len(d.Parts) {
				content = d.Parts[d.AcceptedParts]
			}
			if content == "" || len(content) > limit {
				return errFrame
			}
			outbound = command(send, randomToken(), map[string]any{
				"chatid":   state.Binding.User,
				"msgtype":  "markdown",
				"markdown": map[string]string{"content": content},
			})
		} else {
			if d.Generation != generation || (!d.SendBy.IsZero() && !now.Before(d.SendBy)) {
				return errScope
			}
			if t := state.Tasks[id]; t.Streaming {
				d.Final = t.ID
				d.Purpose = "stream-final"
			}
			outbound, err = finishedReply(d.Request, d.Final, d.wireContent())
			if err != nil {
				return err
			}
		}
		for _, other := range state.Deliveries {
			for _, previous := range other.Attempts {
				if previous.Generation == generation && previous.Request == outbound.Headers.RequestID {
					return errScope
				}
			}
		}
		d.ManualSpent = d.ManualSpent || retry != nil
		d.Attempts = append(d.Attempts, attempt{
			Generation: generation, Command: outbound.Command, Request: outbound.Headers.RequestID,
			State: "attempting", Started: now, Part: d.AcceptedParts,
		})
		d.State = "attempting"
		// A callback ACK cannot distinguish a progress frame from the final.
		if d.Purpose == "stream-final" && outbound.Command == respond {
			streamed = true
			d.State = "unknown"
			d.Attempts[len(d.Attempts)-1].State = "stream_attempt"
		}
		state.Deliveries[id] = d
		return nil
	}, func() error { return write(outbound) })
	if streamed && (err == nil || errors.Is(err, errNotWritten)) {
		// Never attribute an ACK for a progress frame to this final.
		_ = s.update(ctx, func(state *installationState) error {
			d := state.Deliveries[id]
			if d.State != "unknown" || len(d.Attempts) == 0 || d.Attempts[len(d.Attempts)-1].State != "stream_attempt" {
				return errNoChange
			}
			d.State = "sent_unverified"
			if err != nil {
				d.State = "failed"
			}
			d.Attempts[len(d.Attempts)-1].State = d.State
			state.Deliveries[id] = d
			return nil
		}, nil)
	}
	if errors.Is(err, errNotWritten) {
		_ = s.recordNonWrite(ctx, id, outbound, now, retry == nil)
	}
	return err
}

func (d delivery) wireContent() string {
	if d.Wire != "" {
		return d.Wire
	}
	return d.Content
}

func (s *store) recordNonWrite(ctx context.Context, id string, outbound frame, now time.Time, automatic bool) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ackBudget)
	defer cancel()
	return s.update(ctx, func(state *installationState) error {
		d, found := state.Deliveries[id]
		if !found || !state.authorized(d.Scope) || d.State != "attempting" || len(d.Attempts) == 0 {
			return errScope
		}
		last := &d.Attempts[len(d.Attempts)-1]
		if last.Request != outbound.Headers.RequestID || last.State != "attempting" {
			return errScope
		}
		last.State, d.State = "not_written", "failed"
		failures := 0
		for _, attempt := range d.Attempts {
			if attempt.Part == last.Part && attempt.State == "not_written" {
				failures++
			}
		}
		delays := [...]time.Duration{2 * time.Second, 10 * time.Second, time.Minute}
		if automatic && outbound.Command == send && failures <= len(delays) {
			delay := delays[failures-1]
			d.State, d.NextAttempt = "pending", now.Add(delay+rand.N(delay/4+1))
		} else if !automatic {
			d.State = "unknown"
		}
		state.Deliveries[id] = d
		return nil
	}, nil)
}

func statusDelivery(t task, _ time.Time) delivery {
	content := "Working on " + taskLabel(t.ID)
	if t.Queued {
		content = "Queued " + taskLabel(t.ID)
	}
	return delivery{
		Scope: t.Scope, Final: randomToken(), Content: content,
		State: "pending", Generation: t.Generation, Request: t.Request,
		Expires: t.Created.Add(ackBudget), Notice: true,
	}
}

func (s *store) settlePassive(ctx context.Context, generation string, f frame, now time.Time) error {
	if f.Command != "" && f.Command != respond {
		return errFrame
	}
	return s.settle(ctx, generation, f, now)
}

func (s *store) settle(ctx context.Context, generation string, f frame, now time.Time) error {
	if generation == "" || f.Code == nil || (f.Command != "" && f.Command != respond && f.Command != send) {
		return errFrame
	}
	return s.update(ctx, func(state *installationState) error {
		for _, source := range []noticeSource{factorySourceID, taskSourceID} {
			if g := state.Binding.grant(source); g != nil && g.Request != "" && g.Request == f.Headers.RequestID {
				return g.settle(source, generation, f, now)
			}
		}
		var id string
		var index int
		for key, d := range state.Deliveries {
			for i, a := range d.Attempts {
				if a.Generation != generation || a.Request != f.Headers.RequestID {
					continue
				}
				if id != "" || (f.Command != "" && f.Command != a.Command) {
					return errFrame
				}
				id, index = key, i
			}
		}
		d, ok := state.Deliveries[id]
		if !ok || !state.authorized(d.Scope) || !now.Before(d.Expires) {
			return errScope
		}
		a := &d.Attempts[index]
		if a.State != "attempting" && a.State != "unknown" {
			return errScope
		}
		if *f.Code == 0 {
			a.State = "accepted"
			for i, prior := range d.Attempts {
				if i != index && prior.Part == a.Part && prior.State != "failed" && prior.State != "not_written" {
					d.DuplicateRisk = true
				}
			}
			if a.Part == d.AcceptedParts {
				d.AcceptedParts++
				if d.AcceptedParts == max(1, len(d.Parts)) {
					d.State = "accepted"
					if !d.Notice && !d.NoHistory {
						state.addTurn(Turn{ID: d.Final, Role: "assistant", Text: d.Content, At: now})
					}
				} else {
					d.State = "pending"
				}
			}
		} else {
			wasAttempting := a.State == "attempting"
			a.State = "failed"
			if wasAttempting && a.Part == d.AcceptedParts && index == len(d.Attempts)-1 {
				d.State = "failed"
				for _, prior := range d.Attempts[:index] {
					if prior.Part == a.Part && prior.State == "unknown" {
						d.State = "unknown"
					}
				}
			}
		}
		state.Deliveries[id] = d
		return nil
	}, nil)
}

func (s *store) reconcileDeliveries(ctx context.Context, liveGeneration string, now time.Time) error {
	return s.reconcileOutbox(ctx, liveGeneration, now, 0)
}

func (s *store) reconcileOutbox(ctx context.Context, liveGeneration string, now time.Time, limit int) error {
	return s.update(ctx, func(state *installationState) error {
		changed := false
		for id, d := range state.Deliveries {
			dirty := false
			for i := range d.Attempts {
				a := &d.Attempts[i]
				if a.State == "attempting" && (a.Generation != liveGeneration || !now.Before(a.Started.Add(ackBudget))) {
					a.State = "unknown"
					if a.Part == d.AcceptedParts && d.State == "attempting" {
						d.State = "unknown"
					}
					dirty = true
				}
			}
			if d.State == "pending" && len(d.Parts) == 0 && (d.Generation != liveGeneration || (!d.SendBy.IsZero() && !now.Before(d.SendBy))) {
				d.State = "expired"
				// Only an unattempted final may change transports. Recheck
				// both admission-time permission and the current policy.
				t := state.Tasks[id]
				if limit > 0 && t.AllowDelayed && t.Scope == d.Scope && state.authorized(t.Scope) && state.Binding.Eligible && len(d.Attempts) == 0 && !d.Notice && now.Before(d.Expires) {
					if parts, err := planParts(taskLabel(id), d.Content, limit); err == nil {
						d.Parts, d.State = parts, "pending"
						d.Request, d.Generation, d.Wire, d.SendBy = "", "", "", time.Time{}
					}
				}
				dirty = true
			}
			if !now.Before(d.Expires) && d.Content != "" {
				d.Content, d.Wire, d.Parts = "", "", nil
				if d.State == "pending" || d.State == "unknown" {
					d.State = "expired"
				}
				dirty = true
			}
			if dirty {
				state.Deliveries[id], changed = d, true
			}
		}
		if !changed {
			return errNoChange
		}
		return nil
	}, nil)
}

func pendingDeliveries(state *installationState, generation string, now time.Time, proactive bool) []string {
	var ids []string
	for id, d := range state.Deliveries {
		if d.State == "pending" && now.Before(d.Expires) && !now.Before(d.NextAttempt) &&
			(d.Generation == generation || (proactive && len(d.Parts) > 0)) {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		return state.Deliveries[ids[i]].Expires.Before(state.Deliveries[ids[j]].Expires)
	})
	return ids
}

// Fixed local outcomes contain no model text, tool output or error details.
func (s *installationState) terminalNotice(t task, content string, now time.Time) {
	d := statusDelivery(t, now)
	d.Content = taskLabel(t.ID) + content
	if t.Delayed || !now.Before(d.Expires) {
		d.Request, d.Generation = "", ""
		d.Parts = []string{d.Content}
		d.Expires = now.Add(24 * time.Hour)
	}
	s.Deliveries[t.ID] = d
}

// Passive-only installations cannot switch to proactive delivery. Reserve
// one unfinished frame before writing and keep the original callback budget.
func (r *Runtime) progress(ctx context.Context, generation string, now time.Time, write func(frame) error, ready streamReady) {
	var f frame
	_ = r.store.update(ctx, func(s *installationState) error {
		for id, t := range s.Tasks {
			if t.Generation != generation || t.Streaming || !s.authorized(t.Scope) || (t.State != "running" && t.State != "pending") {
				continue
			}
			// A late receipt must not take the last chance to send a final.
			if !now.Add(progressAckWait + socketTick).Before(t.Created.Add(ackBudget)) {
				continue
			}
			if (!t.Monitor && now.Sub(t.Created) < 400*time.Millisecond) || !ready(t.Request, false) {
				continue
			}
			var err error
			f, err = streamReply(t.Request, id, "Working on "+taskLabel(id), false)
			if err != nil {
				return err
			}
			t.Streaming = true
			s.Tasks[id] = t
			return nil
		}
		return errNoChange
	}, func() error { return write(f) })
}
