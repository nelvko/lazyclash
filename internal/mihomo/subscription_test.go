package mihomo

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

func TestNormalizeSubscriptionPreservesSourceYAML(t *testing.T) {
	// Its standard Base64 form contains both '+' and '/' and needs padding.
	raw := []byte("mode: rule\r\n#??? ~~~\r\n")
	got, err := NormalizeSubscription(raw)
	if err != nil || !bytes.Equal(got, raw) {
		t.Fatalf("native YAML changed or failed: %v", err)
	}
	for _, tc := range []struct {
		name     string
		encoding *base64.Encoding
	}{
		{"standard", base64.StdEncoding}, {"standard-unpadded", base64.RawStdEncoding},
		{"url", base64.URLEncoding}, {"url-unpadded", base64.RawURLEncoding},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := tc.encoding.EncodeToString(raw)
			got, err := NormalizeSubscription([]byte(" \n" + body[:12] + "\r\n" + body[12:] + "\n"))
			if err != nil || !bytes.Equal(got, raw) {
				t.Fatalf("wrapped YAML changed or failed: %v", err)
			}
		})
	}
}

func TestNormalizeSubscriptionReportsSafeFormatErrors(t *testing.T) {
	links := " \nSS://private@node.invalid\r\n\r\nvless://private@node.invalid#node\n"
	for _, tc := range []struct{ name, raw, code string }{
		{"node-links", links, "diagnostic.config.nodeLinks"},
		{"encoded-links", base64.RawURLEncoding.EncodeToString([]byte(links)), "diagnostic.config.nodeLinks"},
		{"mixed-lines", "ss://private\nerror downloading subscription\n", "diagnostic.config.yamlMapping"},
		{"ordinary-url", "https://example.invalid/?token=private", "diagnostic.config.yamlMapping"},
		{"malformed-envelope", "bW9kZTogcnVsZQ===private", "diagnostic.config.yamlMapping"},
		{"double-envelope", base64.StdEncoding.EncodeToString([]byte(base64.StdEncoding.EncodeToString([]byte(DefaultProfile)))), "diagnostic.config.yamlMapping"},
		{"duplicate-keys", "mode: rule\nmode: private", "diagnostic.config.yamlMapping"},
		{"multiple-documents", "mode: rule\n---\nmode: private", "diagnostic.config.yamlDocuments"},
		{"wrong-container", "proxies: private", "diagnostic.config.list"},
		{"other-core", base64.StdEncoding.EncodeToString([]byte(`{"outbounds":[{"tag":"private"}]}`)), "diagnostic.config.otherCore"},
		{"error-object", `{"message":"private"}`, "diagnostic.config.noFields"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeSubscription([]byte(tc.raw))
			var d *diagnostic.Error
			if got != nil || !errors.As(err, &d) || d.Code != tc.code || strings.Contains(err.Error(), "private") {
				t.Fatalf("wanted safe %s diagnostic, got %v", tc.code, err)
			}
		})
	}
}

func TestNormalizeSubscriptionChecksSizeBeforeUnwrapping(t *testing.T) {
	body := base64.StdEncoding.AppendEncode(nil, []byte(DefaultProfile))
	body = append(body, bytes.Repeat([]byte{'\n'}, MaxConfigSize-len(body))...)
	if got, err := NormalizeSubscription(body); err != nil || string(got) != DefaultProfile {
		t.Fatalf("subscription at size limit failed: %v", err)
	}
	var d *diagnostic.Error
	if _, err := NormalizeSubscription(append(body, '\n')); !errors.As(err, &d) || d.Code != "diagnostic.config.yamlSize" {
		t.Fatalf("oversized encoded subscription returned %v", err)
	}
}
