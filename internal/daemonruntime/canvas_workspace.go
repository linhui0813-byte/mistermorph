package daemonruntime

import (
	"context"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/plugins"
)

// CanvasWorkspaceForTopic uses the same effective attachment or default as chat.
func CanvasWorkspaceForTopic(get WorkspaceGetFunc) plugins.CanvasWorkspaceFunc {
	return func(ctx context.Context, topicID string) *plugins.CanvasWorkspace {
		if get == nil || topicID == "" {
			return nil
		}
		resolved, err := get(ctx, topicID)
		dir := resolved.WorkspaceDir
		if err != nil || !filepath.IsAbs(dir) {
			return nil
		}
		return &plugins.CanvasWorkspace{
			Name: filepath.Base(dir), Dir: dir, Source: resolved.Source,
			Git: workspaceGit(ctx, dir),
		}
	}
}

func workspaceGit(ctx context.Context, dir string) *plugins.CanvasGit {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	// Discover nested and linked worktrees, ignoring inherited Git overrides,
	// global configuration, includes and URL rewrites. Never contact a remote.
	git := func(args ...string) (string, error) {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		out, err := cmd.Output()
		return string(out), err
	}
	if inside, err := git("rev-parse", "--is-inside-work-tree"); err != nil || strings.TrimSpace(inside) != "true" {
		return nil
	}
	out, err := git("config", "--no-includes", "--null", "--get-all", "remote.origin.url")
	origin, rest, ok := strings.Cut(out, "\x00")
	if err != nil || !ok || rest != "" {
		return nil
	}
	meta := parseCanvasOrigin(origin)
	if meta == nil {
		return nil
	}
	branch, err := git("branch", "--show-current")
	if err != nil {
		return nil
	}
	meta.Branch = strings.TrimSuffix(branch, "\n") // empty on detached HEAD
	return meta
}

var (
	canvasHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*$`)
	canvasRepo = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9._-]*/[a-zA-Z0-9_-][a-zA-Z0-9._-]*$`)
)

func parseCanvasOrigin(origin string) *plugins.CanvasGit {
	var host, repo string
	if strings.Contains(origin, "://") {
		u, err := url.Parse(origin)
		if err != nil {
			return nil
		}
		switch u.Scheme {
		case "https", "http", "ssh", "git":
		default:
			return nil
		}
		host, repo = u.Hostname(), strings.TrimPrefix(u.EscapedPath(), "/")
	} else {
		// SCP syntax: [user@]host:owner/repository.
		left, path, ok := strings.Cut(origin, ":")
		if !ok || strings.ContainsAny(left, "/?#\\") || strings.Count(left, "@") > 1 {
			return nil
		}
		host, repo = left, path
		if user, name, found := strings.Cut(left, "@"); found {
			if user == "" || strings.ContainsAny(user, " \t\r\n") {
				return nil
			}
			host = name
		}
	}
	host = strings.ToLower(host)
	repo = strings.TrimSuffix(strings.TrimSuffix(repo, "/"), ".git")
	if !canvasHost.MatchString(host) || !canvasRepo.MatchString(repo) {
		return nil
	}
	return &plugins.CanvasGit{Host: host, Repo: repo}
}
