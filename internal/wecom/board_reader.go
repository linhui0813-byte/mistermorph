package wecom

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// One bounded read-only poller per subscribed board. Independent
// caches never touch the plugin, a worktree or the retired SQLite feed.
type BoardReader func(context.Context, factoryBoard, boardPosition, int) (boardPosition, []boardEvent, error)

// Head is the last fully consumed commit. Partial pins its first-parent
// successor while Offset counts sorted card IDs already put in the outbox.
// A changed successor must never reuse an offset from another history.
type boardPosition struct {
	Head    string
	Partial string `json:",omitempty"`
	Offset  int    `json:",omitempty"`
}

func (p boardPosition) valid() bool {
	return boardSHA.MatchString(p.Head) && ((p.Partial == "" && p.Offset == 0) || (p.Offset > 0 && p.Partial != p.Head && boardSHA.MatchString(p.Partial)))
}

// Bound expensive blob reads even for a very large, mostly empty outbox.
const boardReadPage = 48

func (r *Runtime) watchBoards(ctx context.Context) {
	for i := range factoryBoards {
		r.workers.Add(1)
		go func() {
			defer r.workers.Done()
			for ctx.Err() == nil {
				r.scanBoard(ctx, i)
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Minute):
				}
			}
		}()
	}
}
func (r *Runtime) scanBoard(ctx context.Context, i int) {
	w := &r.boards[i]
	if w.inbox.Load() == nil {
		return
	}
	b := factoryBoards[i]
	var grant string
	var pos boardPosition
	var space int
	r.mu.Lock()
	err := r.store.view(ctx, func(s *installationState) error {
		g := s.Binding.grant(b.source())
		if g == nil || r.noticePrerequisite(s) != "ready" || g.Board.Full || g.Rejected {
			return errScope
		}
		grant, pos, space = g.ID, g.Board.boardPosition, maxBoardQueue-len(g.Board.Pending)
		return nil
	})
	r.mu.Unlock()
	if err != nil || space == 0 {
		return
	}
	read, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	next, events, err := r.config.BoardReader(read, b, pos, space)
	r.mu.Lock()
	defer r.mu.Unlock()
	if box := w.inbox.Load(); box == nil || box.grant != grant || ctx.Err() != nil {
		return
	}
	if err != nil || read.Err() != nil || !next.valid() || len(events) > space || (next == pos && len(events) != 0) {
		w.problem = "source"
		return
	}
	if w.problem == "source" {
		w.problem = ""
	}
	if next == pos {
		return
	}
	_ = r.store.update(ctx, func(s *installationState) error {
		g := s.Binding.grant(b.source())
		if g == nil || g.ID != grant || g.Board.boardPosition != pos || r.noticePrerequisite(s) != "ready" || g.Board.Full || len(g.Board.Pending)+len(events) > maxBoardQueue {
			return errScope
		}
		// Atomic high-water mark and outbox, including empty/non-card commits.
		g.Board.boardPosition = next
		g.Board.Pending = append(g.Board.Pending, events...)
		return nil
	}, nil)
}

type boardCommand func(context.Context, bool, ...string) ([]byte, error)

// A trusted build can set this to an absolute transport executable with -X.
// Its verify subcommand must report "ready" and the same executable must
// enforce that policy when launching Git. Never fall back to direct access.
var boardTransport string

