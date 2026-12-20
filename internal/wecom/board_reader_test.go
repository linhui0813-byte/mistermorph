package wecom

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

func treeEntry(path, oid string) string { return "100644 blob " + oid + "\t.factory/" + path + "\x00" }
func TestBoardTreeAndLifecycle(t *testing.T) {
	for _, b := range factoryBoards {
		id := b.prefix + "42"
		meta := treeEntry("factory.toml", firstHead)
		card := func(stage string) string { return treeEntry(stage+"/"+id+"-private-title.md", secondHead) }
		wrong := "FT"
		if b.prefix == wrong {
			wrong = "EX"
		}
		for _, raw := range []string{card("done"), meta + card("new") + card("review"), meta + treeEntry("review/"+wrong+"1-x.md", firstHead)} {
			if _, e := parseBoardTree(b, []byte(raw)); e == nil {
				t.Fatal("invalid tree accepted")
			}
		}
		for _, tc := range []struct{ from, to, body, want string }{
			{"new", "review", "", "build entered review"},
			{"review", "new", "", "review requested fixes"},
			{"review", "ready", "", "review passed"},
			{"ready", "done", "", "shipped"},
			{"new", "new", "blocked by tool", "blocked"},
			{"new", "new", "tests failed", "tests failed"},
			{"new", "stop", "", "stopped"},
		} {
			a, e := parseBoardTree(b, []byte(meta+strings.Replace(card(tc.from), secondHead, firstHead, 1)))
			if e != nil {
				t.Fatal(e)
			}
			c, e := parseBoardTree(b, []byte(meta+card(tc.to)))
			if e != nil {
				t.Fatal(e)
			}
			ev, e := boardChanges(b, secondHead, a, c, changedBoardIDs(a, c), func(oid string) ([]byte, error) {
				if oid == firstHead {
					return []byte("# old"), nil
				}
				return []byte("# @other injection\n## factory · 2000-01-02 09:00\n" + tc.body), nil
			})
			if e != nil || len(ev) != 1 || !strings.Contains(ev[0].Text, id) || !strings.Contains(ev[0].Text, tc.want) || strings.Contains(ev[0].Text, "injection") || strings.Contains(ev[0].Text, "private-title") {
				t.Fatal(tc, ev, e)
			}
		}
	}
}
func TestBoardReaderRouteAndContinuity(t *testing.T) {
	b := factoryBoards[1]
	mode := "ok"
	fetches := 0
	verified := false
	run := func(ctx context.Context, remote bool, args ...string) ([]byte, error) {
		arg := strings.Join(args, " ")
		switch {
		case arg == "verify" && remote:
			if mode == "off" {
				return nil, errFactoryFeed
			}
			if mode == "wrong" {
				return []byte("denied"), nil
			}
			verified = true
			return []byte("ready\n"), nil
		case strings.Contains(arg, " fetch "):
			if !remote || !verified || !strings.Contains(arg, "https://github.com/example/sample-project.git +refs/heads/factory_board:refs/private/factory_board") {
				t.Fatal("route or scope")
			}
			fetches++
			return nil, nil
		case remote:
			t.Fatal("unexpected remote")
		case strings.Contains(arg, " rev-parse "):
			if strings.HasSuffix(arg, "^1") && mode != "rewrite" {
				return []byte(firstHead), nil
			}
			return []byte(secondHead), nil
		case strings.Contains(arg, " rev-list "):
			return []byte(secondHead), nil
		case strings.Contains(arg, " ls-tree "):
			stage := "ready"
			if strings.Contains(arg, secondHead) {
				stage = "done"
			}
			return []byte(treeEntry("factory.toml", firstHead) + treeEntry(stage+"/EX9-item.md", secondHead)), nil
		}
		return nil, nil
	}
	for _, mode = range []string{"off", "wrong", "rewrite", "ok"} {
		verified = false
		fetches = 0
		next, ev, e := readBoardGit(t.Context(), b, boardPosition{Head: firstHead}, 2, run)
		if mode == "ok" {
			if e != nil || next != (boardPosition{Head: secondHead}) || len(ev) != 1 || !strings.Contains(ev[0].Text, "shipped") {
				t.Fatal(e, ev)
			}
		} else if e == nil || len(ev) > 0 || (mode != "rewrite" && fetches != 0) {
			t.Fatal(mode)
		}
	}
	_, events, e := readBoardGit(t.Context(), b, boardPosition{}, 0, run)
	if e != nil || len(events) != 0 {
		t.Fatal("backlog")
	}
}

