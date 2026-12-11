package preferences

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
)

func TestClientSettingsDefaultsAndValidation(t *testing.T) {
	var defaults ClientSettings
	if defaults.UserAgent() != profile.DefaultSourceUserAgent() || defaults.Timeout() != 45*time.Second ||
		defaults.DelayURL() != controller.DefaultProxyDelayURL {
		t.Fatalf("wrong initial defaults: %+v", defaults)
	}
	for _, tc := range []struct {
		key ClientSetting
		bad []string
	}{
		{SubscriptionUserAgent, []string{"private\r\nX-Test: value", "\x1bbad", strings.Repeat("字", 180)}},
		{SubscriptionTimeout, []string{"0", "-1", "+1", "1.0", "1s", "２", "301", "1 2", "1\n"}},
		{ManualDelayEndpoint, []string{"example.test", "file:///a", "https:/x", "https://", "https://x:", "https://x:65536",
			"http://user:secret@x/", "https://x/#", "https://x/#private", "https://x/a\u202eb", "https://x/\tprivate", strings.Repeat("x", 2049)}},
	} {
		for _, v := range tc.bad {
			if _, err := defaults.With(tc.key, v); err == nil || strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "private") {
				t.Fatalf("%s accepted or exposed invalid input %q: %v", tc.key, v, err)
			}
		}
	}
	valid := map[ClientSetting]string{SubscriptionUserAgent: "Fixture/custom (test)", SubscriptionTimeout: "1",
		ManualDelayEndpoint: "http://[::1]:8080/probe?status=204"}
	p := defaults
	for key, value := range valid {
		next, err := p.With(key, " "+value+" ")
		if err != nil || next.Value(key) != value {
			t.Fatalf("invalid save %s=%q: %+v %v", key, value, next, err)
		}
		p = next
	}
	for key := range valid {
		next, err := p.With(key, "")
		if err != nil || next.Value(key) != "" {
			t.Fatalf("invalid reset %s: %+v %v", key, next, err)
		}
		p = next
	}
	if p != defaults {
		t.Fatalf("reset did not restore defaults: %+v", p)
	}
}

func TestInvalidClientSettingsAreNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, Filename)
	original, err := json.Marshal(Values{Client: ClientSettings{ManualDelayURL: "http://user:private@host"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f, original, 0600); err != nil {
		t.Fatal(err)
	}
	if err := Edit(t.Context(), dir, dir, func(p *Values) error { p.Theme = ThemeLight; return nil }); err == nil {
		t.Fatal("invalid file was accepted")
	}
	raw, err := os.ReadFile(f)
	if err != nil || string(raw) != string(original) {
		t.Fatalf("invalid file overwritten: %v", err)
	}
}