// PrivateBoardReader reads a closed catalog with one cache per board.
// No shell interpolation, fallback, redirects, inherited git remotes, hooks,
// lazy fetches or working-tree checkout. Never return raw command output on error.
func PrivateBoardReader(cache string) BoardReader {
	locks := make([]chan struct{}, len(factoryBoards))
	for i := range locks {
		locks[i] = make(chan struct{}, 1)
	}
	return func(ctx context.Context, b factoryBoard, pos boardPosition, room int) (boardPosition, []boardEvent, error) {
		i := boardIndex(b.repo)
		if i < 0 || b != factoryBoards[i] || !filepath.IsAbs(cache) || !filepath.IsAbs(boardTransport) {
			return boardPosition{}, nil, errFactoryFeed
		}
		select {
		case locks[i] <- struct{}{}:
			defer func() { <-locks[i] }()
		case <-ctx.Done():
			return boardPosition{}, nil, ctx.Err()
		}
		home, err := os.UserHomeDir()
		if err != nil {
			return boardPosition{}, nil, errFactoryFeed
		}
		dir := filepath.Join(cache, "private-factory-"+filepath.Base(b.repo)+".git")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return boardPosition{}, nil, errFactoryFeed
		}
		if st, e := os.Lstat(dir); e != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
			return boardPosition{}, nil, errFactoryFeed
		}
		run := func(ctx context.Context, remote bool, args ...string) ([]byte, error) {
			if remote {
				args = append([]string{boardTransport}, args...)
			}
			cmd := exec.CommandContext(ctx, args[0], args[1:]...)
			cmd.Dir = dir
			cmd.Env = []string{"PATH=/usr/bin:/bin:/usr/sbin:/sbin:/opt/homebrew/bin:/usr/local/bin:" + filepath.Join(home, ".local/bin"), "HOME=" + home, "GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_ALLOW_PROTOCOL=https", "GH_PROMPT_DISABLED=1"}
			cmd.WaitDelay = 2 * time.Second
			out, e := cmd.StdoutPipe()
			if e != nil || cmd.Start() != nil {
				return nil, errFactoryFeed
			}
			data, e := io.ReadAll(io.LimitReader(out, 4<<20+1))
			if e != nil || len(data) > 4<<20 {
				_ = cmd.Process.Kill()
			}
			if cmd.Wait() != nil || e != nil || len(data) > 4<<20 {
				return nil, errFactoryFeed
			}
			return data, nil
		}
		return readBoardGit(ctx, b, pos, room, run)
	}
}
func readBoardGit(ctx context.Context, b factoryBoard, pos boardPosition, room int, run boardCommand) (boardPosition, []boardEvent, error) {
	fail := func() (boardPosition, []boardEvent, error) { return boardPosition{}, nil, errFactoryFeed }
	prev := pos.Head
	if pos != (boardPosition{}) && (!pos.valid() || room <= 0) {
		return fail()
	}
	status, err := run(ctx, true, "verify")
	if err != nil || strings.TrimSpace(string(status)) != "ready" {
		return fail()
	}
	git := func(remote bool, args ...string) ([]byte, error) {
		return run(ctx, remote, append([]string{"/usr/bin/git", "-c", "core.hooksPath=/dev/null", "-c", "gc.auto=0", "-c", "http.followRedirects=false", "-c", "protocol.ext.allow=never"}, args...)...)
	}
	if _, err = git(false, "init", "-q", "--bare", "--template=", "."); err != nil {
		return fail()
	}
	// Reject repository-level URL rewrites and untrusted credentials before a fetch.
	cfg, err := git(false, "config", "--local", "--name-only", "--list")
	if err != nil {
		return fail()
	}
	for _, k := range strings.Fields(string(cfg)) {
		switch k {
		case "core.repositoryformatversion", "core.filemode", "core.bare", "core.ignorecase", "core.precomposeunicode", "core.logallrefupdates", "core.symlinks":
		default:
			return fail()
		}
	}
	const ref = "refs/private/factory_board"
	url := "https://github.com/" + b.repo + ".git"
	args := []string{"-c", "credential.helper=", "-c", "credential.helper=!gh auth git-credential", "-c", "credential.useHttpPath=true", "fetch", "--quiet", "--no-tags", "--no-recurse-submodules", "--no-write-fetch-head", "--no-auto-maintenance"}
	if prev == "" {
		args = append(args, "--depth=1")
	}
	if _, err = git(true, append(args, url, "+refs/heads/factory_board:"+ref)...); err != nil {
		return fail()
	}
	got, err := git(false, "rev-parse", "--verify", ref+"^{commit}")
	head := strings.TrimSpace(string(got))
	if err != nil || !boardSHA.MatchString(head) {
		return fail()
	}
	if prev == head {
		if pos.Partial != "" {
			return fail()
		}
		return pos, nil, nil
	}
	snapshot := func(h string) (map[string]boardCard, error) {
		raw, e := git(false, "ls-tree", "-rz", h, "--", ".factory")
		if e != nil {
			return nil, e
		}
		return parseBoardTree(b, raw)
	}
	if prev == "" {
		_, err = snapshot(head)
		return boardPosition{Head: head}, nil, err
	}
	history, err := git(false, "rev-list", "--first-parent", "--reverse", prev+".."+head)
	chain := strings.Fields(string(history))
	if err != nil || len(chain) == 0 {
		return fail()
	}
	before, err := snapshot(prev)
	if err != nil {
		return fail()
	}
	room = min(room, boardReadPage)
	var events []boardEvent
	for _, rev := range chain[:min(32, len(chain))] {
		if !boardSHA.MatchString(rev) || (pos.Partial != "" && pos.Partial != rev) {
			return fail()
		}
		parent, e := git(false, "rev-parse", "--verify", rev+"^1")
		if e != nil || strings.TrimSpace(string(parent)) != prev {
			return fail()
		}
		after, e := snapshot(rev)
		if e != nil {
			return fail()
		}
		ids := changedBoardIDs(before, after)
		if pos.Offset > 0 && pos.Offset >= len(ids) {
			return fail()
		}
		end := pos.Offset + min(len(ids)-pos.Offset, room-len(events))
		delta, e := boardChanges(b, rev, before, after, ids[pos.Offset:end], func(oid string) ([]byte, error) { return git(false, "cat-file", "blob", oid) })
		if e != nil {
			return fail()
		}
		events = append(events, delta...)
		if end < len(ids) {
			return boardPosition{Head: prev, Partial: rev, Offset: end}, events, nil
		}
		pos = boardPosition{Head: rev}
		if len(events) == room {
			break
		}
		prev, before = rev, after
	}
	return pos, events, nil
}

