package consolecmd

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/daemonruntime"
	"github.com/quailyquaily/mistermorph/internal/plugins"
	"github.com/quailyquaily/mistermorph/internal/runtimepaths"
	"github.com/quailyquaily/mistermorph/internal/workspace"
)

func TestPluginCanvasWorkspace(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git unavailable")
	}
	srv, rt := newConsoleRuntimeMountTestServer("/", "fixture")
	state := t.TempDir()
	srv.cfg.stateDir = state
	rt.workspaceStore = workspace.NewStore(filepath.Join(state, "workspace_attachments.json"))
	for name, capability := range map[string]string{"reader": `"capabilities":["workspace"],`, "notes": ""} {
		root := t.TempDir()
		for file, contents := range map[string]string{
			plugins.NativeManifest: `{` + capability + `"name":"` + name + `","canvas":{"entry":"canvas/index.html"}}`,
			"canvas/index.html":    "<p>Page</p>",
		} {
			path := filepath.Join(root, file)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := plugins.NewStore(state).Install(t.Context(), plugins.InstallOptions{Source: root}); err != nil {
			t.Fatal(err)
		}
	}

	dirs := map[string]string{"one": t.TempDir(), "two": t.TempDir()}
	for topic, repo := range map[string]string{"one": "alpha", "two": "beta"} {
		dir := dirs[topic]
		for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://example@github.com/group/" + repo + ".git"}} {
			cmd := exec.Command("git", args...)
			cmd.Dir = dir
			cmd.Env = []string{"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull}
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
		}
		if _, _, err := rt.workspaceStore.Set(buildConsoleConversationKey(topic), workspace.Attachment{WorkspaceDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	console := srv.handler()
	daemon := daemonruntime.NewHandler(daemonruntime.RoutesOptions{
		AuthToken: "fixture", AgentSettingsEnabled: true, RuntimePaths: runtimepaths.Paths{StateDir: state},
		Workspace: daemonruntime.WorkspaceRoutes{Get: func(_ context.Context, topic string) (daemonruntime.WorkspaceResolution, error) {
			if topic == "one" {
				return daemonruntime.WorkspaceResolution{WorkspaceDir: dirs["two"], Source: "default"}, nil
			}
			return daemonruntime.WorkspaceResolution{}, nil
		}},
	})
	const canvas = "/settings/plugins/canvas"
	for _, tc := range []struct {
		handler              http.Handler
		path                 string
		auth                 bool
		status               int
		session, topic, repo string
	}{
		{console, "/api" + canvas + "?name=reader&topic_id=one", false, 200, "console:one", "one", "group/alpha"},
		{console, "/api" + canvas + "/context?name=reader&topic_id=two", false, 200, "console:two", "two", "group/beta"},
		{console, "/runtime" + canvas + "/context?name=reader&topic_id=two", false, 401, "", "", ""},
		{console, "/runtime" + canvas + "?name=reader&topic_id=two", true, 200, "console:two", "two", "group/beta"},
		{daemon, canvas + "?name=reader&topic_id=one", false, 401, "", "", ""},
		{daemon, canvas + "/context?name=reader&topic_id=one", false, 401, "", "", ""},
		{daemon, canvas + "?name=reader&topic_id=one", true, 200, "console:one", "two", "group/beta"},
		{daemon, canvas + "/context?name=reader&topic_id=one", true, 200, "console:one", "two", "group/beta"},
		{daemon, canvas + "?name=reader", true, 200, "", "", ""},
		{daemon, canvas + "?name=notes&topic_id=one", true, 200, "", "", ""},
		{daemon, canvas + "/state?name=reader&topic_id=one", true, 200, "", "", ""},
		{daemon, canvas + "?name=reader&topic_id=unknown&workspace_dir=" + url.QueryEscape(dirs["one"]), true, 200, "console:unknown", "", ""},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		if tc.auth {
			req.Header.Set("Authorization", "Bearer fixture")
		}
		rec := httptest.NewRecorder()
		tc.handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s: status %d, want %d", tc.path, rec.Code, tc.status)
			continue
		}
		if rec.Code != 200 {
			continue
		}
		var view plugins.CanvasContext
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil || view.Session != tc.session || strings.Contains(rec.Body.String(), "example@") {
			t.Errorf("%s: wrong or unsanitized context", tc.path)
		}
		ws := view.Workspace
		if tc.topic == "" {
			if ws != nil {
				t.Errorf("%s: unexpected workspace", tc.path)
			}
		} else if ws == nil || ws.Dir != dirs[tc.topic] || ws.Git == nil || ws.Git.Repo != tc.repo {
			t.Errorf("%s: wrong workspace %+v", tc.path, ws)
		}
	}
}
