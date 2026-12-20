package wecom

import (
	"context"
	"sync/atomic"
	"time"
)

const (
	maxCompletions   = 32
	maxCompletionIDs = 1024
)

type completion struct {
	Key      string
	Failed   bool
	Finished time.Time
}

type completionOffer struct {
	event    completion
	eligible func() bool
}

type completionQueue struct {
	Overflow bool
	Since    time.Time
	Seen     map[string]bool
	Pending  []completion
}

type completionInbox struct {
	overflow atomic.Bool
	grant    string
	since    time.Time
	events   chan completionOffer
}

func (r *Runtime) setInbox(g *noticeGrant) {
	if g == nil {
		r.inbox.Store(nil)
		return
	}
	r.inbox.Store(&completionInbox{grant: g.ID, since: g.Tasks.Since, events: make(chan completionOffer, maxCompletions)})
}

// ObserveCompletion is called under the Console task-store lock. Never take
// a channel lock, wait for storage, or let a callback select text or a target.
func (r *Runtime) ObserveCompletion(id string, finished time.Time, failed bool, eligible func() bool) {
	box := r.inbox.Load()
	if box == nil || eligible == nil || !identifier(id) || !finished.After(box.since) || finished.After(time.Now()) {
		return
	}
	event := completion{Key: fingerprint(box.grant, id), Failed: failed, Finished: finished.UTC().Truncate(time.Minute)}
	select {
	case box.events <- completionOffer{event, eligible}:
	default: // Never let a dropped event become eligible on a subsequent replay.
		box.overflow.Store(true)
	}
}

// The existing worker drains the nonblocking handoff even while disconnected.
// Only committed events are deliverable. Never replace old IDs to admit work.
func (r *Runtime) drainCompletions(ctx context.Context) {
	box := r.inbox.Load()
	if box == nil || len(box.events) == 0 && !box.overflow.Load() {
		return
	}
	// Topic metadata is guarded by the Console store lock. Resolve it here
	// before taking any WeCom lock, never from the store callback.
	var events []completion
	for n := len(box.events); n > 0; n-- {
		offer := <-box.events
		if offer.eligible() {
			events = append(events, offer.event)
		}
	}
	overflow := box.overflow.Swap(false)
	if len(events) == 0 && !overflow {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.inbox.Load() != box || r.blocked {
		return
	}
	_ = r.store.update(ctx, func(s *installationState) error {
		g := s.Binding.grant(taskSourceID)
		if g == nil || g.ID != box.grant {
			return errScope
		}
		q := g.Tasks
		if q.Overflow {
			return errNoChange
		}
		changed := false
		for _, e := range events {
			if q.Seen[e.Key] {
				continue
			}
			if len(q.Pending) >= maxCompletions || len(q.Seen) >= maxCompletionIDs {
				overflow = true
				break
			}
			q.Seen[e.Key] = true
			q.Pending = append(q.Pending, e)
			changed = true
		}
		q.Overflow = overflow
		if !changed && !overflow {
			return errNoChange
		}
		return nil
	}, nil)
}

func (e completion) summary() string {
	when := e.Finished.UTC().Format("02 Jan 15:04 UTC")
	if e.Failed {
		return "Console task failed at " + when + ". Check the topic in Console."
	}
	return "Console task finished at " + when + ". The result is in Console."
}
