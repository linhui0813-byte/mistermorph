package wecom

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/fsstore"
)

// One in-flight batch. The generic outbox, resend controls, history and jobs
// never see Factory messages. Only a matching positive receipt moves Cursor.
type factoryGrant struct {
	ID                  string
	Cursor, Sending     factoryCheckpoint
	Request, Generation string
	Started             time.Time
	Rejected, Accepted  bool
}

type factorySeal struct {
	Grant factoryGrant
	MAC   string
}

func (s *installationState) factoryScope() string {
	b := s.Binding
	return fingerprint(s.Key, strings.Join([]string{"wecom:factory:v1", s.Installation, s.Credential, s.Epoch, s.Revision, b.Handle, b.Bot, b.Organization, b.User}, "\x00"))
}

func (s *installationState) factoryMAC(g factoryGrant) string {
	body, _ := json.Marshal(g)
	return fingerprint(s.factoryScope(), string(body))
}

// The separate seal keeps the strict pairing format readable across versions.
// A stale, partial or missing seal grants nothing.
func (s *store) readFactory(state *installationState) {
	if !state.Enabled || state.Binding == nil || state.Revision == "" {
		return
	}
	var seal factorySeal
	ok, err := fsstore.ReadJSONStrict(s.revisionPath+".factory", &seal)
	if err == nil && ok && len(seal.Grant.ID) == 22 && hmac.Equal([]byte(seal.MAC), []byte(state.factoryMAC(seal.Grant))) {
		state.Binding.factory = &seal.Grant
	}
}

func (s *store) commitFactory(state *installationState) error {
	if state.Binding == nil || state.Binding.factory == nil {
		return nil
	}
	g := *state.Binding.factory
	return fsstore.WriteJSONAtomic(s.revisionPath+".factory", factorySeal{Grant: g, MAC: state.factoryMAC(g)}, fsstore.FileOptions{})
}

func (s *store) revokeFactory() error {
	path := s.revisionPath + ".factory"
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || !info.Mode().IsRegular() {
		return errState
	}
	return os.Remove(path)
}

type FactoryAccess struct {
	Enabled  bool   `json:"enabled"`
	Revision string `json:"revision"`
	Reason   string `json:"reason"`
}

// Volatile work is disposable. All fields are protected by Runtime.mu.
type factoryWorker struct {
	nonce, problem, generation string
	due                        time.Time
	pending                    *factoryNotice
}

type factoryNotice struct {
	grant   factoryGrant
	next    factoryCheckpoint
	content string
	expires time.Time
}

