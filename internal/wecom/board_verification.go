package wecom

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"strconv"
	"strings"
	"time"
)

// The deployment attests the protocol and byte limit. Independently, one
// owner-initiated, fixed, private challenge proves receipt on this binding.
// No test result changes configuration, grants alerts or opens general sends.
type deliveryProof struct {
	Request, Generation, Verifier string
	Limit, Tries                  int
	Until                         time.Time
	Attempted                     *time.Time `json:",omitempty"`
	Accepted, Verified, Rejected  bool
}
type DeliveryStatus struct {
	Revision string `json:"revision"`
	State    string `json:"state"`
}
type deliveryProbe struct {
	generation, scope, request, code string
	expires                          time.Time
}

func (r *Runtime) noticePrerequisite(s *installationState) string {
	if status := r.transportPrerequisite(s); status != "ready" {
		return status
	}
	if r.config.BoardReader != nil {
		p := s.Binding.proof
		if p == nil || !p.Verified || p.Limit != r.config.FactoryLimit {
			return "verification"
		}
	}
	return "ready"
}

func (r *Runtime) deliveryStatus(s *installationState, now time.Time) *DeliveryStatus {
	if s.Binding == nil || r.config.BoardReader == nil {
		return nil
	}
	state := r.transportPrerequisite(s)
	p := s.Binding.proof
	id := ""
	if p != nil {
		id = p.Request
	}
	if state == "ready" {
		switch {
		case p == nil || p.Limit != r.config.FactoryLimit:
			state = "test"
		case p.Verified:
			state = "verified"
		case !now.Before(p.Until):
			state = "test"
		case p.Rejected || p.Tries >= 5:
			state = "rejected"
		case p.Accepted:
			state = "confirm"
		case p.Attempted == nil:
			// Reservations are not sends. Losing the in-memory code before the
			// socket attempt (restart, disconnect, expiry or Guard) permits a
			// fresh owner request, never an automatic retry.
			state = "test"
			if q := r.probe; q != nil && q.request == p.Request && q.scope == s.Binding.Handle && q.generation == r.generation && now.Before(q.expires) {
				state = "awaiting"
			}
		case p.Generation != r.generation || !now.Before(p.Attempted.Add(ackBudget)):
			state = "uncertain"
		default:
			state = "awaiting"
		}
	}
	key := strings.Join([]string{"private-check:v1", s.noticeScope(), r.generation, state, id, strconv.Itoa(r.config.FactoryLimit)}, "\x00")
	return &DeliveryStatus{State: state, Revision: fingerprint(s.Key, key)}
}

// Only the authenticated settings endpoint can request a check. Reserve it
// durably before dispatch. Never retry an unknown write, including at restart.
func (r *Runtime) CheckPrivateDelivery(ctx context.Context, revision, code string, confirm bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var probe *deliveryProbe
	wrong := false
	err := r.store.update(ctx, func(s *installationState) error {
		now := time.Now().UTC()
		a := r.deliveryStatus(s, now)
		if a == nil || !hmac.Equal([]byte(a.Revision), []byte(revision)) {
			return errScope
		}
		if confirm {
			if a.State != "confirm" || len(code) != 6 {
				return errScope
			}
			p := s.Binding.proof
			if !hmac.Equal([]byte(p.Verifier), []byte(fingerprint(s.Key, p.Request+":"+code))) {
				p.Tries++
				wrong = true
				return nil
			}
			p.Verified = true
			p.Verifier = ""
			p.Request = ""
			p.Generation = ""
			return nil
		}
		if a.State != "test" || code != "" {
			return errScope
		}
		n, err := rand.Int(rand.Reader, big.NewInt(1000000))
		if err != nil {
			return errScope
		}
		token := fmt.Sprintf("%06d", n.Int64())
		req := randomToken()
		s.Binding.proof = &deliveryProof{Request: req, Generation: r.generation, Limit: r.config.FactoryLimit, Until: now.Add(5 * time.Minute), Verifier: fingerprint(s.Key, req+":"+token)}
		probe = &deliveryProbe{generation: r.generation, scope: s.Binding.Handle, request: req, code: token, expires: now.Add(ackBudget)}
		return nil
	}, nil)
	if err != nil {
		return err
	}
	if wrong {
		return errScope
	}
	r.probe = probe
	slog.Info("wecom_private_delivery_check", "confirmed", confirm, "actor", "console:owner")
	return nil
}
func (p *deliveryProof) ack(gen string, f frame, now time.Time) error {
	if p.Attempted == nil || gen != p.Generation || p.Accepted || p.Rejected || !now.Before(p.Until) || (f.Command != "" && f.Command != send) {
		return errFrame
	}
	p.Accepted = *f.Code == 0
	p.Rejected = !p.Accepted
	return nil
}
func (r *Runtime) writeProbe(ctx context.Context, gen string, write func(frame) error) {
	probe := r.probe
	r.probe = nil
	if probe == nil || gen == "" || gen != r.generation || gen != probe.generation || !time.Now().Before(probe.expires) {
		return
	}
	var out frame
	// Fence the attempt before socket I/O. An interrupted or ambiguous write
	// must not become retryable on reconnect. r.mu serializes probes and views.
	attempted := false
	err := r.store.update(ctx, func(s *installationState) error {
		if r.transportPrerequisite(s) != "ready" || s.Binding.Handle != probe.scope {
			return errScope
		}
		p := s.Binding.proof
		if p == nil || p.Limit != r.config.FactoryLimit || p.Request != probe.request || p.Generation != gen || p.Attempted != nil || p.Accepted || p.Rejected || !time.Now().Before(p.Until) {
			return errScope
		}
		msg := "Private delivery check: " + probe.code + ". Enter this code only in your signed-in Morph Console within 5 minutes. No alerts were enabled."
		if !r.checkNotice(ctx, msg) {
			return errScope
		}
		now := time.Now().UTC()
		p.Attempted = &now
		out = command(send, p.Request, map[string]any{"chat_type": 1, "chatid": s.Binding.User, "msgtype": "markdown", "markdown": map[string]string{"content": msg}})
		return nil
	}, func() error {
		if ctx.Err() != nil || r.noticeStopped() || !time.Now().Before(probe.expires) {
			return errNotWritten
		}
		attempted = true
		return write(out)
	})
	if out.Headers.RequestID == "" || (attempted && !errors.Is(err, errNotWritten)) {
		return
	}
	// No socket call, or the writer explicitly guarantees zero bytes. Retain
	// the unique reservation ID so an old Console revision cannot issue a test.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), ackBudget)
	defer cancel()
	_ = r.store.update(cleanup, func(s *installationState) error {
		if s.Binding == nil || s.Binding.Handle != probe.scope {
			return errScope
		}
		p := s.Binding.proof
		if p == nil || p.Request != probe.request || p.Generation != gen || p.Accepted || p.Rejected || p.Verified {
			return errScope
		}
		p.Attempted = nil
		p.Verifier = ""
		return nil
	}, nil)
}
