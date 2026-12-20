package wecom

import (
	"context"
	"path/filepath"
	"time"
)

// The live bridge, owner policy and persistent session must all still agree.
func (r *Runtime) noticeAuthorized(s *installationState) bool {
	return r.HandsFree() && r.ConfirmedOwner() && !r.OwnerSuspended() && r.bridgeAvailable() &&
		r.ownerAccess() != nil && r.console.matches(s) && r.noticeCredential(s) == s.Credential
}

func (r *Runtime) noticeStopped() bool {
	return r.blocked || r.noticesPaused.Load() || r.OwnerSuspended()
}

// Validate twice so a slow baseline read cannot race revocation or re-pairing.
func (r *Runtime) SetFactoryAlerts(ctx context.Context, revision string, enable bool) error {
	if enable && r.config.BoardReader != nil {
		return errScope
	}
	var high factoryCheckpoint
	if enable {
		valid := func(s *installationState) bool {
			return r.validChoice(s, factorySourceID, &r.factory, revision, true)
		}
		r.mu.Lock()
		err := r.store.view(ctx, func(s *installationState) error {
			if !valid(s) {
				return errScope
			}
			return nil
		})
		r.mu.Unlock()
		if err != nil {
			return err
		}
		read, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		high, _, err = factoryRead(read, filepath.Dir(r.store.path), nil)
		if err != nil {
			r.mu.Lock()
			defer r.mu.Unlock()
			_ = r.store.view(ctx, func(s *installationState) error {
				if valid(s) {
					r.factory.problem = "source"
					r.factory.due = time.Time{}
				}
				return nil
			})
			return errScope
		}
	}
	return r.setNoticeGrant(ctx, factorySourceID, &r.factory, revision, enable, high)
}

// Consume the existing collector in the normal worker. Keep SQLite outside
// the socket loop and state transactions.
func (r *Runtime) pollFactory(ctx context.Context, now time.Time) {
	if r.config.BoardReader != nil || r.config.FactoryCheck == nil || r.config.FactoryLimit == 0 {
		return
	}
	r.mu.Lock()
	if now.Before(r.factory.due) || r.generation == "" || r.factory.pending != nil && now.Before(r.factory.pending.expires) {
		r.mu.Unlock()
		return
	}
	r.factory.due = now.Add(15 * time.Second)
	gen, nonce := r.generation, r.factory.nonce
	var prior noticeGrant
	err := r.store.view(ctx, func(s *installationState) error {
		if r.noticePrerequisite(s) != "ready" {
			return errScope
		}
		if g := s.Binding.factory; g != nil {
			if g.Request != "" {
				return errScope
			}
			prior = *g
		} else if r.factory.problem != "source" {
			return errScope
		}
		return nil
	})
	r.mu.Unlock()
	if err != nil {
		return
	}
	read, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var cursor *factoryCheckpoint
	if prior.ID != "" {
		cursor = &prior.Cursor
	}
	next, msg, err := factoryRead(read, filepath.Dir(r.store.path), cursor)
	facts := factsFor(prior.ID, next.ID, msg)
	problem := ""
	switch {
	case err != nil || (prior.Sending.ID != "" && next != prior.Sending) || (prior.InFlight != nil && *prior.InFlight != facts):
		problem = "source"
	case len(facts.message()) > min(1024, r.config.FactoryLimit):
		problem = "oversized"
	case msg != "" && !r.checkNotice(read, facts.message()):
		problem = "authorization"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.generation || nonce != r.factory.nonce || ctx.Err() != nil {
		return
	}
	r.factory.problem, r.factory.pending = problem, nil
	if prior.ID != "" && problem == "" && msg != "" && read.Err() == nil {
		r.factory.pending = &preparedNotice{grant: prior.ID, generation: gen, cursor: prior.Cursor, next: next, facts: facts, expires: time.Now().Add(ackBudget)}
	}
}
