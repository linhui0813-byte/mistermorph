package daemonruntime

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/quailyquaily/mistermorph/internal/agentsettings"
	"github.com/quailyquaily/mistermorph/internal/coderusage"
	"github.com/quailyquaily/mistermorph/internal/llmstats"
	"github.com/quailyquaily/mistermorph/internal/shellenv"
)

// findCoderCommand and readCoderQuota are the CLI lookups the quota routes use (tests replace
// them): Codex's app server, Claude Code's /usage, the Antigravity CLI's /usage, Grok Build's
// `grok usage --json`; none uses quota.
// The CLIs are found and started as the coder tool does it: in the bash tool's environment, with
// the coder's PATH.
var (
	// coderEnvFromSettings reads the coder's environment settings for a request.
	coderEnvFromSettings = func(settings agentsettings.Reader) shellenv.CoderEnv {
		return shellenv.CoderEnvFromConfig(settings)
	}
	findCoderCommand = func(backend string, coderEnv shellenv.CoderEnv) (string, []string, error) {
		return coderEnv.Command(backend)
	}
	readCoderQuota = func(ctx context.Context, backend string, coderEnv shellenv.CoderEnv) (coderusage.Quota, error) {
		command, env, err := findCoderCommand(backend, coderEnv)
		if err != nil {
			return coderusage.Quota{}, err
		}
		switch backend {
		case coderusage.BackendClaude:
			return coderusage.ReadClaudeQuota(ctx, command, env)
		case coderusage.BackendAgy:
			return coderusage.ReadAgyQuota(ctx, command, env)
		case coderusage.BackendGrok:
			return coderusage.ReadGrokQuota(ctx, command, env)
		case coderusage.BackendCodex:
			return coderusage.ReadCodexQuota(ctx, command, env)
		}
		// A coder without a quota read is never read as another one's.
		return coderusage.Quota{}, fmt.Errorf("%s reports no quota", backend)
	}
)

type coderQuotaPayload = coderusage.QuotaPayload

// registerCoderQuotaRoutes serves the local coding CLIs' subscription quotas: GET returns saved
// readings other than Grok, and POST reads installed coders in parallel. A Grok value is
// shown only when it came from this request, not from a potentially different sign-in.
func registerCoderQuotaRoutes(mux *http.ServeMux, authToken string, openStore func(context.Context) (*llmstats.UsageStore, error), settings agentsettings.Reader, instanceID string) {
	serve := func(w http.ResponseWriter, r *http.Request, refresh bool) {
		if !checkAuth(r, authToken) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		coderEnv := coderEnvFromSettings(settings)
		payload := coderQuotaPayload{Available: map[string]bool{}}
		for _, backend := range coderusage.Backends {
			_, _, err := findCoderCommand(backend, coderEnv)
			payload.Available[backend] = err == nil
		}
		share := coderusage.GrokQuotaShare{
			Pool: settings.GetString("tools.coder.grok_quota_share.pool"), InstanceID: instanceID,
			Source: settings.GetBool("tools.coder.grok_quota_share.source"),
		}
		if share.Valid() && payload.Available[coderusage.BackendGrok] {
			payload.GrokShare = &share
		}
		if refresh {
			payload.GrokMode = r.URL.Query().Get("grok")
			switch payload.GrokMode {
			case "", coderusage.GrokOnly, coderusage.GrokSkip:
			default:
				http.Error(w, "invalid Grok refresh mode", http.StatusBadRequest)
				return
			}
		}
		var store *llmstats.UsageStore
		var err error
		if payload.GrokMode != coderusage.GrokOnly {
			store, err = openStore(r.Context())
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			defer func() { _ = store.Close() }()
		}
		var freshGrok *coderusage.Quota
		if refresh {
			var mu sync.Mutex
			var wg sync.WaitGroup
			for _, backend := range coderusage.Backends {
				if !payload.Available[backend] ||
					(payload.GrokMode == coderusage.GrokOnly && backend != coderusage.BackendGrok) ||
					(payload.GrokMode == coderusage.GrokSkip && backend == coderusage.BackendGrok) {
					continue
				}
				wg.Add(1)
				go func() {
					defer wg.Done()
					quota, err := readCoderQuota(r.Context(), backend, coderEnv)
					mu.Lock()
					defer mu.Unlock()
					if err == nil {
						if backend != coderusage.BackendGrok || payload.GrokMode != coderusage.GrokOnly {
							err = coderusage.StoreQuota(r.Context(), store, quota)
						}
						if err == nil && backend == coderusage.BackendGrok {
							freshGrok = &quota
						}
					}
					switch {
					case err == nil:
					case coderusage.IsQuotaNote(err):
						// Nothing to read is not a failed read: said once, plainly.
						if payload.Notes == nil {
							payload.Notes = map[string]string{}
						}
						payload.Notes[backend] = err.Error()
					default:
						if payload.Errors == nil {
							payload.Errors = map[string]string{}
						}
						payload.Errors[backend] = err.Error()
					}
				}()
			}
			wg.Wait()
		}
		if payload.GrokMode != coderusage.GrokOnly {
			payload.Quotas, err = coderusage.LoadQuotas(r.Context(), store)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		// Never reuse a database row from a prior or concurrent Grok sign-in.
		payload.Quotas = slices.DeleteFunc(payload.Quotas, func(q coderusage.Quota) bool {
			return q.Backend == coderusage.BackendGrok
		})
		if freshGrok != nil {
			payload.Quotas = append(payload.Quotas, *freshGrok)
			slices.SortFunc(payload.Quotas, func(a, b coderusage.Quota) int {
				return strings.Compare(a.Backend, b.Backend)
			})
		}
		if payload.Quotas == nil {
			payload.Quotas = []coderusage.Quota{}
		}
		payload.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(payload)
	}
	mux.HandleFunc(coderusage.QuotaPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		serve(w, r, false)
	})
	mux.HandleFunc(coderusage.QuotaRefreshPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		serve(w, r, true)
	})
}
