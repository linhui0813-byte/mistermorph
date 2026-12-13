package wecom

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/quailyquaily/mistermorph/internal/fsstore"
)

var (
	errState = errors.New("WeCom state unavailable")
	errScope = errors.New("WeCom authorization expired")
)

type binding struct {
	Handle, Bot, User, Organization string
	Activated                       time.Time
}

type authorization struct {
	Binding string
	Epoch   string
}

type task struct {
	Scope                         authorization
	ID, Request, Generation, Text string
	State                         string
	Created                       time.Time
}

type installationState struct {
	Key, Installation, Epoch string
	Enabled                  bool
	Binding                  *binding
	Receipts                 map[string]time.Time
	Tasks                    map[string]task
	Deliveries               map[string]delivery
}

type store struct {
	mu       sync.Mutex
	path     string
	lockPath string
	save     func(string, installationState) error
	failed   bool
}

func newStore(root string) *store {
	return &store{
		path:     filepath.Join(root, "wecom.json"),
		lockPath: filepath.Join(root, "wecom.lock"),
		save: func(path string, state installationState) error {
			return fsstore.WriteJSONAtomic(path, state, fsstore.FileOptions{})
		},
	}
}

// update serializes both state transitions and the start of externally visible
// operations. No action may start following an ambiguous state write.
func (s *store) update(ctx context.Context, change func(*installationState) error, start func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failed {
		return errState
	}
	return fsstore.WithLock(ctx, s.lockPath, func() error {
		var state installationState
		found, err := fsstore.ReadJSONStrict(s.path, &state)
		if err != nil {
			s.failed = true
			return errState
		}
		if !found {
			state = installationState{
				Key: randomToken(), Installation: randomToken(), Epoch: randomToken(),
				Receipts: make(map[string]time.Time), Tasks: make(map[string]task), Deliveries: make(map[string]delivery),
			}
		}
		if state.Key == "" || state.Installation == "" || state.Epoch == "" || state.Receipts == nil || state.Tasks == nil || state.Deliveries == nil {
			s.failed = true
			return errState
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := change(&state); err != nil {
			return err
		}
		if err := s.save(s.path, state); err != nil {
			s.failed = true
			return errState
		}
		if start != nil {
			if err := ctx.Err(); err != nil {
				return err
			}
			return start()
		}
		return nil
	})
}

func (state *installationState) authorized(scope authorization) bool {
	return state.Enabled && state.Binding != nil &&
		state.Binding.Handle == scope.Binding && state.Epoch == scope.Epoch
}

func (s *store) setEnabled(ctx context.Context, enabled, unpair bool) error {
	return s.update(ctx, func(state *installationState) error {
		if (!enabled && state.Enabled) || unpair {
			state.Epoch = randomToken()
			clear(state.Tasks)
			clear(state.Deliveries)
		}
		if unpair {
			state.Binding = nil
		}
		state.Enabled = enabled
		return nil
	}, nil)
}

func (s *store) bind(ctx context.Context, owner candidate, now time.Time) error {
	return s.update(ctx, func(state *installationState) error {
		if !state.Enabled || state.Binding != nil || !identifier(owner.Bot) || !identifier(owner.User) {
			return errScope
		}
		state.Binding = &binding{Handle: randomToken(), Bot: owner.Bot, User: owner.User, Organization: owner.Organization, Activated: now}
		return nil
	}, nil)
}

func (s *store) admit(ctx context.Context, c callback, generation string, now, verifiedCreated time.Time) (task, error) {
	var result task
	err := s.update(ctx, func(state *installationState) error {
		b := state.Binding
		organization := ""
		if c.From.Organization != nil {
			organization = *c.From.Organization
		}
		if !state.Enabled || b == nil || b.Bot != c.Bot || b.User != c.From.User || b.Organization != organization ||
			generation == "" || !verifiedCreated.After(b.Activated) || verifiedCreated.After(now) ||
			now.Sub(verifiedCreated) > 5*time.Minute {
			return errScope
		}
		for id, expiry := range state.Receipts {
			if !now.Before(expiry) {
				delete(state.Receipts, id)
			}
		}
		receipt := fingerprint(state.Key, c.Bot+"\x00"+c.MessageID)
		if _, exists := state.Receipts[receipt]; exists {
			return nil
		}
		state.Receipts[receipt] = now.Add(7 * 24 * time.Hour)
		if c.Type != "text" || c.Text == nil || strings.HasPrefix(strings.TrimSpace(c.Text.Content), "/") {
			return nil
		}
		result = task{
			Scope: authorization{Binding: b.Handle, Epoch: state.Epoch},
			ID:    randomToken(), Request: c.RequestID, Generation: generation,
			Text: c.Text.Content, State: "pending", Created: now,
		}
		state.Tasks[result.ID] = result
		return nil
	}, nil)
	if err != nil {
		return task{}, err
	}
	return result, nil
}

// startTask records the action boundary before handing off to an executor.
// An interrupted running task can never return to pending.
func (s *store) startTask(ctx context.Context, id string, now time.Time, start func(task) error) error {
	var claimed task
	return s.update(ctx, func(state *installationState) error {
		t, ok := state.Tasks[id]
		if !ok || t.State != "pending" || !state.authorized(t.Scope) || !now.Before(t.Created.Add(time.Hour)) {
			return errScope
		}
		claimed = t
		t.State, t.Text = "running", ""
		state.Tasks[id] = t
		return nil
	}, func() error { return start(claimed) })
}