type boardCard struct{ stage, name, oid string }

var boardPath = regexp.MustCompile(`^\.factory/(backlog|new|review|ready|stop|done)/([A-Z]{1,8}[0-9]{1,10})-([^/]+)\.md$`)

func parseBoardTree(b factoryBoard, raw []byte) (map[string]boardCard, error) {
	cards := map[string]boardCard{}
	configured := false
	for row := range bytes.SplitSeq(raw, []byte{0}) {
		if len(row) == 0 {
			continue
		}
		meta, path, ok := strings.Cut(string(row), "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || !boardSHA.MatchString(f[2]) {
			return nil, errFactoryFeed
		}
		if f[1] != "blob" || (f[0] != "100644" && f[0] != "100755") {
			continue
		}
		if path == ".factory/factory.toml" {
			configured = true
			continue
		}
		m := boardPath.FindStringSubmatch(path)
		if m == nil {
			continue
		}
		if !b.validID(m[2]) {
			return nil, errFactoryFeed
		}
		if _, ok := cards[m[2]]; ok {
			return nil, errFactoryFeed
		}
		cards[m[2]] = boardCard{m[1], m[3], f[2]}
	}
	if !configured {
		return nil, errFactoryFeed
	}
	return cards, nil
}

func changedBoardIDs(before, after map[string]boardCard) []string {
	var ids []string
	for id, a := range before {
		if after[id] != a {
			ids = append(ids, id)
		}
	}
	for id := range after {
		if _, ok := before[id]; !ok {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}
func boardChanges(b factoryBoard, rev string, before, after map[string]boardCard, ids []string, load func(string) ([]byte, error)) ([]boardEvent, error) {
	var out []boardEvent
	for _, id := range ids {
		a, c := before[id], after[id]
		status := "edited"
		title := ""
		if c.oid != "" {
			data, e := load(c.oid)
			if e != nil {
				return nil, errFactoryFeed
			}
			top, _, _ := strings.Cut(string(data), "\n")
			title = factoryTitle(strings.TrimSpace(strings.TrimPrefix(top, "# ")))
			// Only a closed vocabulary, never an arbitrary title, slug or quote.
			switch {
			case a.stage == "":
				status = "added to " + c.stage
			case c.stage == "done" && a.stage != "done":
				status = "shipped"
			case a.stage == "review" && c.stage == "new":
				status = "review requested fixes"
			case a.stage == "review" && c.stage == "ready":
				status = "review passed, ready to ship"
			case a.stage == "new" && c.stage == "review":
				status = "build entered review"
				if boardFixRound.Match(data) {
					status = "fix round entered review"
				}
			case a.stage == "ready" && c.stage == "review":
				status = "returned to review, not shipped"
			case a.stage == "new" && c.stage == "backlog":
				status = "build deferred to backlog"
			case c.stage == "stop" && a.stage != "stop":
				status = "stopped"
			case a.stage != c.stage:
				status = a.stage + " to " + c.stage
			case a.name != c.name:
				status = "renamed"
			}
			if c.stage != "done" && c.stage != "stop" && a.oid != c.oid {
				if signal := boardSignal(string(data)); signal != "" && !strings.Contains(status, signal) {
					// A header-only edit must not repeat an old report. Compare just
					// the Factory section; the stage move and the new signal coexist.
					fresh := true
					if a.oid != "" {
						old, err := load(a.oid)
						if err != nil {
							return nil, errFactoryFeed
						}
						fresh = latestBoardSection(string(old)) != latestBoardSection(string(data))
					}
					if fresh {
						if status == "edited" {
							status = signal
						} else {
							status += "; " + signal
						}
					}
				}
			}
		} else {
			status = "removed"
		}
		out = append(out, boardEvent{rev + ":" + id, b.label + " Factory: " + id + title + " — " + status + "."})
	}
	return out, nil
}
