package consolecmd

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/quailyquaily/mistermorph/agent"
	"github.com/quailyquaily/mistermorph/internal/channelopts"
	"github.com/quailyquaily/mistermorph/internal/channelruntime/depsutil"
	wecomruntime "github.com/quailyquaily/mistermorph/internal/channelruntime/wecom"
	"github.com/quailyquaily/mistermorph/internal/configsettings"
	"github.com/quailyquaily/mistermorph/internal/configutil"
	"github.com/quailyquaily/mistermorph/internal/secref"
	"github.com/quailyquaily/mistermorph/internal/taskdomain"
	"github.com/spf13/viper"
)

func TestConsoleWeComSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const original = "console:\n  managed_runtimes: [telegram]\nwecom:\n  unrelated: preserve\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	prev := viper.Get("config")
	viper.Set("config", path)
	t.Cleanup(func() { viper.Set("config", prev) })
	store := &consoleSettingsTestOSStore{}
	srv := &server{secretStore: store}
	save := func(body string, wantCode int) *httptest.ResponseRecorder {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.handleConsoleSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings/console", strings.NewReader(body)))
		if rec.Code != wantCode {
			t.Fatalf("PUT status = %d, want %d", rec.Code, wantCode)
		}
		return rec
	}

	const first = "mock-wecom-secret-first"
	const second = "mock-wecom-secret-second"
	assertView := func(rec *httptest.ResponseRecorder, enabled bool) {
		t.Helper()
		if strings.Contains(rec.Body.String(), first) || strings.Contains(rec.Body.String(), second) ||
			strings.Contains(rec.Body.String(), "${secret:") {
			t.Fatal("settings response exposes secret data")
		}
		var payload configsettings.ViewPayload
		if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Values["wecom.chat.enabled"] != enabled || payload.Values["wecom.chat.bot_id"] != "bot-example" ||
			payload.Values["wecom.chat.secret"] != "" || !payload.FieldStates["wecom.chat.secret"].Configured ||
			payload.FieldStates["wecom.chat.secret"].Source != configsettings.SourceConfigOSRef ||
			!reflect.DeepEqual(payload.Values["wecom.chat.allowed_user_ids"], []any{"Alice", "bob"}) ||
			!reflect.DeepEqual(payload.Values["wecom.chat.allowed_group_ids"], []any{"Group-A"}) {
			t.Fatal("WeCom settings round trip differs from saved values")
		}
	}

	assertView(save(`{"config_changes":{"wecom.chat.bot_id":"bot-example","wecom.chat.secret":"`+first+`","wecom.chat.allowed_user_ids":["Alice","bob"],"wecom.chat.allowed_group_ids":["Group-A"]}}`, http.StatusOK), false)
	assertView(save(`{"config_changes":{"wecom.chat.enabled":true}}`, http.StatusOK), true)
	assertView(save(`{"config_changes":{"wecom.chat.secret":"`+second+`"}}`, http.StatusOK), true)
	rec := httptest.NewRecorder()
	srv.handleConsoleSettings(rec, httptest.NewRequest(http.MethodGet, "/api/settings/console", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET status = %d", rec.Code)
	}
	assertView(rec, true)
	if len(store.puts) != 2 || len(store.deletes) != 1 || store.deletes[0] != store.puts[0] ||
		store.values[store.puts[1]] != second || revealableSecretPath("wecom.chat.secret") {
		t.Fatal("secret was exposed or incorrectly rotated")
	}

	read := func() string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	persisted := read()
	if strings.Contains(persisted, first) || strings.Contains(persisted, second) || !strings.Contains(persisted, "unrelated: preserve") ||
		!strings.Contains(persisted, secref.OSSecretRef(store.puts[1])) {
		t.Fatal("configuration did not preserve the opaque reference and unrelated fields")
	}
	reader := viper.New()
	source := secref.NewDefaultSourceWithOSStore(secref.AWSSecretsManagerConfig{}, store)
	if err := configutil.ReadExpandedConfigWithSource(reader, path, source, nil); err != nil {
		t.Fatal(err)
	}
	opts, _ := channelopts.WeComOptionsFromReader(reader)
	kinds, err := managedRuntimeKindsFromReader(reader)
	if err != nil || !reflect.DeepEqual(kinds, []string{"telegram", "wecom"}) ||
		opts.BotID != "bot-example" || reader.GetString("wecom.chat.secret") != secref.OSSecretRef(store.puts[1]) ||
		!reflect.DeepEqual(opts.AllowedGroupIDs, []string{"Group-A"}) {
		t.Fatal("shared config did not preserve the enabled bot and opaque credential")
	}
	reader.Set("wecom.chat.enabled", false)
	kinds, err = managedRuntimeKindsFromReader(reader)
	if err != nil || !reflect.DeepEqual(kinds, []string{"telegram"}) {
		t.Fatal("credentials enabled the bot without its opt-in")
	}

	store.putErr = secref.ErrOSStoreUnavailable
	failed := save(`{"config_changes":{"wecom.chat.secret":"mock-unavailable"}}`, http.StatusBadRequest)
	if strings.Contains(failed.Body.String(), "mock-unavailable") || read() != persisted {
		t.Fatal("a keyring failure leaked credentials or wrote the config")
	}
	srv.secretStore = nil
	save(`{"config_changes":{"wecom.chat.secret":"mock-no-store"}}`, http.StatusBadRequest)
	if read() != persisted {
		t.Fatal("a missing OS store let the credential fall back to plaintext")
	}
}

