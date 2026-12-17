package daemonruntime

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestCanvasOrigin(t *testing.T) {
	for _, tc := range []struct{ origin, host, repo string }{
		{"https://user:fixture@GitHub.com/Group/Project.git?key=example#fragment", "github.com", "Group/Project"},
		{"https://github.com@example.org/Team/Test/", "example.org", "Team/Test"},
		{"git@example.org:Group/project_v2.git", "example.org", "Group/project_v2"},
		{"ssh://user@code.example.org:22/Group/a.b.git", "code.example.org", "Group/a.b"},
		{"git://example.org/Group/Project", "example.org", "Group/Project"},
		{"https://example.org/Group/Project/tree/main", "", ""},
		{"https://example.org/Group%2FProject", "", ""},
		{"https://example.org/Group/..", "", ""},
		{"https://example.org/Project.git", "", ""},
		{"file://example.org/Group/Project.git", "", ""},
		{"git@host:Group/Project?example", "", ""},
		{"Group/Project", "", ""},
		{"", "", ""},
	} {
		got := parseCanvasOrigin(tc.origin)
		if got == nil && tc.host != "" || got != nil && (got.Host != tc.host || got.Repo != tc.repo) {
			t.Errorf("origin %q: got %+v, want %q %q", tc.origin, got, tc.host, tc.repo)
		}
	}
}

func TestCanvasWorkspaceForTopic(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args[0], err, out)
		}
	}
	if workspaceGit(t.Context(), dir) != nil {
		t.Fatal("non-checkout reported git metadata")
	}
	git("init", "-q", "-b", "main")
	git("remote", "add", "origin", "git@github.com:group/alpha.git")
	if meta := workspaceGit(t.Context(), dir); meta == nil || meta.Branch != "main" {
		t.Fatalf("branch: %+v", meta)
	}
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.org", "commit", "--allow-empty", "-qm", "fixture")
	worktree := filepath.Join(t.TempDir(), "renamed")
	git("worktree", "add", "--detach", "-q", worktree)
	subdir := filepath.Join(worktree, "nested")
	if err := os.Mkdir(subdir, 0o700); err != nil {
		t.Fatal(err)
	}

	// The runtime itself may have been started under Git in another checkout.
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), ".git"))
	lookup := CanvasWorkspaceForTopic(func(_ context.Context, topicID string) (WorkspaceResolution, error) {
		switch topicID {
		case "linked":
			return WorkspaceResolution{WorkspaceDir: subdir, Source: "attachment"}, nil
		case "failure":
			return WorkspaceResolution{WorkspaceDir: dir}, errors.New("unavailable")
		default:
			return WorkspaceResolution{}, nil
		}
	})
	for _, topic := range []string{"missing", "failure", ""} {
		if got := lookup(t.Context(), topic); got != nil {
			t.Errorf("topic %q: got %+v", topic, got)
		}
	}
	got := lookup(t.Context(), "linked")
	if got == nil || got.Name != "nested" || got.Dir != subdir || got.Source != "attachment" || got.Git == nil || got.Git.Host != "github.com" || got.Git.Repo != "group/alpha" || got.Git.Branch != "" {
		t.Fatalf("linked worktree: %+v", got)
	}
	git("config", "--add", "remote.origin.url", "https://github.com/Other/Alpha.git")
	if got := lookup(t.Context(), "linked"); got == nil || got.Git != nil {
		t.Fatalf("ambiguous origin: %+v", got)
	}
	git("config", "--unset-all", "remote.origin.url")
	if got := lookup(t.Context(), "linked"); got == nil || got.Git != nil {
		t.Fatalf("missing origin: %+v", got)
	}
	git("config", "extensions.worktreeConfig", "true")
	git("-C", worktree, "config", "--worktree", "remote.origin.url", "https://github.com/other/alpha.git")
	if got := lookup(t.Context(), "linked"); got == nil || got.Git == nil || got.Git.Repo != "other/alpha" {
		t.Fatalf("worktree origin: %+v", got)
	}
}
