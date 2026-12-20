package wecom

import (
	"context"
	"crypto/hmac"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// Closed catalog. The client can select an exact entry, never a URL, ref,
// destination, arbitrary display text or a path. Stable repo keys, not indexes,
// are part of the signed grant and of each independent revision.
type factoryBoard struct{ repo, label, prefix string }

// Fixed at build time; keep each cache basename unique.
var factoryBoards = []factoryBoard{
	{factoryRepo, "MisterMorph", "FT"},
}

var boardNumber = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)

func (b factoryBoard) validID(id string) bool {
	digits, ok := strings.CutPrefix(id, b.prefix)
	return ok && boardNumber.MatchString(digits)
}
func (b factoryBoard) source() noticeSource { return noticeSource("board:" + b.repo) }
func boardIndex(repo string) int {
	for i, b := range factoryBoards {
		if repo == b.repo {
			return i
		}
	}
	return -1
}
func noticeSources() []noticeSource {
	out := []noticeSource{factorySourceID, taskSourceID}
	for _, b := range factoryBoards {
		out = append(out, b.source())
	}
	return out
}
func (b *binding) noticeMask() uint64 {
	if b == nil {
		return 0
	}
	var mask uint64
	if b.proof != nil {
		mask = 1
	}
	for i, id := range noticeSources() {
		if b.grant(id) != nil {
			mask |= 2 << i
		}
	}
	return mask
}

type BoardStatus struct {
	Repo  string `json:"repo"`
	Label string `json:"label"`
	FactoryAccess
}
type boardEvent struct{ ID, Text string }
type boardQueue struct {
	boardPosition
	Repo    string
	Since   time.Time
	Pending []boardEvent
	Runs    map[string]bool
	Full    bool
}

const maxBoardQueue = 256

var boardSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)

func (q *boardQueue) valid(b factoryBoard) bool {
	return q != nil && q.Repo == b.repo && q.boardPosition.valid() && !q.Since.IsZero() && len(q.Pending) <= maxBoardQueue && q.Runs != nil && len(q.Runs) <= 4096
}

type boardWorker struct {
	noticeWorker
	inbox atomic.Pointer[boardInbox]
}
type boardRuntime struct {
	boards    []boardWorker
	probe     *deliveryProbe
	nextBoard int
	nextSend  time.Time
}

func (r *Runtime) resetBoards() {
	r.probe = nil
	for i := range r.boards {
		r.boards[i].inbox.Store(nil)
		r.boards[i].noticeWorker = noticeWorker{}
	}
}
func (r *Runtime) boardChoice(s *installationState, i int) *FactoryAccess {
	b := factoryBoards[i]
	a := r.noticeAccess(s, b.source(), &r.boards[i].noticeWorker)
	if a == nil {
		return nil
	}
	if g := s.Binding.grant(b.source()); g != nil && g.Board.Full && g.Request == "" {
		a.Reason = "full"
	}
	if !a.Enabled && s.Binding.factory != nil {
		a.Reason = "legacy"
	}
	return a
}
func (r *Runtime) boardStatus(s *installationState, v *Status) {
	v.DeliveryCheck = r.deliveryStatus(s, time.Now())
	for i, b := range factoryBoards {
		if a := r.boardChoice(s, i); a != nil {
			v.FactoryBoards = append(v.FactoryBoards, BoardStatus{b.repo, b.label, *a})
		}
	}
}

// Establish the boundary on the authoritative branch, NOT from an old queue
// or the last rendered board. No network or external program under r.mu.
func (r *Runtime) SetBoardAlerts(ctx context.Context, repo, revision string, enable bool) error {
	i := boardIndex(repo)
	if i < 0 || r.config.BoardReader == nil {
		return errScope
	}
	b := factoryBoards[i]
	w := &r.boards[i]
	valid := func(s *installationState) bool {
		a := r.boardChoice(s, i)
		if a == nil || a.Enabled == enable || !hmac.Equal([]byte(a.Revision), []byte(revision)) {
			return false
		}
		return !enable || (s.Binding.factory == nil && r.noticePrerequisite(s) == "ready" && (a.Reason == "ready" || a.Reason == "source"))
	}
	var g *noticeGrant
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
		scan, cancel := context.WithTimeout(ctx, 35*time.Second)
		defer cancel()
		base, events, err := r.config.BoardReader(scan, b, boardPosition{}, 0)
		if err != nil || !base.valid() || base.Offset != 0 || len(events) != 0 || scan.Err() != nil {
			r.mu.Lock()
			defer r.mu.Unlock()
			_ = r.store.view(ctx, func(s *installationState) error {
				if valid(s) {
					w.problem = "source"
				}
				return nil
			})
			return errScope
		}
		g = &noticeGrant{ID: randomToken(), Board: &boardQueue{Repo: b.repo, boardPosition: base, Runs: map[string]bool{}}}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.store.update(ctx, func(s *installationState) error {
		if !valid(s) {
			return errScope
		}
		if !enable {
			delete(s.Binding.boards, b.source())
			return nil
		}
		if s.Binding.boards == nil {
			s.Binding.boards = map[noticeSource]*noticeGrant{}
		}
		g.Board.Since = time.Now().UTC()
		s.Binding.boards[b.source()] = g
		return nil
	}, nil)
	if err == nil {
		w.noticeWorker = noticeWorker{}
		w.setGrant(g)
		slog.Info("wecom_board_consent", "board", b.label, "enabled", enable, "actor", "console:owner")
	}
	return err
}

