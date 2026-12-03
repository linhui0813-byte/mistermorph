package wecom

import (
	"errors"
	"strings"
	"testing"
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