type wecomReloadTestStore struct {
	consoleSettingsTestOSStore
	unavailable atomic.Bool
	reads       atomic.Int32
}

func (s *wecomReloadTestStore) Get(ctx context.Context, id string) ([]byte, error) {
	s.reads.Add(1)
	if s.unavailable.Load() {
		return nil, secref.ErrOSStoreUnavailable
	}
	return s.consoleSettingsTestOSStore.Get(ctx, id)
}

func TestConsoleWeComCredentialReload(t *testing.T) {
	const id = "wecom-test-reference-0001"
	const secret = "mock-wecom-credential"
	ref := secref.OSSecretRef(id)
	configPath := useConsoleTestConfig(t, "wecom:\n  chat:\n    enabled: true\n    bot_id: test-bot\n    secret: "+
		ref+"\n    allowed_user_ids: [revoked-user, allowed-user]\n")
	stateDir := t.TempDir()
	t.Setenv("MISTER_MORPH_FILE_STATE_DIR", stateDir)
	t.Setenv("MISTER_MORPH_FILE_CACHE_DIR", t.TempDir())
	t.Setenv(secref.OSStoreDisabledEnv, "1")
	previousLogger := slog.Default()
	t.Cleanup(func() { slog.SetDefault(previousLogger) })
	srv, err := newServer(serveConfig{configPath: configPath, stateDir: stateDir})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.localRuntime.Close)
	t.Cleanup(func() { _ = srv.sessions.Close() })
	t.Cleanup(srv.managed.Close)

	store := &wecomReloadTestStore{}
	store.values = map[string]string{id: secret}
	srv.secretStore = store
	srv.managed.wecomSecretStore = store
	type run struct {
		opts    wecomruntime.Options
		stopped chan struct{}
	}
	started := make(chan run, 3)
	srv.managed.runWeCom = func(ctx context.Context, _ depsutil.CommonDependencies, opts wecomruntime.Options, _ agent.Config, _ taskdomain.TaskWriter) error {
		stopped := make(chan struct{})
		defer close(stopped)
		opts.OnStatus(wecomruntime.StatusOnline)
		started <- run{opts: opts, stopped: stopped}
		<-ctx.Done()
		return ctx.Err()
	}
	fatal := make(chan error, 1)
	if err := srv.managed.Start(t.Context(), func(err error) { fatal <- err }); err != nil {
		t.Fatal(err)
	}
	expectStarted := func(wantUsers []string) run {
		t.Helper()
		select {
		case current := <-started:
			if current.opts.Secret != secret || !reflect.DeepEqual(current.opts.AllowedUserIDs, wantUsers) ||
				srv.localRuntime.currentConfigReader().GetString("wecom.chat.secret") != ref {
				t.Fatal("WeCom did not start with the resolved credential and current allowlist")
			}
			return current
		case <-time.After(5 * time.Second):
			t.Fatal("WeCom did not start")
			return run{}
		}
	}
	expectStopped := func(previous run) {
		t.Helper()
		select {
		case <-previous.stopped:
		default:
			t.Fatal("reload returned before the previous WeCom instance stopped")
		}
	}
	saveAndReload := func(body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		srv.handleConsoleSettings(rec, httptest.NewRequest(http.MethodPut, "/api/settings/console", strings.NewReader(body)))
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), secret) || strings.Contains(rec.Body.String(), ref) {
			t.Fatalf("settings save failed or exposed credential data, status %d", rec.Code)
		}
		if err := srv.reloadRuntimeConfig(); err != nil {
			t.Fatalf("shared config reload failed: %v", err)
		}
	}

	initial := expectStarted([]string{"revoked-user", "allowed-user"})
	store.unavailable.Store(true)
	saveAndReload(`{"config_changes":{"wecom.chat.allowed_user_ids":["allowed-user"],"console.max_concurrency":3}}`)
	expectStopped(initial)
	deadline := time.Now().Add(5 * time.Second)
	for srv.localRuntime.isManagedRuntimeRunning(managedRuntimeWeCom) && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if srv.localRuntime.isManagedRuntimeRunning(managedRuntimeWeCom) ||
		srv.localRuntime.accountDMStatusOf(managedRuntimeWeCom) != wecomruntime.StatusError ||
		srv.localRuntime.currentConfigReader().GetInt("console.max_concurrency") != 3 {
		t.Fatal("unreadable credential did not stop WeCom while applying the shared config")
	}
	select {
	case <-started:
		t.Fatal("WeCom started with an unreadable credential")
	case <-fatal:
		t.Fatal("WeCom credential failure was fatal to the supervisor")
	default:
	}

	store.unavailable.Store(false)
	if err := srv.reloadRuntimeConfig(); err != nil {
		t.Fatal(err)
	}
	recovered := expectStarted([]string{"allowed-user"})
	store.unavailable.Store(true)
	reads := store.reads.Load()
	saveAndReload(`{"config_changes":{"wecom.chat.enabled":false}}`)
	expectStopped(recovered)
	if srv.localRuntime.isManagedRuntimeRunning(managedRuntimeWeCom) ||
		srv.localRuntime.currentConfigReader().GetBool("wecom.chat.enabled") || store.reads.Load() != reads {
		t.Fatal("disabling WeCom did not stop the bot without looking up the credential")
	}
}