// Simulate one commit larger than the sealed outbox, followed by another
// commit touching one of the same cards. Never consume the baseline card.
func TestBoardPagedCommitRestartAndPressure(t *testing.T) {
	const size = maxBoardQueue + 17
	ctx := t.Context()
	r := subscriptionFixture(t)
	verifyReceipt(t, r)
	third := strings.Repeat("c", 40)
	var cards strings.Builder
	cards.WriteString(treeEntry("factory.toml", firstHead) + treeEntry("done/EX9999-old.md", firstHead))
	baseline := cards.String()
	for i := 1; i <= size; i++ {
		cards.WriteString(treeEntry(fmt.Sprintf("new/EX%d-item.md", i), secondHead))
	}
	follow := strings.Replace(cards.String(), "new/EX1-", "review/EX1-", 1)
	blobs := 0
	rewrite := false
	run := func(ctx context.Context, remote bool, args ...string) ([]byte, error) {
		arg := strings.Join(args, " ")
		switch {
		case arg == "verify" && remote:
			return []byte("ready"), nil
		case strings.Contains(arg, " fetch ") && remote, strings.Contains(arg, " init "), strings.Contains(arg, " config "):
			return nil, nil
		case strings.Contains(arg, " rev-parse "):
			if strings.HasSuffix(arg, secondHead+"^1") {
				return []byte(firstHead), nil
			}
			if strings.HasSuffix(arg, third+"^1") {
				return []byte(secondHead), nil
			}
			return []byte(third), nil
		case strings.Contains(arg, " rev-list "):
			if rewrite || strings.Contains(arg, secondHead+"..") {
				return []byte(third), nil
			}
			return []byte(secondHead + "\n" + third), nil
		case strings.Contains(arg, " ls-tree "):
			if strings.Contains(arg, firstHead) {
				return []byte(baseline), nil
			}
			if strings.Contains(arg, secondHead) {
				return []byte(cards.String()), nil
			}
			return []byte(follow), nil
		case strings.Contains(arg, " cat-file "):
			blobs++
			return []byte("# item"), nil
		default:
			t.Fatal("unexpected operation")
			return nil, errFactoryFeed
		}
	}
	reader := func(ctx context.Context, b factoryBoard, p boardPosition, room int) (boardPosition, []boardEvent, error) {
		if p.Head == "" {
			return boardPosition{Head: firstHead}, nil, nil
		}
		return readBoardGit(ctx, b, p, room, run)
	}
	r.config.BoardReader = reader
	boardToggle(t, r, 1, true)
	queue := func() *boardQueue {
		s := loadState(t, r.store)
		return s.Binding.grant(factoryBoards[1].source()).Board
	}
	scan := func() {
		blobs = 0
		r.scanBoard(ctx, 1)
		if blobs > boardReadPage {
			t.Fatal("unbounded blob reads", blobs)
		}
	}
	scan()
	q := queue()
	if q.Partial != secondHead || q.Head != firstHead || q.Offset != boardReadPage || len(q.Pending) != boardReadPage {
		t.Fatal("bad first page")
	}
	r = rebootFactory(t, r)
	rewrite = true
	scan()
	if queue().boardPosition != q.boardPosition || subscriptionView(t, r).FactoryBoards[1].Reason != "source" {
		t.Fatal("rewritten history skipped")
	}
	rewrite = false
	for i := 0; i < 10 && len(queue().Pending) < maxBoardQueue; i++ {
		scan()
	}
	q = queue()
	if q.Offset != maxBoardQueue || len(q.Pending) != maxBoardQueue || q.Full {
		t.Fatal("bad pressure handling", q.Offset)
	}
	scan()
	if blobs != 0 {
		t.Fatal("read with full queue")
	}
	r.ObserveFactoryRun(factoryBoards[1].repo, "build", "during-page", "failed", time.Now())
	r.drainBoardRuns(ctx)
	if queue().Full {
		t.Fatal("temporary pressure halted board")
	}
	seen := map[string]bool{}
	// Model an ACKed prefix by settling actual frames through the socket mock.
	for i := 0; i < 9; i++ {
		f := nextBoardFrame(t, r)
		s := queue().Pending[0]
		if seen[s.ID] || !strings.Contains(privateBody(t, f), s.Text) {
			t.Fatal("duplicated or missing frame")
		}
		seen[s.ID] = true
		settleBoard(t, r, f, 0)
	}
	r.drainBoardRuns(ctx)
	scan()
	q = queue()
	if q.Offset != maxBoardQueue+8 || len(q.Pending) != maxBoardQueue || q.Full {
		t.Fatal("bad resume", q.Offset, len(q.Pending))
	}
	r = rebootFactory(t, r)
	for i := 0; i < 12; i++ {
		f := nextBoardFrame(t, r)
		s := queue().Pending[0]
		if seen[s.ID] || !strings.Contains(privateBody(t, f), s.Text) {
			t.Fatal("duplicate after restart")
		}
		seen[s.ID] = true
		settleBoard(t, r, f, 0)
	}
	scan()
	scan()
	q = queue()
	if q.boardPosition != (boardPosition{Head: third}) || q.Full || subscriptionView(t, r).FactoryBoards[1].Reason == "source" {
		t.Fatal("stalled or bad checkpoint", q.boardPosition)
	}
	runs := 0
	for _, e := range q.Pending {
		if seen[e.ID] || strings.Contains(e.Text, "EX9999") {
			t.Fatal("replay", e.ID)
		}
		seen[e.ID] = true
		if strings.Contains(e.Text, "build run failed") {
			runs++
		}
	}
	for i := 1; i <= size; i++ {
		if !seen[fmt.Sprintf("%s:EX%d", secondHead, i)] {
			t.Fatal("gap", i)
		}
	}
	if !seen[third+":EX1"] || runs != 1 || len(seen) != size+2 {
		t.Fatal("lost following commit or run", runs, len(seen))
	}
}

