package consolecmd

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/quailyquaily/mistermorph/internal/configstore"
	"github.com/quailyquaily/mistermorph/internal/secref"
)

func TestRuntimeConfigPollerWaitsForActiveReloadAfterCancel(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	reloadStarted := make(chan struct{})
	releaseReload := make(chan struct{})
	srv := &server{
		cfg: serveConfig{configPath: configPath},
		reloadRuntimeConfigFunc: func() error {
			close(reloadStarted)
			<-releaseReload
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	srv.startRuntimeConfigPoller(ctx)
	if err := os.WriteFile(configPath, []byte("llm:\n  model: changed\n"), 0o600); err != nil {
		t.Fatalf("WriteFile(config) error = %v", err)
	}

	select {
	case <-reloadStarted:
	case <-time.After(2 * consoleConfigPollInterval):
		t.Fatal("runtime config reload did not start")
	}
	cancel()
	pollerDone := make(chan struct{})
	go func() {
		srv.runtimeConfigPollerWG.Wait()
		close(pollerDone)
	}()
	select {
	case <-pollerDone:
		t.Fatal("config poller exited before the active reload returned")
	case <-time.After(20 * time.Millisecond):
	}

	close(releaseReload)
	select {
	case <-pollerDone:
	case <-time.After(time.Second):
		t.Fatal("config poller did not exit after the active reload returned")
	}
}

// Since the config moved into agent.db its path names no file, so a poller that looked at the
// file's time never saw a save and the Console kept the models it started with.
func TestRuntimeConfigPollerReloadsAfterAnAgentDBSave(t *testing.T) {
	configPath := configstore.DBConfigPath(t.TempDir())
	if err := configstore.WriteFileBy(configPath, []byte("llm:\n  model: before\n"), configstore.ByConsole); err != nil {
		t.Fatalf("WriteFileBy(before) error = %v", err)
	}
	reloaded := make(chan struct{}, 4)
	srv := &server{
		cfg: serveConfig{configPath: configPath},
		reloadRuntimeConfigFunc: func() error {
			reloaded <- struct{}{}
			return nil
		},
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer func() {
		cancel()
		srv.runtimeConfigPollerWG.Wait()
	}()
	srv.startRuntimeConfigPoller(ctx)

	select {
	case <-reloaded:
		t.Fatal("reloaded with no save")
	case <-time.After(consoleConfigPollInterval + 200*time.Millisecond):
	}
	if err := configstore.WriteFileBy(configPath, []byte("llm:\n  model: after\n"), configstore.ByConsole); err != nil {
		t.Fatalf("WriteFileBy(after) error = %v", err)
	}
	select {
	case <-reloaded:
	case <-time.After(3 * consoleConfigPollInterval):
		t.Fatal("runtime config did not reload after an agent.db save")
	}
}

func TestRuntimeConfigPollSkipsWeComSaveAndRemovalBetweenPolls(t *testing.T) {
	path := configstore.DBConfigPath(t.TempDir())
	write := func(settings string) {
		t.Helper()
		if err := configstore.WriteFile(path, []byte(settings)); err != nil {
			t.Fatal(err)
		}
	}
	const before = "llm:\n  model: before\n"
	write(before)
	beforeRevision, err := configstore.Revision(path)
	if err != nil {
		t.Fatal(err)
	}

	reloads := 0
	srv := &server{
		cfg: serveConfig{configPath: path},
		reloadRuntimeConfigFunc: func() error {
			reloads++
			return nil
		},
	}
	poll := srv.newRuntimeConfigPoll()
	write(before + "secrets:\n  " + secref.WeComWebhookKey + ": " + secref.OSSecretRef("fixture-webhook-reference") + "\n")
	write(before)
	afterRevision, err := configstore.Revision(path)
	if err != nil {
		t.Fatal(err)
	}
	if afterRevision == beforeRevision {
		t.Fatal("saving and removing the webhook must change the database revision")
	}

	poll()
	if reloads != 0 {
		t.Fatalf("saving and removing the webhook between polls caused %d runtime reloads", reloads)
	}

	write("llm:\n  model: after\n")
	poll()
	if reloads != 1 {
		t.Fatalf("changing the model caused %d runtime reloads, want 1", reloads)
	}
}
