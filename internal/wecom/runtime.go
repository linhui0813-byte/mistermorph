package wecom

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/quailyquaily/mistermorph/internal/agentlink"
	"github.com/quailyquaily/mistermorph/internal/livesend"
)

// Config is supplied by the managed server. FreshnessVerified is a deployment
// attestation for authenticated create_time and bot-scoped user identity.
type Config struct {
	FactoryLimit               int                                // operator-verified private Markdown bytes, independent of general sends
	FactoryCheck               func(context.Context, string) bool `json:"-"`
	Bot, Secret                string
	Enabled, FreshnessVerified bool
	ProactiveLimit             int
	Heartbeat                  bool
}

type Request struct {
	ID, Conversation, Text string
	Approval               string
	ChatOnly               bool
	History                []Turn
}

type Candidate struct {
	ID           string `json:"id"`
	Bot          string `json:"bot"`
	User         string `json:"user"`
	Organization string `json:"organization"`
}

type TaskStatus struct {
	ID            string      `json:"id"`
	State         string      `json:"state"`
	Delivery      string      `json:"delivery,omitempty"`
	Resend        *ResendView `json:"resend,omitempty"`
	DuplicateRisk bool        `json:"duplicate_risk,omitempty"`
}

type ResendView struct {
	Final       string `json:"final"`
	Part        int    `json:"part"`
	Destination string `json:"destination"`
}

type Status struct {
	TaskAlerts        *FactoryAccess `json:"task_alerts,omitempty"`
	Factory           *FactoryAccess `json:"factory_alerts,omitempty"`
	Connection        string         `json:"connection"`
	Candidate         *Candidate     `json:"candidate,omitempty"`
	Approvals         []ApprovalView `json:"approvals,omitempty"`
	Tasks             []TaskStatus   `json:"tasks,omitempty"`
	FreshnessVerified bool           `json:"freshness_verified"`
	JobTarget         string         `json:"job_target,omitempty"`
	Bound             bool           `json:"bound"`
}

type resendRequest struct {
	ctx              context.Context
	task, generation string
	retry            resend
	result           chan error
}

type Runtime struct {
	noticeRuntime
	blocked      bool
	stopSession  context.CancelFunc
	reconnect    chan struct{}
	jobs         JobOptions
	lifetime     context.Context
	lastRecovery time.Time
	peer         PeerOptions
	manual       chan resendRequest
	store        *store
	config       Config
	mu           sync.Mutex
	status       connectionStatus
	generation   string
	pairing      *challenge
	active       map[string]context.CancelFunc
	workers      sync.WaitGroup
	answer       func(context.Context, Request) (string, error)
	dial         func(context.Context) (socket, error)
}

func NewRuntime(root string, config Config, answer func(context.Context, Request) (string, error)) *Runtime {
	return &Runtime{store: newStore(root), config: config, status: disabled, active: make(map[string]context.CancelFunc), answer: answer, manual: make(chan resendRequest), reconnect: make(chan struct{}, 1)}
}

func (r *Runtime) initialize(ctx context.Context) error {
	var tasks *noticeGrant
	err := r.store.update(ctx, func(state *installationState) error {
		credential := fingerprint(state.Key, r.config.Bot+"\x00"+r.config.Secret)
		if credential != state.Credential {
			state.Binding, state.Turns = nil, nil
			state.Credential = credential
			state.Epoch = randomToken()
			clear(state.Tasks)
			clear(state.Deliveries)
			state.purgeAsks("")
			clear(state.Approvals)
		}
		if !r.config.Enabled || !r.config.FreshnessVerified {
			if state.Binding != nil {
				state.Binding.factory, state.Binding.completions = nil, nil
			}
			state.Epoch = randomToken()
			clear(state.Tasks)
			clear(state.Deliveries)
			state.purgeAsks("")
			clear(state.Approvals)
		}
		state.Enabled = r.config.Enabled
		tasks = state.Binding.grant(taskSourceID)
		for id, run := range state.Jobs {
			if run.State == "running" {
				run.State = "interrupted"
				state.Jobs[id] = run
			}
		}
		for id, ask := range state.Asks {
			if ask.State == "synthesizing" {
				ask.State, ask.Lease = "recover", ""
				state.Asks[id] = ask
			}
		}
		for id, t := range state.Tasks {
			if t.State == "running" || t.State == "pending" || t.State == "approval_wait" || t.State == "approval_ready" {
				delete(state.Approvals, t.Approval)
				t.State, t.Text = "interrupted", ""
				state.Tasks[id] = t
			}
		}
		return nil
	}, nil)
	if err == nil {
		r.setInbox(tasks)
	}
	return err
}

