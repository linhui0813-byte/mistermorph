package wecom

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"testing"
	"time"
)

// Only test binaries include the synthetic second board. Never fetch it.
func init() {
	factoryBoards = append(factoryBoards, factoryBoard{"example/sample-project", "Sample Project", "EX"})
}

var firstHead = strings.Repeat("a", 40)
var secondHead = strings.Repeat("b", 40)

func subscriptionFixture(t *testing.T) *Runtime {
	t.Helper()
	r, _ := factoryRuntime(t)
	r.config.BoardReader = func(ctx context.Context, b factoryBoard, prev boardPosition, room int) (boardPosition, []boardEvent, error) {
		switch prev.Head {
		case "":
			return boardPosition{Head: firstHead}, nil, nil
		case firstHead:
			return boardPosition{Head: secondHead}, []boardEvent{{secondHead + ":1", b.label + " Factory: " + b.prefix + "1 — shipped."}}, nil
		default:
			return prev, nil, nil
		}
	}
	return r
}
func subscriptionView(t *testing.T, r *Runtime) Status {
	t.Helper()
	s, e := r.View(t.Context())
	if e != nil || s.DeliveryCheck == nil || len(s.FactoryBoards) != len(factoryBoards) {
		t.Fatal("missing choices", e)
	}
	return s
}
func privateBody(t *testing.T, f frame) string {
	t.Helper()
	var b struct {
		ChatID   string `json:"chatid"`
		ChatType int    `json:"chat_type"`
		MsgType  string `json:"msgtype"`
		Markdown struct{ Content string }
	}
	if f.Command != send || json.Unmarshal(f.Body, &b) != nil || b.ChatID != "owner" || b.ChatType != 1 || b.MsgType != "markdown" {
		t.Fatal("not strictly private")
	}
	return b.Markdown.Content
}
func settleBoard(t *testing.T, r *Runtime, f frame, code int) {
	t.Helper()
	ack := command(send, f.Headers.RequestID, nil)
	ack.Code = &code
	if e := r.store.settle(t.Context(), r.generation, ack, time.Now()); e != nil {
		t.Fatal("ack", e)
	}
}
func verifyReceipt(t *testing.T, r *Runtime) {
	t.Helper()
	ctx := t.Context()
	a := subscriptionView(t, r)
	if a.DeliveryCheck.State != "test" || r.CheckPrivateDelivery(ctx, a.DeliveryCheck.Revision, "", false) != nil {
		t.Fatal("cannot request check")
	}
	if r.CheckPrivateDelivery(ctx, a.DeliveryCheck.Revision, "", false) == nil {
		t.Fatal("duplicate test request")
	}
	f := noticeWire(t, r, nil)
	msg := privateBody(t, f)
	code := regexp.MustCompile(`\b[0-9]{6}\b`).FindString(msg)
	if len(code) != 6 || strings.Contains(msg, "Factory") || noticeWire(t, r, nil).Command != "" {
		t.Fatal("bad challenge")
	}
	waiting := subscriptionView(t, r)
	if waiting.DeliveryCheck.State != "awaiting" || r.CheckPrivateDelivery(ctx, waiting.DeliveryCheck.Revision, code, true) == nil {
		t.Fatal("unacknowledged test")
	}
	settleBoard(t, r, f, 0)
	a = subscriptionView(t, r)
	if a.DeliveryCheck.State != "confirm" || a.FactoryBoards[0].Enabled || a.FactoryBoards[1].Enabled || a.TaskAlerts.Enabled {
		t.Fatal("ACK alone enabled alerts")
	}
	bad := "111111"
	if bad == code {
		bad = "222222"
	}
	if r.CheckPrivateDelivery(ctx, a.DeliveryCheck.Revision, bad, true) == nil {
		t.Fatal("invalid code")
	}
	a = subscriptionView(t, r)
	if r.CheckPrivateDelivery(ctx, a.DeliveryCheck.Revision, code, true) != nil {
		t.Fatal("receipt rejected")
	}
	if v := subscriptionView(t, r); v.DeliveryCheck.State != "verified" || v.FactoryBoards[0].Enabled || v.FactoryBoards[1].Enabled || v.TaskAlerts.Enabled || v.JobTarget != "" || r.proactiveLimit() != 0 {
		t.Fatal("expanded scope")
	}
}
func boardToggle(t *testing.T, r *Runtime, i int, on bool) {
	t.Helper()
	a := subscriptionView(t, r).FactoryBoards[i]
	if err := r.SetBoardAlerts(t.Context(), a.Repo, a.Revision, on); err != nil {
		t.Fatal("board consent", a, err)
	}
}
func nextBoardFrame(t *testing.T, r *Runtime) frame {
	t.Helper()
	r.nextSend = time.Time{}
	r.drainBoardRuns(t.Context())
	return noticeWire(t, r, nil)
}
func TestBoardSharedVerificationAndFences(t *testing.T) {
	r := subscriptionFixture(t)
	ctx := t.Context()
	r.config.FactoryLimit = 0
	v := subscriptionView(t, r)
	if v.DeliveryCheck.State != "transport" || r.CheckPrivateDelivery(ctx, v.DeliveryCheck.Revision, "", false) == nil || noticeWire(t, r, nil).Command != "" {
		t.Fatal("unset limit permitted")
	}
	r.config.FactoryLimit = 512
	v = subscriptionView(t, r)
	a := v.FactoryBoards[0]
	if r.SetBoardAlerts(ctx, a.Repo, a.Revision, true) == nil {
		t.Fatal("no proof")
	}
	verifyReceipt(t, r)
	v = subscriptionView(t, r)
	a = v.FactoryBoards[0]
	for _, repo := range []string{"quailyquaily/mistermorph", "example/other", v.FactoryBoards[1].Repo} {
		if r.SetBoardAlerts(ctx, repo, a.Revision, true) == nil {
			t.Fatal("wrong board")
		}
	}
	boardToggle(t, r, 0, true)
	r = rebootFactory(t, r)
	if !subscriptionView(t, r).FactoryBoards[0].Enabled || subscriptionView(t, r).FactoryBoards[1].Enabled {
		t.Fatal("consent leaked")
	}
	boardToggle(t, r, 1, true)
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("baseline replay")
	}
	r.scanBoard(ctx, 0)
	r.scanBoard(ctx, 1)
	r.scanBoard(ctx, 1)
	f := nextBoardFrame(t, r)
	if !strings.Contains(privateBody(t, f), "MisterMorph Factory: FT1") {
		t.Fatal("wrong board")
	}
	ref := noticeContent(t, f, "FT1")
	settleBoard(t, r, f, 0)
	r = rebootFactory(t, r)
	r.scanBoard(ctx, 0)
	r.scanBoard(ctx, 1)
	f = nextBoardFrame(t, r)
	if !strings.Contains(privateBody(t, f), "Sample Project Factory: EX1") || noticeContent(t, f, "EX1") == ref {
		t.Fatal("crossed identities")
	}
	settleBoard(t, r, f, 0)
	r = rebootFactory(t, r)
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("replay")
	}
	s := loadState(t, r.store)
	if q := s.noticeReply("what changed in factory", "g", "req", time.Now()); q == nil || q.content != clarifyNotice {
		t.Fatal("ambiguous context")
	}
	boardToggle(t, r, 0, false)
	r = rebootFactory(t, r)
	v = subscriptionView(t, r)
	if v.FactoryBoards[0].Enabled || !v.FactoryBoards[1].Enabled || v.TaskAlerts.Enabled {
		t.Fatal("independent revoke")
	}
	if r.Control(ctx, "clear", "") != nil {
		t.Fatal("clear")
	}
	v = subscriptionView(t, r)
	if v.DeliveryCheck.State == "verified" || v.FactoryBoards[1].Enabled {
		t.Fatal("clear retained grant")
	}
}
func TestBoardNoProbeReplayOrTransfer(t *testing.T) {
	r := subscriptionFixture(t)
	ctx := t.Context()
	v := subscriptionView(t, r)
	if r.CheckPrivateDelivery(ctx, v.DeliveryCheck.Revision, "", false) != nil {
		t.Fatal("check")
	}
	f := noticeWire(t, r, nil)
	privateBody(t, f)
	settleBoard(t, r, f, 1)
	r = rebootFactory(t, r)
	if subscriptionView(t, r).DeliveryCheck.State != "rejected" || noticeWire(t, r, nil).Command != "" {
		t.Fatal("replayed rejected test")
	}
	r = subscriptionFixture(t)
	verifyReceipt(t, r)
	boardToggle(t, r, 0, true)
	r.scanBoard(ctx, 0)
	old := subscriptionView(t, r)
	if r.Control(ctx, "unpair", "") != nil || r.store.bind(ctx, candidate{Bot: r.config.Bot, User: "different"}, time.Now()) != nil || r.SetBoardAlerts(ctx, old.FactoryBoards[1].Repo, old.FactoryBoards[1].Revision, true) == nil || nextBoardFrame(t, r).Command != "" {
		t.Fatal("transferred grant")
	}
	r = subscriptionFixture(t)
	verifyReceipt(t, r)
	r.config.FactoryLimit = 1024
	r = rebootFactory(t, r)
	if subscriptionView(t, r).DeliveryCheck.State != "test" {
		t.Fatal("limit changed")
	}
}
func TestBoardRunFilterAndRecovery(t *testing.T) {
	r := subscriptionFixture(t)
	verifyReceipt(t, r)
	before := time.Now()
	boardToggle(t, r, 1, true)
	repo := factoryBoards[1].repo
	r.ObserveFactoryRun(repo, "build", "old", "started", before)
	r.ObserveFactoryRun(factoryRepo, "build", "wrong", "started", time.Now())
	r.ObserveFactoryRun("quailyquaily/mistermorph", "build", "other", "started", time.Now())
	r.ObserveFactoryRun(repo, "clean", "unrelated", "finished", time.Now())
	r.ObserveFactoryRun(repo, "build", "x", "raw injection", time.Now())
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("wrong source")
	}
	now := time.Now()
	for _, action := range []string{"build", "review", "ship"} {
		for range 2 {
			r.ObserveFactoryRun(repo, action, "test", "failed", now)
		}
	}
	for _, action := range []string{"build", "review", "ship"} {
		f := nextBoardFrame(t, r)
		if !strings.Contains(privateBody(t, f), action+" run failed") {
			t.Fatal(action)
		}
		settleBoard(t, r, f, 0)
	}
	r = rebootFactory(t, r)
	r.ObserveFactoryRun(repo, "review", "test", "failed", now)
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("repeated run")
	}
	r.scanBoard(t.Context(), 1)
	f := nextBoardFrame(t, r)
	privateBody(t, f)
	r = rebootFactory(t, r)
	if nextBoardFrame(t, r).Command != "" || subscriptionView(t, r).FactoryBoards[1].Reason != "uncertain" {
		t.Fatal("uncertain redelivery")
	}
}
func TestBoardScanFences(t *testing.T) {
	r := subscriptionFixture(t)
	verifyReceipt(t, r)
	boardToggle(t, r, 1, true)
	reader := r.config.BoardReader
	r.config.BoardReader = func(ctx context.Context, b factoryBoard, prev boardPosition, room int) (boardPosition, []boardEvent, error) {
		boardToggle(t, r, 1, false)
		return reader(ctx, b, prev, room)
	}
	r.scanBoard(t.Context(), 1)
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("revoked while reading")
	}
	r.config.BoardReader = reader
	boardToggle(t, r, 1, true)
	r.scanBoard(t.Context(), 1)
	r.config.FactoryCheck = func(context.Context, string) bool { return false }
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("guard bypass")
	}
}

