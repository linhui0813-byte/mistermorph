package daemonruntime

import (
	"context"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/quailyquaily/mistermorph/internal/plugins"
)

// PluginWorkspaceResolver uses the same effective workspace as GET /workspace on this endpoint.
func PluginWorkspaceResolver(get WorkspaceGetFunc) plugins.CanvasWorkspaceFunc {
	return func(ctx context.Context, topicID string) *plugins.CanvasWorkspace {
		if get == nil {
			return nil
		}
		res, err := get(ctx, topicID)
		dir := strings.TrimSpace(res.WorkspaceDir)
		if err != nil || dir == "" {
			return nil
		}
		return &plugins.CanvasWorkspace{
			Name: filepath.Base(dir), Dir: dir, Source: strings.TrimSpace(res.Source),
			Git: workspaceGit(ctx, dir),
		}
	}
}

// Read only local metadata. Ignore inherited repository overrides, global URL rewrites and
// system configuration. Never invoke a transport or return command output on failure.
func workspaceGit(ctx context.Context, dir string) *plugins.CanvasGit {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	read := func(args ...string) string {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_OPTIONAL_LOCKS=0"}
		out, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return ""
		}
		const limit = 8192
		data, err := io.ReadAll(io.LimitReader(out, limit+1))
		out.Close()
		if cmd.Wait() != nil || err != nil || len(data) > limit {
			return ""
		}
		return strings.TrimSuffix(string(data), "\n")
	}
	if read("rev-parse", "--is-inside-work-tree") != "true" {
		return nil
	}
	// NUL termination distinguishes a second URL from a newline within a malformed one.
	raw := read("config", "--null", "--get-all", "remote.origin.url")
	if strings.Count(raw, "\x00") != 1 || !strings.HasSuffix(raw, "\x00") {
		return nil
	}
	host, repo := parseWorkspaceOrigin(strings.TrimSuffix(raw, "\x00"))
	if host == "" {
		return nil
	}
	branch, ok := strings.CutPrefix(read("symbolic-ref", "--quiet", "HEAD"), "refs/heads/")
	if !ok || branch == "" {
		return nil
	}
	return &plugins.CanvasGit{Host: host, Repo: repo, Branch: branch}
}

var (
	originHost = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9.-]*[a-zA-Z0-9])?$`)
	originPath = regexp.MustCompile(`^[a-zA-Z0-9_-][a-zA-Z0-9_.-]*(/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*)+$`)
)

func parseWorkspaceOrigin(raw string) (string, string) {
	var host, repo string
	if strings.Contains(raw, "://") {
		u, err := url.Parse(raw)
		if err != nil || (u.Scheme != "https" && u.Scheme != "ssh") || u.RawPath != "" {
			return "", ""
		}
		host, repo = u.Hostname(), strings.TrimPrefix(u.EscapedPath(), "/")
	} else {
		// SCP syntax, e.g. git@example.org:team/project.git.
		left, path, ok := strings.Cut(raw, ":")
		if !ok || len(left) < 2 || strings.ContainsAny(left, "/\\?#") {
			return "", ""
		}
		if _, h, found := strings.Cut(left, "@"); found {
			left = h
		}
		host, repo = left, path
	}
	repo = strings.TrimSuffix(strings.TrimSuffix(repo, "/"), ".git")
	if !originHost.MatchString(host) || strings.Contains(host, "..") || !originPath.MatchString(repo) {
		return "", ""
	}
	return strings.ToLower(host), repo
}