func (r *Runtime) Run(ctx context.Context) error {
	r.mu.Lock()
	if r.blocked {
		r.mu.Unlock()
		return nil
	}
	if err := r.initialize(ctx); err != nil {
		r.mu.Unlock()
		return err
	}
	if !r.config.Enabled {
		r.mu.Unlock()
		return nil
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	r.lifetime, r.stopSession = ctx, stop
	r.mu.Unlock()
	defer livesend.Register("wecom", r)()
	if !identifier(r.config.Bot) || r.config.Secret == "" {
		r.mu.Lock()
		r.status = "credentials_missing"
		r.mu.Unlock()
		return nil
	}
	if r.peer.Node != nil && r.proactiveLimit() > 0 {
		r.peer.Node.SetWeComRoutes(agentlink.WeComRoutes{Receive: r.receivePeer, Dispatch: r.dispatchPeer, Failed: r.failPeer})
		defer r.peer.Node.SetWeComRoutes(agentlink.WeComRoutes{})
	}
	c := connection{bot: r.config.Bot, secret: r.config.Secret, dial: r.dial, tick: r.streamTick, reconnect: r.reconnect}
	c.acknowledge = func(ctx context.Context, generation string, ack frame) {
		_ = r.store.settle(ctx, generation, ack, time.Now())
	}
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-workerCtx.Done():
				return
			case <-ticker.C:
				r.work(workerCtx)
				r.drainCompletions(workerCtx)
				r.pollFactory(workerCtx, time.Now())
			}
		}
	}()
	defer func() {
		stopWorker()
		<-workerDone
		r.workers.Wait()
	}()
	return c.run(ctx, func(status connectionStatus) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.status = status
		if status != connected {
			r.generation, r.pairing = "", nil
			r.answers = nil
		}
	}, func(generation string, callback callback) {
		r.receive(ctx, generation, callback)
	})
}

func (r *Runtime) receive(ctx context.Context, generation string, incoming callback) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.blocked || r.status != connected || generation == "" || (r.generation != "" && r.generation != generation) || ctx.Err() != nil {
		return
	}
	r.generation = generation
	now := time.Now()
	if r.pairing != nil && now.Before(r.pairing.expires) {
		r.pairing.observe(now, generation, incoming)
	}
	if !r.config.FreshnessVerified || r.answer == nil {
		return
	}
	t, err := r.store.admit(ctx, incoming, generation, now, time.Unix(incoming.Created, 0), r.proactiveLimit() > 0)
	if err == nil && t.answer != nil {
		r.queueNoticeAnswer(*t.answer)
	}
	if err == nil && t.State == "clear" {
		r.resetNotices()
		for _, cancel := range r.active {
			cancel()
		}
	}
}

func (r *Runtime) tick(ctx context.Context, generation string, write func(frame) error) {
	r.streamTick(ctx, generation, write, nil)
}

