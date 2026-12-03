package consolecmd

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"strings"

	"github.com/quailyquaily/mistermorph/internal/channelruntime/wecom"
	"github.com/quailyquaily/mistermorph/internal/configbootstrap"
	"github.com/quailyquaily/mistermorph/internal/configsettings"
	"github.com/quailyquaily/mistermorph/internal/configstore"
	"github.com/quailyquaily/mistermorph/internal/secref"
	"gopkg.in/yaml.v3"
)

// This field is private to the WeCom settings handler. Registering it in the
// generic settings registry would expose it to the secret picker and reveal API.
var wecomFields = []configsettings.Field{{
	Path: secref.WeComWebhookPath, Kind: configsettings.KindString, Sensitive: true,
}}

func applyWeComWebhook(ctx context.Context, raw []byte, value string, store secref.OSStore) ([]byte, []string, error) {
	update := configsettings.Update{}
	if value == "" {
		update.Reset = []string{secref.WeComWebhookPath}
	} else {
		value = strings.TrimSpace(value)
		if err := wecom.ValidateWebhook(value); err != nil {
			return nil, nil, err
		}
		encoded, _ := json.Marshal(value)
		update.Changes = map[string]json.RawMessage{secref.WeComWebhookPath: encoded}
	}
	ids, err := configsettings.ProtectSecrets(ctx, &update, wecomFields, store)
	if err != nil || (value != "" && len(ids) != 1) {
		return nil, nil, errors.New("could not save the WeCom webhook in secure storage")
	}
	next, err := configsettings.Apply(raw, update, wecomFields)
	if err != nil {
		secref.DeleteOSSecrets(context.WithoutCancel(ctx), store, ids)
		return nil, nil, errors.New("could not update WeCom settings")
	}
	return next, ids, nil
}

func (s *server) handleWeComTest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	path, err := resolveConsoleConfigPath()
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "could not read WeCom settings")
		return
	}
	channel := wecom.Channel{ConfigPath: path, Store: s.secretStore, Transport: s.wecomTransport}
	if err := channel.Send(r.Context(), "Mister Morph: WeCom test message"); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, wecom.ErrNotConfigured) {
			status = http.StatusConflict
		}
		writeError(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// The config poller normally reloads the runtime on a save. The sender reads its
// destination directly, so a webhook-only edit must not interrupt running jobs.
type wecomReloadState struct {
	valid bool
	id    string
	other [sha256.Size]byte
}

func readWeComReloadState(path string) wecomReloadState {
	raw, err := configstore.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return wecomReloadState{}
	}
	doc, err := configbootstrap.LoadDocumentBytes(raw)
	if err != nil {
		return wecomReloadState{}
	}
	root, err := configbootstrap.DocumentMapping(doc)
	if err != nil {
		return wecomReloadState{}
	}
	id := wecom.SecretID(doc)
	if secrets := configbootstrap.FindMappingValue(root, "secrets"); secrets != nil && secrets.Kind == yaml.MappingNode {
		configbootstrap.DeleteMappingKey(secrets, secref.WeComWebhookKey)
		if len(secrets.Content) == 0 {
			configbootstrap.DeleteMappingKey(root, "secrets")
		}
	}
	var settings map[string]any
	if err := root.Decode(&settings); err != nil {
		return wecomReloadState{}
	}
	normalized, err := json.Marshal(settings)
	if err != nil {
		return wecomReloadState{}
	}
	return wecomReloadState{valid: true, id: id, other: sha256.Sum256(normalized)}
}

func (before wecomReloadState) onlyWebhookChanged(after wecomReloadState) bool {
	return before.valid && after.valid && before.id != after.id && before.other == after.other
}