type blockedWeComSecretStore struct {
	secref.OSStore
	release <-chan struct{}
	lateErr error
	reads   []string
}

const (
	staleWeComRef = "wecom-test-reference-stale"
	freshWeComRef = "wecom-test-reference-fresh"
)

func (s *blockedWeComSecretStore) Get(_ context.Context, id string) ([]byte, error) {
	s.reads = append(s.reads, id)
	if id == staleWeComRef {
		<-s.release // Model a native call that ignores cancellation while prompting.
		return []byte("mock-stale"), s.lateErr
	}
	return []byte("mock-fresh"), nil
}

func TestConsoleWeComCredentialCancellation(t *testing.T) {
	t.Setenv("MISTER_MORPH_WECOM_CHAT_SECRET", "")
	for _, tc := range []struct {
		name     string
		shutdown bool
		lateErr  error
	}{
		{name: "reload discards late error", lateErr: secref.ErrOSStoreUnavailable},
		{name: "close discards late success", shutdown: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stateDir := t.TempDir()
			local := &consoleLocalRuntime{}
			supervisor := newManagedRuntimeSupervisor(local, false, false)
			// Preparing task stores starts database workers outside the lifecycle test.
			prepare := func(credential string) *managedRuntimePrepared {
				t.Helper()
				reader := viper.New()
				reader.Set("file_state_dir", stateDir)
				reader.Set("file_cache_dir", stateDir)
				reader.Set("wecom.chat.enabled", true)
				reader.Set("wecom.chat.bot_id", "test-bot")
				reader.Set("wecom.chat.secret", credential)
				prepared, err := supervisor.PrepareReload(reader)
				if err != nil {
					t.Fatal(err)
				}
				return prepared
			}
			initial := prepare(secref.OSSecretRef(staleWeComRef))
			var pending []*managedRuntimePrepared
			var replacement, recovered *managedRuntimePrepared
			if !tc.shutdown {
				for range 3 {
					pending = append(pending, prepare(secref.OSSecretRef(freshWeComRef)))
				}
				replacement = prepare("mock-replacement")
				recovered = prepare(secref.OSSecretRef(freshWeComRef))
			}
			synctest.Test(t, func(t *testing.T) {
				// Create the slot here so synctest can observe waiters blocked on it.
				supervisor.wecomOSReadSlot = make(chan struct{}, 1)
				defer supervisor.Close()
				release := make(chan struct{})
				releaseStore := sync.OnceFunc(func() { close(release) })
				defer releaseStore()
				store := &blockedWeComSecretStore{release: release, lateErr: tc.lateErr}
				supervisor.wecomSecretStore = store
				var started []string
				supervisor.runWeCom = func(ctx context.Context, _ depsutil.CommonDependencies, opts wecomruntime.Options, _ agent.Config, _ taskdomain.TaskWriter) error {
					started = append(started, opts.Secret)
					opts.OnStatus(wecomruntime.StatusOnline)
					<-ctx.Done()
					return ctx.Err()
				}
				if err := supervisor.Start(t.Context(), nil); err != nil {
					t.Fatal(err)
				}

				var siblingStarts, siblingStops int
				apply := func(prepared *managedRuntimePrepared) {
					t.Helper()
					prepared.kinds = append(prepared.kinds, managedRuntimeSlack)
					prepared.children = append(prepared.children, managedPreparedRuntime{
						kind: managedRuntimeSlack,
						run: func(ctx context.Context) error {
							siblingStarts++
							<-ctx.Done()
							siblingStops++
							return ctx.Err()
						},
					})
					done := make(chan error, 1)
					go func() { done <- supervisor.ApplyPrepared(prepared) }()
					synctest.Wait()
					select {
					case err := <-done:
						if err != nil {
							t.Fatal(err)
						}
					default:
						t.Fatal("reload is waiting for the blocked credential store")
					}
				}

				apply(initial)
				if !reflect.DeepEqual(store.reads, []string{staleWeComRef}) || len(started) != 0 {
					t.Fatal("the initial credential lookup did not block startup")
				}
				if tc.shutdown {
					closed := make(chan struct{})
					go func() {
						supervisor.Close()
						close(closed)
					}()
					synctest.Wait()
					select {
					case <-closed:
					default:
						t.Fatal("close is waiting for the blocked credential store")
					}
					releaseStore()
					synctest.Wait()
					if len(started) != 0 || local.accountDMStatusOf(managedRuntimeWeCom) != "" ||
						local.isManagedRuntimeRunning(managedRuntimeWeCom) || siblingStops != 1 {
						t.Fatal("the children remained active or a late credential affected WeCom after shutdown")
					}
					return
				}

				for _, prepared := range pending {
					apply(prepared)
				}
				if !reflect.DeepEqual(store.reads, []string{staleWeComRef}) || len(started) != 0 ||
					siblingStarts != 4 || siblingStops != 3 {
					t.Fatal("reload queued another native prompt or failed to restart the sibling")
				}
				apply(replacement)
				releaseStore()
				synctest.Wait()
				if !reflect.DeepEqual(started, []string{"mock-replacement"}) ||
					local.accountDMStatusOf(managedRuntimeWeCom) != wecomruntime.StatusOnline {
					t.Fatal("late lookup error affected the replacement")
				}

				apply(recovered)
				if !reflect.DeepEqual(store.reads, []string{staleWeComRef, freshWeComRef}) ||
					!reflect.DeepEqual(started, []string{"mock-replacement", "mock-fresh"}) {
					t.Fatal("the next lookup did not recover with a fresh credential")
				}
			})
		})
	}
}