func (r *Runtime) streamTick(ctx context.Context, generation string, write func(frame) error, ready streamReady) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.generation != "" && r.generation != generation {
		return
	}
	r.generation = generation
	now := time.Now()
	if err := r.store.reconcileOutbox(ctx, generation, now, r.proactiveLimit()); err != nil {
		return
	}
	// Let callback replies use their short window first. Run after all
	// normal outbox transactions have returned, while still holding mu.
	defer r.writeNotices(ctx, generation, write)
	r.writeNoticeAnswer(ctx, generation, write, ready)
	select {
	case manual := <-r.manual:
		err := errScope
		if manual.generation == generation {
			err = r.writeDelivery(manual.ctx, manual.task, generation, now, &manual.retry, write)
		}
		manual.result <- err
	default:
	}
	var next string
	if err := r.store.view(ctx, func(state *installationState) error {
		for _, id := range pendingDeliveries(state, generation, now, r.proactiveLimit() > 0) {
			d := state.Deliveries[id]
			if ready == nil || d.Request == "" || ready(d.Request, true) {
				next = id
				break
			}
		}
		return nil
	}); err != nil {
		return
	}
	if next != "" {
		_ = r.writeDelivery(ctx, next, generation, now, nil, write)
	}
	if ready != nil && r.proactiveLimit() == 0 {
		r.progress(ctx, generation, time.Now(), write, ready)
	}
}

func (r *Runtime) work(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now, generation := time.Now(), r.generation
	if generation == "" {
		_ = r.store.reconcileOutbox(ctx, "", now, r.proactiveLimit())
	}
	r.advancePeer(ctx, now)
	if now.Sub(r.lastRecovery) >= time.Second {
		r.lastRecovery = now
		r.recoverJobs(ctx, now)
		r.retirePeerAsks(ctx, now)
	}
	if err := r.store.maintain(ctx, generation, now, r.proactiveLimit() > 0); err != nil {
		return
	}
	var pendingTask task
	var request Request
	err := r.store.view(ctx, func(state *installationState) error {
		busy := false
		for id := range r.active {
			if !state.Tasks[id].Side {
				busy = true
			}
		}
		for _, t := range state.Tasks {
			if t.State == "approval_wait" || t.State == "peer_wait" {
				busy = true
			}
		}
		for _, t := range state.Tasks {
			if busy && !t.Side {
				continue
			}
			if (t.State == "pending" || t.State == "approval_ready") && state.authorized(t.Scope) &&
				(pendingTask.ID == "" || t.Created.Before(pendingTask.Created)) {
				pendingTask = t
			}
		}
		if pendingTask.ID != "" {
			request = Request{
				ID: pendingTask.ID, ChatOnly: pendingTask.Side, Text: pendingTask.Text, Approval: pendingTask.Approval,
				Conversation: state.conversation(pendingTask),
			}
			if pendingTask.Side {
				return nil
			}
			for _, turn := range state.Turns {
				if turn.Side || state.Tasks[turn.ID].Side {
					continue
				}
				if now.Before(turn.At.Add(24*time.Hour)) && turn.ID != pendingTask.ID && (turn.Role == "assistant" || !turn.At.After(pendingTask.Created)) {
					request.History = append(request.History, turn)
				}
			}
		}
		return nil
	})
	if err != nil {
		return
	}
	if pendingTask.ID == "" || len(r.active) >= 3 {
		return
	}
	_ = r.store.startTask(ctx, pendingTask.ID, now, func(t task) error {
		limit := time.Hour
		if t.Side {
			limit = 900 * time.Second
		}
		taskCtx, cancel := context.WithDeadline(ctx, t.Created.Add(limit))
		r.active[t.ID] = cancel
		r.workers.Add(1)
		go r.runTask(taskCtx, t.ID, request, cancel)
		return nil
	})
}

func (r *Runtime) runTask(ctx context.Context, id string, request Request, cancel context.CancelFunc) {
	defer r.workers.Done()
	defer cancel()
	defer func() {
		r.mu.Lock()
		delete(r.active, id)
		r.mu.Unlock()
	}()
	var answer string
	err := ctx.Err()
	if err == nil {
		answer, err = r.answer(ctx, request)
	}
	if err == nil && strings.TrimSpace(answer) != "" {
		err = r.store.complete(ctx, id, answer, time.Now(), r.proactiveLimit())
		if err == nil {
			return
		}
	}
	cleanup, stop := context.WithTimeout(context.WithoutCancel(ctx), ackBudget)
	defer stop()
	_ = r.store.update(cleanup, func(state *installationState) error {
		t, ok := state.Tasks[id]
		if ok && t.State == "running" && state.authorized(t.Scope) {
			t.State = "failed"
			msg := "Task failed."
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
				msg = "Task timed out."
				t.State = "expired"
			}
			if r.proactiveLimit() > 0 || time.Now().Before(t.Created.Add(ackBudget)) {
				state.terminalNotice(t, msg, time.Now())
			}
			state.Tasks[id] = t
		}
		return nil
	}, nil)
}