func TestBoardLegacyAndCheckBoundaries(t *testing.T) {
	r, db := factoryRuntime(t)
	toggleFactory(t, r, true)
	appendFactoryBatch(t, db, 1, testChange)
	r.config.BoardReader = subscriptionFixture(t).config.BoardReader
	r = rebootFactory(t, r)
	ctx := t.Context()
	verifyReceipt(t, r)
	v := subscriptionView(t, r)
	if v.Factory == nil || !v.Factory.Enabled || v.FactoryBoards[0].Reason != "legacy" || factoryStep(t, r, nil).Command != "" {
		t.Fatal("legacy feed exposed")
	}
	if r.SetBoardAlerts(ctx, v.FactoryBoards[0].Repo, v.FactoryBoards[0].Revision, true) == nil || r.SetFactoryAlerts(ctx, v.Factory.Revision, false) != nil {
		t.Fatal("legacy grant isolation")
	}
	boardToggle(t, r, 0, true)
	boardToggle(t, r, 0, false)
	r = rebootFactory(t, r)
	v = subscriptionView(t, r)
	if v.DeliveryCheck.State != "verified" || v.Factory != nil || nextBoardFrame(t, r).Command != "" {
		t.Fatal("lost proof or replayed retired data")
	}
	r = subscriptionFixture(t)
	v = subscriptionView(t, r)
	if r.CheckPrivateDelivery(ctx, v.DeliveryCheck.Revision, "", false) != nil {
		t.Fatal("request")
	}
	r.PauseNotices()
	if noticeWire(t, r, nil).Command != "" {
		t.Fatal("policy changed before probe")
	}
}