func (r *Runtime) factoryPrerequisite(s *installationState) string {
	b := s.Binding
	if !r.config.Enabled || !s.Enabled || b == nil || b.Bot != r.config.Bot ||
		!identifier(b.User) || b.User == b.Bot || r.blocked ||
		!r.config.FreshnessVerified || r.config.FactoryCheck == nil {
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

func (r *Runtime) factoryAccess(s *installationState) *FactoryAccess {
	b := s.Binding
	if b == nil {
		return nil
	}
	if r.factory.nonce == "" {
		r.factory.nonce = randomToken()
	}
	a := &FactoryAccess{Reason: r.factoryPrerequisite(s)}
	id := ""
	if g := b.factory; g != nil {
		id, a.Enabled = g.ID, true
		switch {
		case g.Rejected:
			a.Reason = "rejected"
		case g.Request != "":
			a.Reason = "uncertain"
			if age := time.Since(g.Started); r.status == connected && g.Generation == r.generation && age >= 0 && age < ackBudget {
				a.Reason = "awaiting"
			}
		case a.Reason == "ready" && r.factory.problem != "":
			a.Reason = r.factory.problem
		case a.Reason == "ready" && g.Sending.ID != "":
			a.Reason = "retrying"
		case a.Reason == "ready" && g.Accepted:
			a.Reason = "accepted"
		}
	} else if a.Reason == "ready" && r.factory.problem == "source" {
		a.Reason = "source"
	}
	a.Revision = fingerprint(s.Key, strings.Join([]string{"factory-choice:v1", s.Installation, s.Credential, s.Epoch, b.Handle, b.Bot, b.Organization, b.User, r.generation, r.factory.nonce, id}, "\x00"))
	return a
}

// SetFactoryAlerts is only called by authenticated settings. Validate twice
// so a slow baseline read cannot race revocation or a pairing change.
func (r *Runtime) SetFactoryAlerts(ctx context.Context, revision string, enable bool) error {
	if revision == "" {
		return errScope
	}
	valid := func(s *installationState) bool {
		a := r.factoryAccess(s)
		return a != nil && a.Enabled != enable && hmac.Equal([]byte(a.Revision), []byte(revision)) && (!enable || r.factoryPrerequisite(s) == "ready")
	}
	var grant *factoryGrant
	if enable {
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
		high, _, err := factoryRead(read, filepath.Dir(r.store.path), nil)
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
		grant = &factoryGrant{ID: randomToken(), Cursor: high}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.store.update(ctx, func(s *installationState) error {
		if !valid(s) {
			return errScope
		}
		s.Binding.factory = grant
		return nil
	}, nil)
	if err == nil {
		r.factory = factoryWorker{}
		slog.Info("wecom_factory_consent", "enabled", enable, "actor", "console:owner")
	}
	return err
}

// Consume the existing collector in the normal worker. Keep SQLite and
// output publication checks outside the socket loop and state transactions.
func (r *Runtime) pollFactory(ctx context.Context, now time.Time) {
	if r.config.FactoryCheck == nil || r.config.FactoryLimit == 0 {
		return
	}
	r.mu.Lock()
	if now.Before(r.factory.due) || r.generation == "" || r.factory.pending != nil && now.Before(r.factory.pending.expires) {
		r.mu.Unlock()
		return
	}
	r.factory.due = now.Add(15 * time.Second)
	gen, nonce := r.generation, r.factory.nonce
	var prior factoryGrant
	err := r.store.view(ctx, func(s *installationState) error {
		if r.factoryPrerequisite(s) != "ready" {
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
	problem := ""
	switch {
	case err != nil || (prior.Sending.ID != "" && next != prior.Sending):
		problem = "source"
	case len(msg) > min(1024, r.config.FactoryLimit):
		problem = "oversized"
	case msg != "" && !r.config.FactoryCheck(read, msg):
		problem = "authorization"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if gen != r.generation || nonce != r.factory.nonce || ctx.Err() != nil {
		return
	}
	r.factory.problem, r.factory.pending = problem, nil
	if prior.ID != "" && problem == "" && msg != "" && read.Err() == nil {
		r.factory.pending = &factoryNotice{grant: prior, next: next, content: msg, expires: time.Now().Add(ackBudget)}
		r.factory.generation = gen
	}
}

// Called with Runtime.mu held by the sole socket writer. Persist uncertainty
// before touching the socket. Only a proven non-write can clear it without ACK.
func (r *Runtime) writeFactory(ctx context.Context, generation string, write func(frame) error) {
	p := r.factory.pending
	if p == nil {
		return
	}
	r.factory.pending = nil
	if generation != r.factory.generation || generation != r.generation ||
		!time.Now().Before(p.expires) || len(p.content) > r.config.FactoryLimit {
		return
	}
	var out frame
	err := r.store.update(ctx, func(s *installationState) error {
		if r.factoryPrerequisite(s) != "ready" || s.Binding.factory == nil || *s.Binding.factory != p.grant {
			return errScope
		}
		g := s.Binding.factory
		g.Request, g.Generation, g.Started, g.Sending = randomToken(), generation, time.Now().UTC(), p.next
		out = command(send, g.Request, map[string]any{"chatid": s.Binding.User, "msgtype": "markdown", "markdown": map[string]string{"content": p.content}})
		return nil
	}, func() error {
		if ctx.Err() != nil || !time.Now().Before(p.expires) || r.blocked {
			return errNotWritten
		}
		slog.Info("wecom_factory_write", "recipient", "paired_owner")
		return write(out)
	})
	if !errors.Is(err, errNotWritten) {
		return
	}
	// The previous transaction (including its start callback) has released
	// the store lock. Never re-enter the store from the socket write callback.
	retry, cancel := context.WithTimeout(context.WithoutCancel(ctx), ackBudget)
	defer cancel()
	_ = r.store.update(retry, func(s *installationState) error {
		if s.Binding == nil || s.Binding.factory == nil || s.Binding.factory.Request != out.Headers.RequestID || s.Binding.factory.Rejected {
			return errScope
		}
		// Retry only the very same batch, even after a restart.
		*s.Binding.factory = p.grant
		s.Binding.factory.Sending = p.next
		return nil
	}, nil)
	r.factory.due = time.Now().Add(3 * time.Second)
}

func (g *factoryGrant) settle(generation string, f frame) error {
	if g.Generation != generation || g.Rejected || (f.Command != "" && f.Command != send) {
		return errFrame
	}
	if *f.Code != 0 {
		g.Rejected = true
		slog.Warn("wecom_factory_rejected")
		return nil
	}
	*g = factoryGrant{ID: g.ID, Cursor: g.Sending, Accepted: true}
	slog.Info("wecom_factory_accepted")
	return nil
}