func (r *Runtime) View(ctx context.Context) (Status, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := Status{Connection: string(r.status), FreshnessVerified: r.config.FreshnessVerified}
	err := r.store.view(ctx, func(state *installationState) error {
		result.Bound = state.Binding != nil
		result.Factory = r.noticeAccess(state, factorySourceID, &r.factory)
		result.TaskAlerts = r.noticeAccess(state, taskSourceID, &r.completions)
		if r.status == connected && state.Enabled {
			result.Connection = "unpaired"
			if state.Binding != nil && r.config.FreshnessVerified {
				result.Connection = "ready"
			}
		}
		if p := r.pairing; p != nil && p.candidate != nil && time.Now().Before(p.expires) {
			c := p.candidate
			result.Candidate = &Candidate{ID: c.ID, Bot: c.Bot, User: c.User, Organization: c.Organization}
			result.Connection = "awaiting_confirmation"
		}
		if state.Enabled && state.Binding != nil && state.Binding.Eligible && r.proactiveLimit() > 0 {
			result.JobTarget = "wecom:" + state.Binding.Handle
		}
		for _, run := range state.Jobs {
			if state.authorized(run.Scope) {
				d := state.Deliveries[run.ID]
				result.Tasks = append(result.Tasks, r.describeDelivery(state, run.ID, run.State, d))
			}
		}
		for id, p := range state.Approvals {
			_, t, ok := state.matchApproval(id)
			if ok && t.State == "approval_wait" && time.Now().Before(p.Record.ExpiresAt) {
				result.Approvals = append(result.Approvals, ApprovalView{ID: id, Tool: p.Record.ToolName, Summary: p.Record.ActionSummaryRedacted, Expires: p.Record.ExpiresAt})
			}
		}
		for id, t := range state.Tasks {
			d := state.Deliveries[id]
			result.Tasks = append(result.Tasks, r.describeDelivery(state, id, t.State, d))
		}
		return nil
	})
	sort.Slice(result.Tasks, func(i, j int) bool { return result.Tasks[i].ID < result.Tasks[j].ID })
	sort.Slice(result.Approvals, func(i, j int) bool { return result.Approvals[i].Expires.Before(result.Approvals[j].Expires) })
	return result, err
}

func (r *Runtime) describeDelivery(state *installationState, id, status string, d delivery) TaskStatus {
	view := TaskStatus{ID: id, State: status, Delivery: d.State, DuplicateRisk: d.DuplicateRisk}
	if r.status == connected && r.proactiveLimit() > 0 && d.State == "unknown" &&
		state.authorized(d.Scope) && state.Binding.Eligible && !d.ManualSpent &&
		time.Now().Before(d.Expires) && d.Content != "" {
		view.Resend = &ResendView{Final: d.Final, Part: d.AcceptedParts + 1, Destination: state.Binding.User}
	}
	return view
}