// Factory canvas and job transitions come from the committed local event, never from
// parsing chat, task results or replaying the journal. No I/O under the task lock.
type boardInbox struct {
	grant    string
	since    time.Time
	events   chan boardEvent
	overflow atomic.Bool
}

func (w *boardWorker) setGrant(g *noticeGrant) {
	if g == nil {
		w.inbox.Store(nil)
		return
	}
	w.inbox.Store(&boardInbox{grant: g.ID, since: g.Board.Since, events: make(chan boardEvent, maxBoardQueue)})
}
func (r *Runtime) ObserveFactoryRun(repo, action, id, phase string, at time.Time, items ...string) {
	i := boardIndex(repo)
	if i < 0 || !identifier(id) {
		return
	}
	box := r.boards[i].inbox.Load()
	if r.noticesPaused.Load() || box == nil || !at.After(box.since) || at.After(time.Now()) {
		return
	}
	switch action {
	case "build", "review", "ship":
	default:
		return
	}
	switch phase {
	case "started", "resumed", "waiting for input", "failed", "finished", "canceled":
	default:
		return
	}
	// Selection is absent for queue actions. Never guess an ID from a
	// title, another run's current item, or an agent response. Cap the
	// rendered list so a batch fits the minimum attested message size.
	b := factoryBoards[i]
	selected := ""
	if len(items) > 0 {
		seen := map[string]bool{}
		for _, item := range items {
			if !b.validID(item) || seen[item] {
				return
			}
			seen[item] = true
		}
		selected = strings.Join(items[:min(len(items), 6)], ", ")
		if len(items) > 6 {
			selected += " +" + strconv.Itoa(len(items)-6) + " more"
		}
		selected += " — "
	}
	event := boardEvent{fingerprint(box.grant, strings.Join([]string{id, action, phase, at.UTC().Format(time.RFC3339Nano)}, "\x00")), b.label + " Factory: " + selected + action + " run " + phase + "."}
	select {
	case box.events <- event:
	default:
		box.overflow.Store(true)
	}
}
func (r *Runtime) drainBoardRuns(ctx context.Context) {
	for i, b := range factoryBoards {
		w := &r.boards[i]
		box := w.inbox.Load()
		if box == nil || len(box.events) == 0 && !box.overflow.Load() {
			continue
		}
		r.mu.Lock()
		if w.inbox.Load() == box && !r.noticeStopped() {
			_ = r.store.update(ctx, func(s *installationState) error {
				g := s.Binding.grant(b.source())
				if g == nil || g.ID != box.grant {
					return errScope
				}
				q := g.Board
				if len(q.Pending) == maxBoardQueue && !box.overflow.Load() {
					return errNoChange
				}
				// Temporary outbox pressure (e.g. a large commit) is not an
				// overflow. Leave excess run events in the bounded inbox for later.
				for n := min(len(box.events), maxBoardQueue-len(q.Pending)); n > 0; n-- {
					e := <-box.events
					if q.Runs[e.ID] {
						continue
					}
					if q.Full || len(q.Runs) >= 4096 {
						q.Full = true
						continue
					}
					q.Runs[e.ID] = true
					q.Pending = append(q.Pending, e)
				}
				if box.overflow.Swap(false) {
					q.Full = true
				}
				return nil
			}, nil)
		}
		r.mu.Unlock()
	}
}
func (r *Runtime) writeBoard(ctx context.Context, generation string, write func(frame) error) {
	if !r.store.boardReady.Load() || time.Now().Before(r.nextSend) {
		return
	}
	for n := range factoryBoards {
		i := (r.nextBoard + n) % len(factoryBoards)
		w := &r.boards[i]
		if w.inbox.Load() == nil || time.Now().Before(w.due) {
			continue
		}
		sent := false
		r.writeNotice(ctx, generation, factoryBoards[i].source(), &w.noticeWorker, nil, func(f frame) error { sent = true; return write(f) })
		if sent {
			r.nextBoard = (i + 1) % len(factoryBoards)
			r.nextSend = time.Now().Add(4 * time.Second)
			return
		}
	}
}
