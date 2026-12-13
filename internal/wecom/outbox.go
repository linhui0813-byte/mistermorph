package wecom

import (
	"context"
	"time"
)

type delivery struct {
	Scope                 authorization
	Final, Content, State string
	Generation, Request   string
	Expires, Attempted    time.Time
}

func (s *store) completePassive(ctx context.Context, id, content string, now time.Time) error {
	return s.update(ctx, func(state *installationState) error {
		t, ok := state.Tasks[id]
		if !ok || t.State != "running" || !state.authorized(t.Scope) || !now.Before(t.Created.Add(time.Hour)) {
			return errScope
		}
		final := randomToken()
		if _, err := finishedReply(t.Request, final, content); err != nil {
			return err
		}
		state.Deliveries[id] = delivery{
			Scope: t.Scope, Final: final, Content: content, State: "pending",
			Generation: t.Generation, Request: t.Request, Expires: now.Add(24 * time.Hour),
		}
		t.State = "completed"
		state.Tasks[id] = t
		return nil
	}, nil)
}

// writePassive is called by the subscribed socket owner with its current
// generation. Even an error from the socket can represent a possible write.
func (s *store) writePassive(ctx context.Context, id, generation string, now time.Time, write func(frame) error) error {
	var outbound frame
	return s.update(ctx, func(state *installationState) error {
		d, ok := state.Deliveries[id]
		if !ok || d.State != "pending" || !state.authorized(d.Scope) ||
			generation == "" || d.Generation != generation || !now.Before(d.Expires) {
			return errScope
		}
		for otherID, other := range state.Deliveries {
			if otherID != id && other.Generation == generation && other.Request == d.Request &&
				!other.Attempted.IsZero() {
				return errScope
			}
		}
		var err error
		outbound, err = finishedReply(d.Request, d.Final, d.Content)
		if err != nil {
			return err
		}
		d.State, d.Attempted = "attempting", now
		state.Deliveries[id] = d
		return nil
	}, func() error { return write(outbound) })
}

func (s *store) settlePassive(ctx context.Context, generation string, f frame, now time.Time) error {
	if generation == "" || f.Code == nil || (f.Command != "" && f.Command != respond) {
		return errFrame
	}
	return s.update(ctx, func(state *installationState) error {
		var id string
		for key, d := range state.Deliveries {
			if d.Generation != generation || d.Request != f.Headers.RequestID || d.Attempted.IsZero() {
				continue
			}
			if id != "" {
				return errFrame
			}
			id = key
		}
		d, ok := state.Deliveries[id]
		if !ok || !state.authorized(d.Scope) || !now.Before(d.Expires) ||
			(d.State != "unknown" && d.State != "attempting") {
			return errScope
		}
		if *f.Code == 0 {
			d.State = "accepted"
		} else if d.State == "attempting" {
			d.State = "failed"
		}
		state.Deliveries[id] = d
		return nil
	}, nil)
}

// Reconcile expired acknowledgment budgets and attempts from dead sockets.
// Unknown attempts are terminal for automatic delivery.
func (s *store) reconcileDeliveries(ctx context.Context, liveGeneration string, now time.Time) error {
	return s.update(ctx, func(state *installationState) error {
		for id, d := range state.Deliveries {
			if d.State == "attempting" && (d.Generation != liveGeneration || !now.Before(d.Attempted.Add(ackBudget))) {
				d.State = "unknown"
			}
			if !now.Before(d.Expires) {
				d.Content = ""
				if d.State == "pending" {
					d.State = "expired"
				}
			}
			state.Deliveries[id] = d
		}
		return nil
	}, nil)
}
