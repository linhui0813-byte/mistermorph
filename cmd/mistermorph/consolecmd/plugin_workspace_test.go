package consolecmd

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/plugins"
	"github.com/quailyquaily/mistermorph/internal/workspace"
)

func TestConsolePluginCanvasWorkspace(t *testing.T) {
	srv, rt := newConsoleRuntimeMountTestServer("/", "test")
	state, source, dir := t.TempDir(), t.TempDir(), t.TempDir()
	srv.cfg.stateDir = state
	rt.workspaceStore = workspace.NewStore(filepath.Join(state, "attachments.json"))
	rt.currentConfigReader().Set("workspace_dir", dir)
	if err := os.MkdirAll(filepath.Join(source, filepath.Dir(plugins.NativeManifest)), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, plugins.NativeManifest), []byte(`{"name":"notes","capabilities":["workspace"],"canvas":{"entry":"notes.html"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "notes.html"), []byte("<p>Notes</p>"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := plugins.NewStore(state).Install(t.Context(), plugins.InstallOptions{Source: source}); err != nil {
		t.Fatal(err)
	}
	handler := srv.handler()
	check := func(path, source, dir string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path+"?name=notes&topic_id=chat&workspace_dir=bad", nil)
		req.Header.Set("Authorization", "Bearer test")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		var got plugins.CanvasContext
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Session != "console:chat" ||
			got.Workspace == nil || got.Workspace.Source != source || got.Workspace.Dir != dir {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
		}
	}
	check("/api/settings/plugins/canvas", "default", dir)
	attached := t.TempDir()
	if _, err := rt.setWorkspaceForTopic(t.Context(), "chat", attached); err != nil {
		t.Fatal(err)
	}
	check("/api/settings/plugins/canvas/context", "attachment", attached)
	check("/runtime/settings/plugins/canvas/context", "attachment", attached)
	if _, err := rt.deleteWorkspaceForTopic(t.Context(), "chat", dir); err != nil {
		t.Fatal(err)
	}
	check("/api/settings/plugins/canvas/context", "default", dir)
}
