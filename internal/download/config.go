// Package download applies one download method to all Mihomo requests.
package download

import (
	"bytes"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

const (
	MethodDirect      = "direct"
	MethodEnvironment = "environment"
	MethodAccelerated = "accelerated"
	MethodProxy       = "proxy"
)

// Config selects one route for version queries and release files.
// Accelerators receive the complete original GitHub URL after Prefix.
type Config struct {
	Method   string `json:"method"`
	Prefix   string `json:"prefix,omitempty"`
	ProxyURL string `json:"proxy_url,omitempty"`
}

// Migrate only legacy routes that have an exact equivalent. Unsupported stored
// settings must not silently become direct connections.
func (c *Config) UnmarshalJSON(raw []byte) error {
	var stored struct {
		Method    json.RawMessage `json:"method"`
		Prefix    string          `json:"prefix"`
		Source    json.RawMessage `json:"source"`
		ProxyMode json.RawMessage `json:"proxy_mode"`
		Mirror    json.RawMessage `json:"mirror"`
		ProxyURL  json.RawMessage `json:"proxy_url"`
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	invalid := diagnostic.New("diagnostic.network.configJSON", "download settings contain unsupported fields or invalid JSON")
	if err := decoder.Decode(&stored); err != nil {
		return invalid
	}
	var decoded Config
	legacy := len(stored.Source) > 0 || len(stored.ProxyMode) > 0 || len(stored.Mirror) > 0
	if !legacy {
		if len(stored.Method) > 0 && json.Unmarshal(stored.Method, &decoded.Method) != nil {
			return invalid
		}
		if decoded.Method != "" {
			decoded.Prefix = stored.Prefix
		}
		if len(stored.ProxyURL) > 0 && (decoded.Method == "" || json.Unmarshal(stored.ProxyURL, &decoded.ProxyURL) != nil) {
			return invalid
		}
	} else {
		if len(stored.Method) > 0 {
			return invalid
		}
		// Old writers omitted inactive optional fields. Empty values are also
		// harmless, but configured mirrors or custom proxies cannot be migrated.
		for _, field := range []json.RawMessage{stored.Mirror, stored.ProxyURL} {
			var value string
			if len(field) > 0 && (json.Unmarshal(field, &value) != nil || value != "") {
				return invalid
			}
		}
		var source, proxy string
		if json.Unmarshal(stored.Source, &source) != nil || json.Unmarshal(stored.ProxyMode, &proxy) != nil {
			return invalid
		}
		switch {
		case source == "official" && proxy == "none":
			decoded.Method = MethodDirect
		case source == "official" && proxy == "environment":
			decoded.Method = MethodEnvironment
		case source == "prefix" && proxy == "none":
			decoded.Method = MethodAccelerated
			decoded.Prefix = stored.Prefix
		default:
			return invalid
		}
	}
	*c = decoded
	return nil
}

func (c Config) Normalized() Config {
	if c.Method == "" {
		c.Method = MethodDirect
	}
	c.Prefix = strings.TrimSpace(c.Prefix)
	if c.Prefix != "" {
		c.Prefix = strings.TrimRight(c.Prefix, "/") + "/"
	}
	c.ProxyURL = strings.TrimSpace(c.ProxyURL)
	return c
}

// WithMethod selects a download method, using the preset accelerator until
// the user has supplied their own address.
func (c Config) WithMethod(method string) Config {
	c.Method = method
	if method == MethodAccelerated && c.Prefix == "" {
		c.Prefix = "https://gh-proxy.org/"
	}
	return c
}

// WithRoute applies the selected route and its address. Other saved addresses
// survive switching modes, and inactive draft fields never enter preferences.
func (c Config) WithRoute(selected Config) Config {
	selected = selected.Normalized()
	c.Method = selected.Method
	switch c.Method {
	case MethodAccelerated:
		c.Prefix = selected.Prefix
	case MethodProxy:
		c.ProxyURL = selected.ProxyURL
	}
	return c
}

func webURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.Fragment != "" {
		return nil, diagnostic.New("diagnostic.network.absoluteURL", "expected an absolute HTTP(S) URL without a fragment")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return nil, diagnostic.New("diagnostic.network.urlPort", "invalid URL port")
		}
	}
	return u, nil
}
func proxyURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	invalid := diagnostic.New("diagnostic.network.proxyURL", "use an HTTP, HTTPS, SOCKS5 or SOCKS5H proxy address without a path, query or fragment")
	if err != nil || u.Hostname() == "" || strings.ContainsAny(raw, "?#") {
		return nil, invalid
	}
	switch u.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return nil, invalid
	}
	if path := u.EscapedPath(); path != "" && path != "/" {
		return nil, invalid
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return nil, diagnostic.New("diagnostic.network.proxyPort", "invalid proxy port")
		}
	}
	return u, nil
}

