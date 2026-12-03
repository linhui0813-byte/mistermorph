package wecom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/quailyquaily/mistermorph/internal/configstore"
	"github.com/quailyquaily/mistermorph/internal/secref"
)

func TestValidateWebhookDestination(t *testing.T) {
	const prefix = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send"
	const key = "test-webhook-key"
	if err := ValidateWebhook(prefix + "?key=" + key); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{
		"not a URL", prefix, prefix + "?key=", prefix + "?key=" + key + "#fragment",
		prefix + "?key=" + key + "&key=other", prefix + "?key=" + key + "&extra=1",
		prefix + "?key=%0a" + key, prefix + "/?key=" + key, prefix + "?key=" + key + "\n",
		strings.Replace(prefix, "https", "http", 1) + "?key=" + key,
		strings.Replace(prefix, ".com", ".com.evil.invalid", 1) + "?key=" + key,
		strings.Replace(prefix, ".com", ".com:443", 1) + "?key=" + key,
		strings.Replace(prefix, "://", "://user@", 1) + "?key=" + key,
	} {
		if err := ValidateWebhook(raw); !errors.Is(err, ErrInvalidWebhook) || strings.Contains(err.Error(), key) {
			t.Errorf("unexpected validation result for a malformed fixture: %v", err)
		}
	}
}

type webhookGetStore struct {
	secref.OSStore
	get func(context.Context, string) ([]byte, error)
}

func (s webhookGetStore) Get(ctx context.Context, id string) ([]byte, error) {
	return s.get(ctx, id)
}

type webhookTestTransport func(*http.Request) (*http.Response, error)

func (f webhookTestTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func TestSendReReadsWebhookReferenceAfterMissingSecret(t *testing.T) {
	const (
		oldID       = "fixture-old-webhook-reference"
		newID       = "fixture-new-webhook-reference"
		thirdID     = "fixture-third-webhook-reference"
		destination = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=fixture-new"
	)
	for _, tc := range []struct {
		name         string
		currentID    string
		getErr       error
		replaceAgain bool
		wantLookups  []string
		wantPosts    []string
		wantErr      error
	}{
		{
			name:        "rotated",
			currentID:   newID,
			getErr:      fmt.Errorf("first lookup: %w", secref.ErrOSSecretNotFound),
			wantLookups: []string{oldID, newID},
			wantPosts:   []string{destination},
		},
		{
			name:        "reference unchanged",
			currentID:   oldID,
			getErr:      secref.ErrOSSecretNotFound,
			wantLookups: []string{oldID},
			wantErr:     errUnavailable,
		},
		{
			name:        "removed",
			getErr:      secref.ErrOSSecretNotFound,
			wantLookups: []string{oldID},
			wantErr:     ErrNotConfigured,
		},
		{
			name:        "storage failure",
			currentID:   newID,
			getErr:      secref.ErrOSStoreUnavailable,
			wantLookups: []string{oldID},
			wantErr:     errUnavailable,
		},
		{
			name:         "rotated again during retry",
			currentID:    newID,
			getErr:       secref.ErrOSSecretNotFound,
			replaceAgain: true,
			wantLookups:  []string{oldID, newID},
			wantErr:      errUnavailable,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := configstore.DBConfigPath(t.TempDir())
			writeRef := func(id string) {
				t.Helper()
				raw := "{}\n"
				if id != "" {
					raw = "secrets:\n  " + secref.WeComWebhookKey + ": " + secref.OSSecretRef(id) + "\n"
				}
				if err := configstore.WriteFile(path, []byte(raw)); err != nil {
					t.Fatal(err)
				}
			}
			writeRef(oldID)

			var lookups, posts []string
			channel := Channel{
				ConfigPath: path,
				Store: webhookGetStore{get: func(_ context.Context, id string) ([]byte, error) {
					lookups = append(lookups, id)
					switch id {
					case oldID:
						// Settings commits the new config and deletes the old secret before Get returns.
						writeRef(tc.currentID)
						return nil, tc.getErr
					case newID:
						if tc.replaceAgain {
							writeRef(thirdID)
							return nil, secref.ErrOSSecretNotFound
						}
						return []byte(destination), nil
					default:
						t.Fatalf("unexpected secret lookup: %q", id)
						return nil, nil
					}
				}},
				Transport: webhookTestTransport(func(req *http.Request) (*http.Response, error) {
					defer req.Body.Close()
					if req.Method != http.MethodPost {
						t.Errorf("method = %s, want POST", req.Method)
					}
					posts = append(posts, req.URL.String())
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0}`))}, nil
				}),
			}
			if err := channel.Send(context.Background(), "Job finished"); !errors.Is(err, tc.wantErr) {
				t.Errorf("Send() error = %v, want %v", err, tc.wantErr)
			}
			if !slices.Equal(lookups, tc.wantLookups) {
				t.Errorf("secret lookups = %v, want %v", lookups, tc.wantLookups)
			}
			if !slices.Equal(posts, tc.wantPosts) {
				t.Errorf("POST destinations = %v, want %v", posts, tc.wantPosts)
			}
		})
	}
}
