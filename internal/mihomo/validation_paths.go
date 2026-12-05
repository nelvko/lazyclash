package mihomo

import (
	"path/filepath"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"gopkg.in/yaml.v3"
)

// ValidationConfig keeps -d-relative semantics in an isolated copy of the
// runtime. Only native path fields can refer to copied assets: an identical
// string used as a password, HTTP header or node name is still literal data.
func ValidationConfig(raw []byte, live string) ([]byte, error) {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return nil, err
	}
	changed := false
	paths := func(value any, fields ...string) {
		obj, _ := value.(map[string]any)
		for _, field := range fields {
			key := validationPathKey(obj, field)
			path, ok := obj[key].(string)
			if !ok || !filepath.IsAbs(path) {
				continue
			}
			relative, err := filepath.Rel(live, path)
			if err == nil && filepath.IsLocal(relative) {
				obj[key] = relative
				changed = true
			}
		}
	}
	proxies := func(value any) {
		entries, _ := value.([]any)
		for _, entry := range entries {
			proxy, _ := entry.(map[string]any)
			switch proxy["type"] {
			case "ssh":
				paths(proxy, "private-key")
			case "socks5", "http", "hysteria", "hysteria2", "tuic", "vmess", "vless", "anytls", "gost-relay", "trojan", "trusttunnel":
				paths(proxy, "private-key", "certificate")
				if proxy["type"] == "hysteria2" {
					paths(proxy[validationPathKey(proxy, "realm-opts")], "private-key", "certificate")
				}
				if proxy["type"] == "vless" {
					xhttp, _ := proxy[validationPathKey(proxy, "xhttp-opts")].(map[string]any)
					paths(xhttp[validationPathKey(xhttp, "download-settings")], "private-key", "certificate")
				}
			case "easytier", "tailscale":
				paths(proxy, "state-dir")
			case "zerotier":
				paths(proxy, "state-dir", "planet")
			}
		}
	}
	paths(cfg["tls"], "certificate", "private-key", "client-auth-cert", "ech-key")
	proxies(cfg["proxies"])
	for _, key := range []string{"proxy-providers", "rule-providers"} {
		providers, _ := cfg[key].(map[string]any)
		for _, item := range providers {
			provider, _ := item.(map[string]any)
			paths(provider, "path")
			if key == "proxy-providers" {
				proxies(provider[validationPathKey(provider, "payload")])
			}
		}
	}
	if !changed {
		return raw, nil
	}
	out, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, diagnostic.New("diagnostic.config.buildEncoding", "cannot encode Mihomo build inputs")
	}
	return out, nil
}

// Mihomo's native proxy/provider option decoder falls back to case-insensitive
// comparison and treats underscores like hyphens when no exact tag exists.
func validationPathKey(obj map[string]any, field string) string {
	if _, ok := obj[field]; !ok {
		for key := range obj {
			if strings.EqualFold(strings.ReplaceAll(key, "_", "-"), field) {
				return key
			}
		}
	}
	return field
}