func (r *Runtime) BeginPairing(ctx context.Context) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.status != connected || r.generation == "" || !r.config.FreshnessVerified {
		return "", errPairing
	}
	err := r.store.view(ctx, func(state *installationState) error {
		if !state.Enabled || state.Binding != nil {
			return errPairing
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	var code string
	r.pairing, code = newChallenge(time.Now())
	return code, nil
}

func (r *Runtime) Confirm(ctx context.Context, expected Candidate) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.pairing == nil || r.status != connected {
		return errPairing
	}
	now := time.Now()
	owner, err := r.pairing.confirm(now, candidate{
		ID: expected.ID, Bot: expected.Bot, User: expected.User,
		Organization: expected.Organization, Generation: r.generation,
	}, r.generation, r.config.FreshnessVerified)
	if err != nil {
		return err
	}
	r.pairing = nil
	return r.store.bind(ctx, owner, now)
}

func (r *Runtime) Control(ctx context.Context, action, id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	err := r.store.update(ctx, func(state *installationState) error {
		switch action {
		case "unpair":
			state.Binding = nil
			state.Epoch = randomToken()
			fallthrough
		case "clear":
			if state.Binding != nil {
				state.Binding.factory, state.Binding.completions = nil, nil
			}
			state.Turns = nil
			clear(state.Tasks)
			clear(state.Deliveries)
			state.purgeAsks("")
			clear(state.Approvals)
		case "stop":
			t, ok := state.Tasks[id]
			if !ok || !state.authorized(t.Scope) {
				for key, run := range state.Jobs {
					if run.ID == id && state.authorized(run.Scope) {
						run.State = "stopped"
						state.Jobs[key] = run
						delete(state.Deliveries, id)
						return nil
					}
				}
				return errScope
			}
			delete(state.Approvals, t.Approval)
			t.Text, t.State = "", "stopped"
			state.Tasks[id] = t
			delete(state.Deliveries, id)
			delete(state.Deliveries, id+":status")
			delete(state.Deliveries, id+":approval")
			state.purgeAsks(id)
		default:
			return errors.New("invalid WeCom control")
		}
		return nil
	}, nil)
	if err != nil {
		return err
	}
	r.pairing = nil
	if action == "clear" || action == "unpair" {
		r.resetNotices()
	}
	for taskID, cancel := range r.active {
		if action != "stop" || id == taskID {
			cancel()
		}
	}
	return nil
}

func HasState(root string) bool {
	for _, name := range []string{"wecom.json", "wecom.revision"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, os.ErrNotExist) {
			return true
		}
	}
	return false
}

func (r *Runtime) proactiveLimit() int {
	if !r.config.FreshnessVerified || r.config.ProactiveLimit < 64 || r.config.ProactiveLimit > 20480 {
		return 0
	}
	return r.config.ProactiveLimit
}

func (r *Runtime) Resend(ctx context.Context, task, final string, part int) error {
	r.mu.Lock()
	generation := r.generation
	ready := r.status == connected && generation != "" && r.proactiveLimit() > 0
	r.mu.Unlock()
	if !ready {
		return errScope
	}
	ctx, cancel := context.WithTimeout(ctx, ackBudget)
	defer cancel()
	request := resendRequest{ctx: ctx, task: task, generation: generation, retry: resend{final: final, part: part}, result: make(chan error, 1)}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case r.manual <- request:
	}
	return <-request.result
}

// StartAction fences the actual process start or synchronous host operation.
func (r *Runtime) StartAction(ctx context.Context, request Request, start func() error) error {
	return r.store.access(ctx, func(state *installationState) error {
		t, ok := state.Tasks[request.ID]
		if !ok || t.Side || t.State != "running" || !state.authorized(t.Scope) ||
			state.conversation(t) != request.Conversation || !time.Now().Before(t.Created.Add(time.Hour)) {
			return errScope
		}
		return nil
	}, start, false)
}

func (r *Runtime) DelayedDeliveryAvailable() bool { return r.proactiveLimit() > 0 }

func (r *Runtime) Reconnect(ctx context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if ctx.Err() != nil || (r.status != displaced && r.status != rejected) {
		return errScope
	}
	select {
	case r.reconnect <- struct{}{}:
		return nil
	default:
		return errScope
	}
}

func (r *Runtime) Disable(ctx context.Context, unpair bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.store.setEnabled(ctx, false, unpair); err != nil {
		return err
	}
	r.resetNotices()
	r.blocked = true
	r.status, r.generation, r.pairing = disabled, "", nil
	if r.stopSession != nil {
		r.stopSession()
	}
	for _, cancel := range r.active {
		cancel()
	}
	return nil
}
