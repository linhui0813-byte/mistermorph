package daemonruntime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/plugins"
	"github.com/quailyquaily/mistermorph/internal/runtimepaths"
)

func TestPluginWorkspaceOrigin(t *testing.T) {
	for _, tc := range []struct{ raw, host, repo string }{
		{"git@Example.org:Team/Notes.git", "example.org", "Team/Notes"},
		{"ssh://git@example.org:2222/Team/Notes.git", "example.org", "Team/Notes"},
		{"https://user:password@example.org/org/group/project.git/?key=value#frag", "example.org", "org/group/project"},
		{"file:///team/project", "", ""},
		{"../team/project", "", ""},
		{"https://example.org/only", "", ""},
		{"https://example.org/org/%2Fproject", "", ""},
		{"https://example.org/owner/../project", "", ""},
		{"git@example.org:owner/repo?secret", "", ""},
		{"https://example.org/owner/repo\nsecond", "", ""},
	} {
		if host, repo := parseWorkspaceOrigin(tc.raw); host != tc.host || repo != tc.repo {
			t.Errorf("parseWorkspaceOrigin(%q) = %q, %q", tc.raw, host, repo)
		}
	}
}

func TestPluginWorkspaceGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if workspaceGit(t.Context(), dir) != nil {
		t.Fatal("not a checkout")
	}
	git("init", "-q")
	git("symbolic-ref", "HEAD", "refs/heads/feature/notes")
	if workspaceGit(t.Context(), dir) != nil {
		t.Fatal("missing origin")
	}
	git("config", "--add", "remote.origin.url", "https://user:password@example.org/org/notes.git?query=value")
	want := plugins.CanvasGit{Host: "example.org", Repo: "org/notes", Branch: "feature/notes"}
	if got := workspaceGit(t.Context(), dir); got == nil || *got != want {
		t.Fatalf("git = %+v", got)
	}
	git("config", "--add", "remote.origin.url", "git@example.org:org/other.git")
	if workspaceGit(t.Context(), dir) != nil {
		t.Fatal("ambiguous origin")
	}
}

func TestPluginWorkspaceRuntimeRoutes(t *testing.T) {
	state, source, dir := t.TempDir(), t.TempDir(), t.TempDir()
	for file, data := range map[string]string{
		plugins.NativeManifest: `{"name":"notes","capabilities":["workspace"],"canvas":{"entry":"notes.html"}}`,
		"notes.html":           "<p>Notes</p>",
	} {
		path := filepath.Join(source, file)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := plugins.NewStore(state).Install(t.Context(), plugins.InstallOptions{Source: source}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	handler := NewHandler(RoutesOptions{
		AuthToken: "test", AgentSettingsEnabled: true, RuntimePaths: runtimepaths.Paths{StateDir: state, PluginsDir: filepath.Join(state, "plugins")},
		Workspace: WorkspaceRoutes{Get: func(_ context.Context, topic string) (WorkspaceResolution, error) {
			calls++
			if topic != "remote" {
				return WorkspaceResolution{WorkspaceDir: dir}, errors.New("lookup failed")
			}
			return WorkspaceResolution{WorkspaceDir: dir, Source: "default"}, nil
		}},
	})
	read := func(topic string, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", "/settings/plugins/canvas/context?name=notes&topic_id="+topic, nil)
		if auth {
			req.Header.Set("Authorization", "Bearer test")
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	if rec := read("remote", false); rec.Code != http.StatusUnauthorized || calls != 0 {
		t.Fatalf("unauthorized: %d, calls %d", rec.Code, calls)
	}
	for _, topic := range []string{"remote", "missing"} {
		rec := read(topic, true)
		var out plugins.CanvasContext
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out.Session != "console:"+topic {
			t.Fatalf("%d %s", rec.Code, rec.Body.String())
		}
		if topic == "missing" && out.Workspace != nil {
			t.Fatal("failed lookup returned workspace")
		}
		if topic == "remote" && (out.Workspace == nil || out.Workspace.Dir != dir || out.Workspace.Name != filepath.Base(dir) || out.Workspace.Source != "default" || out.Workspace.Git != nil) {
			t.Fatal(rec.Body.String())
		}
	}
}