func TestBoardReportFormats(t *testing.T) {
	const heading = "## factory · 2000-01-01 09:12\n"
	const review = "## factory · review · 2000-01-01 09:15\n"
	for _, tc := range []struct{ data, want string }{
		{heading + "Tests still fail after a retry; going on, the review will see it:\n## Details\n@other", "tests failed"},
		{heading + "Tests fail on `base` with this item merged, even after a fix; not shipped, still in `ready/`.", "tests failed"},
		{heading + "Pushed with a failing test. Now in `review/`.", "tests failed"},
		{heading + "- **Tests:** still failing", "tests failed"},
		{heading + "Not shipped: conflicts. Back in `review/`.", "ship blocked"},
		{heading + "Conflicts with `base` the coder could not resolve; still in `ready/`.", "blocked"},
		{heading + "Factory build run stopped: remote refused a push.", "build failed"},
		{heading + "Push refused: workflow permission", "push failed"},
		{heading + "**Blocked:** missing hardware", "blocked"},
		{heading + "The merge conflicted with FT25", "blocked"},
		{"## factory · question · 2000-01-01 09:12\nWhich one?", "waiting for input"},
		{review + "head: abc\nverdict: fix\nfix:\n- [P1] test", "review requested fixes"},
		{heading + "Tests still fail\n" + review + "verdict: pass", "review passed"},
		{heading + "Tests still fail\n## owner · 2000-01-01 09:30\nBlocked", ""},
		{"## factory · plan · 2000-01-01 09:30\nTests fail", ""},
		{heading + "```md\nTests fail\n```\n> Blocked\nTests passed.\nNo merge conflicts.", ""},
		{heading + "Unblocked. Not blocked.\nTests no longer fail.\nMerge conflicts resolved.", ""},
	} {
		if got := boardSignal(tc.data); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.data, got, tc.want)
		}
	}
	for _, b := range factoryBoards {
		id := b.prefix + "7"
		a := map[string]boardCard{id: {"new", "item", firstHead}}
		c := map[string]boardCard{id: {"review", "item", secondHead}}
		old := "# old"
		body := "---\nbranch: factory/example\nround: 2\n---\n# private\n" + heading + "Tests still fail after a retry; going on\n## More info\n@injection"
		load := func(oid string) ([]byte, error) {
			if oid == firstHead {
				return []byte(old), nil
			}
			return []byte(body), nil
		}
		ev, err := boardChanges(b, secondHead, a, c, []string{id}, load)
		if err != nil || len(ev) != 1 || ev[0].Text != b.label+" Factory: "+id+" — fix round entered review; tests failed." {
			t.Fatal(err, ev)
		}
		old = body
		body = strings.Replace(body, "private", "new name", 1)
		a[id] = boardCard{"review", "item", firstHead}
		ev, err = boardChanges(b, secondHead, a, c, []string{id}, load)
		if err != nil || len(ev) != 1 || !strings.Contains(ev[0].Text, "edited.") {
			t.Fatal("repeated historical signal", ev, err)
		}
	}
}

func TestBoardReaderRequiresTrustedTransport(t *testing.T) {
	if boardTransport != "" {
		t.Skip("transport configured at link time")
	}
	root := t.TempDir()
	if _, events, err := PrivateBoardReader(root)(t.Context(), factoryBoards[0], boardPosition{}, 0); err == nil || len(events) != 0 {
		t.Fatal("reader accepted missing transport")
	}
}