func (c Config) Validate() error {
	return c.validate(false)
}

// ValidateForSave checks the active route and every address that will be
// written, including previously saved addresses for inactive routes.
func (c Config) ValidateForSave() error {
	return c.validate(true)
}

func (c Config) validate(forSave bool) error {
	c = c.Normalized()
	switch c.Method {
	case MethodDirect, MethodEnvironment, MethodAccelerated, MethodProxy:
	default:
		return diagnostic.New("diagnostic.network.method", "download method must be direct, accelerated, proxy or environment")
	}
	if c.Method == MethodProxy || (forSave && c.ProxyURL != "") {
		u, err := proxyURL(c.ProxyURL)
		if err != nil {
			return err
		}
		if forSave && u.User != nil {
			return diagnostic.New("diagnostic.preferences.proxyCredentials", "remove the username and password from the proxy address before saving")
		}
	}
	if c.Method == MethodAccelerated || (forSave && c.Prefix != "") {
		u, err := webURL(c.Prefix)
		if err != nil {
			return diagnostic.New("diagnostic.network.prefixURL", "invalid GitHub acceleration prefix URL")
		}
		if u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(c.Prefix, "{}") {
			return diagnostic.New("diagnostic.network.prefixPlain", "acceleration prefix must be a plain HTTP(S) URL without credentials, query parameters or placeholders")
		}
		if forSave {
			// Unknown path components can themselves be private tokens.
			for _, part := range strings.Split(u.Path, "/") {
				switch part {
				case "", "proxy", "github", "github.com", "gh", "cache", "MetaCubeX", "mihomo", "releases", "release", "download", "downloads":
				default:
					return diagnostic.New("diagnostic.preferences.privatePath", "use a public acceleration prefix without private path components to save it")
				}
			}
		}
	}
	return nil
}

// URL produces the actual request URL. It deliberately uses concatenation:
// path.Join would damage the nested https:// used by GitHub accelerators.
func (c Config) URL(original string) (string, error) {
	if err := c.Validate(); err != nil {
		return "", err
	}
	c = c.Normalized()
	if _, err := webURL(original); err != nil {
		return "", diagnostic.New("diagnostic.network.resultURL", "invalid download request URL")
	}
	result := original
	if c.Method == MethodAccelerated {
		result = c.Prefix + original
	}
	if _, err := webURL(result); err != nil {
		return "", diagnostic.New("diagnostic.network.resultURL", "invalid download request URL")
	}
	return result, nil
}

// RedactedURL omits credentials and paths, where subscription and proxy tokens
// can also live. It is suitable for previews and ordinary diagnostics.
func RedactedURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Scheme == "" {
		return "[URL withheld]"
	}
	result := u.Scheme + "://" + u.Host
	if u.Path != "" && u.Path != "/" {
		result += "/…"
	}
	if u.RawQuery != "" {
		result += "?[redacted]"
	}
	return result
}

// Error carries a stable category without retaining a sensitive URL or body.
