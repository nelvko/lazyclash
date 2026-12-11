package preferences

import (
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/profile"
)

type ClientSetting string

const (
	SubscriptionUserAgent      ClientSetting = "settings.app.userAgent"
	SubscriptionTimeout        ClientSetting = "settings.app.timeout"
	ManualDelayEndpoint        ClientSetting = "settings.app.delayURL"
	DefaultSubscriptionSeconds               = 45
	maxSubscriptionSeconds                   = 300
	maxDefaultUserAgentBytes                 = 512
	MaxManualDelayURLBytes                   = 2048
)

// ClientSettings contains only request defaults owned by LazyClash, never
// fields supplied by a subscription or used to generate a Mihomo config.
type ClientSettings struct {
	SubscriptionUserAgent      string `json:",omitempty"`
	SubscriptionTimeoutSeconds int    `json:",omitempty"`
	ManualDelayURL             string `json:",omitempty"`
}

func (p ClientSettings) UserAgent() string {
	if p.SubscriptionUserAgent != "" {
		return p.SubscriptionUserAgent
	}
	return profile.DefaultSourceUserAgent()
}

func (p ClientSettings) Timeout() time.Duration {
	return time.Duration(p.TimeoutSeconds()) * time.Second
}

func (p ClientSettings) TimeoutSeconds() int {
	if p.SubscriptionTimeoutSeconds != 0 {
		return p.SubscriptionTimeoutSeconds
	}
	return DefaultSubscriptionSeconds
}

func (p ClientSettings) DelayURL() string {
	if p.ManualDelayURL != "" {
		return p.ManualDelayURL
	}
	return controller.DefaultProxyDelayURL
}

// Value returns the saved override, not its resolved default.
func (p ClientSettings) Value(key ClientSetting) string {
	switch key {
	case SubscriptionUserAgent:
		return p.SubscriptionUserAgent
	case SubscriptionTimeout:
		if p.SubscriptionTimeoutSeconds != 0 {
			return strconv.Itoa(p.SubscriptionTimeoutSeconds)
		}
	case ManualDelayEndpoint:
		return p.ManualDelayURL
	}
	return ""
}

func (p ClientSettings) With(key ClientSetting, value string) (ClientSettings, error) {
	switch key {
	case SubscriptionUserAgent:
		p.SubscriptionUserAgent = value
	case SubscriptionTimeout:
		value = strings.Trim(value, " \t")
		p.SubscriptionTimeoutSeconds = 0
		if value != "" {
			if len(value) > 3 || strings.ContainsFunc(value, func(r rune) bool { return r < '0' || r > '9' }) {
				return ClientSettings{}, invalidSubscriptionTimeout()
			}
			n, err := strconv.Atoi(value)
			if err != nil || n == 0 {
				return ClientSettings{}, invalidSubscriptionTimeout()
			}
			p.SubscriptionTimeoutSeconds = n
		}
	case ManualDelayEndpoint:
		p.ManualDelayURL = value
	default:
		return ClientSettings{}, diagnostic.New("settings.app.invalidField", "Unknown app setting")
	}
	return p.normalized()
}

func (p ClientSettings) normalized() (ClientSettings, error) {
	if len(p.SubscriptionUserAgent) > maxDefaultUserAgentBytes {
		return ClientSettings{}, diagnostic.New("diagnostic.source.longUserAgent", "User-Agent cannot exceed %d bytes", maxDefaultUserAgentBytes)
	}
	ua, err := profile.NormalizeUserAgent(p.SubscriptionUserAgent)
	if err != nil {
		return ClientSettings{}, err
	}
	p.SubscriptionUserAgent = ua
	if p.SubscriptionTimeoutSeconds < 0 || p.SubscriptionTimeoutSeconds > maxSubscriptionSeconds {
		return ClientSettings{}, invalidSubscriptionTimeout()
	}
	if p.SubscriptionTimeoutSeconds == DefaultSubscriptionSeconds {
		p.SubscriptionTimeoutSeconds = 0
	}
	delay, err := normalizeManualDelayURL(p.ManualDelayURL)
	if err != nil {
		return ClientSettings{}, err
	}
	p.ManualDelayURL = delay
	if delay == controller.DefaultProxyDelayURL {
		p.ManualDelayURL = ""
	}
	return p, nil
}

func invalidSubscriptionTimeout() error {
	return diagnostic.New("settings.app.invalidTimeout", "Enter a whole number of seconds from 1 to %d", maxSubscriptionSeconds)
}

func normalizeManualDelayURL(value string) (string, error) {
	value = strings.Trim(value, " \t")
	if value == "" {
		return "", nil
	}
	invalid := func() (string, error) {
		return "", diagnostic.New("settings.app.invalidDelayURL", "Enter a complete HTTP(S) URL without credentials or a fragment")
	}
	if len(value) > MaxManualDelayURLBytes || !utf8.ValidString(value) || strings.ContainsRune(value, '#') ||
		strings.ContainsFunc(value, func(r rune) bool {
			return unicode.IsControl(r) || unicode.IsSpace(r) || unicode.Is(unicode.Cf, r)
		}) {
		return invalid()
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Opaque != "" || u.Hostname() == "" ||
		u.User != nil || strings.HasSuffix(u.Host, ":") {
		return invalid()
	}
	host := strings.TrimSuffix(u.Hostname(), ".")
	if _, err := netip.ParseAddr(host); err != nil && (strings.HasPrefix(u.Host, "[") || !validWebsiteHost(host)) {
		return invalid()
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.ParseUint(port, 10, 16); err != nil || n == 0 {
			return invalid()
		}
	}
	return u.String(), nil
}
