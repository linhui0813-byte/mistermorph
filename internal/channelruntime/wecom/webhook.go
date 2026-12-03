// Package wecom sends outbound messages to a WeCom group bot.
package wecom

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/quailyquaily/mistermorph/internal/configbootstrap"
	"github.com/quailyquaily/mistermorph/internal/configstore"
	"github.com/quailyquaily/mistermorph/internal/pathutil"
	"github.com/quailyquaily/mistermorph/internal/secref"
	"gopkg.in/yaml.v3"
)

var (
	webhookPattern    = regexp.MustCompile(`^https://qyapi\.weixin\.qq\.com/cgi-bin/webhook/send\?key=[A-Za-z0-9_-]{1,256}$`)
	ErrInvalidWebhook = errors.New("enter an HTTPS WeCom group bot webhook with a key")
	ErrNotConfigured  = errors.New("WeCom webhook is not configured")
	errUnavailable    = errors.New("WeCom webhook could not be read from secure storage")
)

// ValidateWebhook accepts exactly the official group-bot endpoint and one opaque key.
func ValidateWebhook(value string) error {
	if !webhookPattern.MatchString(value) {
		return ErrInvalidWebhook
	}
	return nil
}

// SecretID reads a reference written by Settings. Plaintext and other kinds of references
// are deliberately ignored.
func SecretID(doc *yaml.Node) string {
	root, err := configbootstrap.DocumentMapping(doc)
	if err != nil {
		return ""
	}
	node := configbootstrap.FindMappingValue(configbootstrap.FindMappingValue(root, "secrets"), secref.WeComWebhookKey)
	if node == nil || node.Kind != yaml.ScalarNode {
		return ""
	}
	ref, ok := secref.ParseSingleRef(node.Value)
	if !ok || ref.Kind != secref.RefKindOS {
		return ""
	}
	return ref.SecretID
}

// ConfigPath returns the backing config of a runner or its Jobs API.
func ConfigPath(reader interface {
	GetString(string) string
	ConfigFileUsed() string
}) string {
	if reader == nil {
		return ""
	}
	path := strings.TrimSpace(reader.ConfigFileUsed())
	if path == "" {
		path = strings.TrimSpace(reader.GetString("config"))
	}
	return pathutil.ExpandHomePath(path)
}

// Channel reads the instance's current destination on every send so replacements and
// removals take effect for Jobs without restarting the scheduler.
type Channel struct {
	ConfigPath string
	Store      secref.OSStore
	Transport  http.RoundTripper
}

func (c Channel) Configured() bool {
	_, err := c.secretID()
	return err == nil
}

func (c Channel) secretID() (string, error) {
	if c.ConfigPath == "" {
		return "", ErrNotConfigured
	}
	raw, err := configstore.ReadFile(c.ConfigPath)
	if os.IsNotExist(err) {
		return "", ErrNotConfigured
	}
	if err != nil {
		return "", errUnavailable
	}
	doc, err := configbootstrap.LoadDocumentBytes(raw)
	if err != nil {
		return "", errUnavailable
	}
	id := SecretID(doc)
	if id == "" {
		return "", ErrNotConfigured
	}
	return id, nil
}

func (c Channel) Send(ctx context.Context, message string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	id, err := c.secretID()
	if err != nil {
		return err
	}
	store := c.Store
	if store == nil {
		store = secref.NewOSStore()
	}
	if store == nil {
		return errUnavailable
	}
	value, err := store.Get(ctx, id)
	if errors.Is(err, secref.ErrOSSecretNotFound) {
		// Settings may have committed a replacement and deleted the old keyring entry.
		currentID, readErr := c.secretID()
		if readErr != nil {
			return readErr
		}
		if currentID != id {
			value, err = store.Get(ctx, currentID)
		}
	}
	if err != nil {
		return errUnavailable
	}
	webhook := string(value)
	if err := ValidateWebhook(webhook); err != nil {
		return errUnavailable
	}

	// Keep arbitrary job titles from carrying the destination into the message.
	key := webhook[strings.LastIndex(webhook, "=")+1:]
	message = strings.ReplaceAll(strings.ReplaceAll(message, webhook, "[redacted]"), key, "[redacted]")
	if len(message) > 2048 {
		end := 2048
		for !utf8.RuneStart(message[end]) {
			end--
		}
		message = message[:end]
	}
	body, err := json.Marshal(map[string]any{
		"msgtype": "text",
		"text":    map[string]string{"content": message},
	})
	if err != nil {
		return errors.New("could not encode WeCom message")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, bytes.NewReader(body))
	if err != nil {
		return ErrInvalidWebhook
	}
	req.Header.Set("Content-Type", "application/json")
	client := http.Client{
		Transport: c.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("could not reach WeCom")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("WeCom returned HTTP status %d", res.StatusCode)
	}
	var result struct {
		Code *int `json:"errcode"`
	}
	reply, err := io.ReadAll(io.LimitReader(res.Body, 16<<10))
	if err != nil || json.Unmarshal(reply, &result) != nil || result.Code == nil {
		return errors.New("WeCom returned an invalid response")
	}
	if *result.Code != 0 {
		return fmt.Errorf("WeCom rejected the message (code %d)", *result.Code)
	}
	return nil
}