func TestBoardProbeUnsentAndUncertain(t *testing.T) {
	for _, mode := range []string{"not-written", "guard", "expired", "disconnect", "no-tick", "canceled", "ambiguous", "lost-ack"} {
		t.Run(mode, func(t *testing.T) {
			r := subscriptionFixture(t)
			start := subscriptionView(t, r).DeliveryCheck
			ctx := t.Context()
			if r.CheckPrivateDelivery(ctx, start.Revision, "", false) != nil {
				t.Fatal("request")
			}
			old := r.probe.request
			if subscriptionView(t, r).DeliveryCheck.State != "awaiting" {
				t.Fatal("lost reservation")
			}
			var f frame
			switch mode {
			case "not-written":
				f = noticeWire(t, r, errNotWritten)
			case "guard":
				check := r.config.FactoryCheck
				r.config.FactoryCheck = func(context.Context, string) bool { return false }
				f = noticeWire(t, r, nil)
				r.config.FactoryCheck = check
			case "expired":
				r.probe.expires = time.Now().Add(-time.Second)
				f = noticeWire(t, r, nil)
			case "disconnect":
				r.reportConnection(reconnecting)
				r.status, r.generation = connected, randomToken()
			case "no-tick":
				r = rebootFactory(t, r)
			case "canceled":
				gone, cancel := context.WithCancel(ctx)
				cancel()
				r.writeProbe(gone, r.generation, func(frame) error { t.Fatal("canceled write"); return nil })
			case "ambiguous":
				f = noticeWire(t, r, context.DeadlineExceeded)
			case "lost-ack":
				f = noticeWire(t, r, nil)
			}
			if mode == "ambiguous" || mode == "lost-ack" {
				privateBody(t, f)
				r = rebootFactory(t, r)
				v := subscriptionView(t, r).DeliveryCheck
				if v.State != "uncertain" || r.CheckPrivateDelivery(ctx, v.Revision, "", false) == nil || noticeWire(t, r, nil).Command != "" {
					t.Fatal("uncertain write repeated", v.State)
				}
				return
			}
			if mode != "not-written" && f.Command != "" {
				t.Fatal("unexpected write")
			}
			v := subscriptionView(t, r).DeliveryCheck
			if v.State != "test" || v.Revision == start.Revision || noticeWire(t, r, nil).Command != "" {
				t.Fatal("stuck, stale or automatic retry", v.State)
			}
			code := 0
			ack := command(send, old, nil)
			ack.Code = &code
			if r.store.settle(ctx, r.generation, ack, time.Now()) == nil {
				t.Fatal("accepted unsent probe")
			}
			if r.CheckPrivateDelivery(ctx, start.Revision, "", false) == nil {
				t.Fatal("stale request")
			}
			verifyReceipt(t, r)
		})
	}
}

func TestBoardRunIDsAreBoardSpecificAndBounded(t *testing.T) {
	r := subscriptionFixture(t)
	verifyReceipt(t, r)
	boardToggle(t, r, 1, true)
	repo := factoryBoards[1].repo
	for _, items := range [][]string{{"EX1", "FT2"}, {"EX0"}, {"EX01"}, {"EX1", "EX1"}, {"EX1 @other"}, {"0001"}, {"EX1\n"}} {
		r.ObserveFactoryRun(repo, "ship", "bad", "started", time.Now(), items...)
	}
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("wrong board or unsafe selection")
	}
	items := []string{"EX1234567890", "EX2", "EX3", "EX4", "EX5", "EX6", "EX7"}
	at := time.Now()
	for range 2 {
		r.ObserveFactoryRun(repo, "ship", "canvas", "failed", at, items...)
	}
	f := nextBoardFrame(t, r)
	text := privateBody(t, f)
	if !strings.Contains(text, "EX1234567890, EX2, EX3, EX4, EX5, EX6 +1 more — ship run failed.") || len(text) > 256 {
		t.Fatal(text)
	}
	settleBoard(t, r, f, 0)
	if nextBoardFrame(t, r).Command != "" {
		t.Fatal("duplicate")
	}
}
