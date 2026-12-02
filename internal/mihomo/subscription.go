package mihomo

import (
	"bytes"
	"encoding/base64"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

// NormalizeSubscription returns the original Mihomo YAML, unwrapping at most
// one Base64 layer from a remote subscription. It does not rewrite the source.
func NormalizeSubscription(raw []byte) ([]byte, error) {
	if len(raw) > MaxConfigSize {
		return nil, ValidateSource(raw)
	}
	body := bytes.TrimSpace(raw)
	if len(body) > 0 && bytes.IndexByte(body, ':') < 0 {
		// A colon rules out both Base64 alphabets, so regular YAML and node
		// links never need a decoding buffer.
		encoding := base64.StdEncoding
		if bytes.ContainsAny(body, "-_") {
			encoding = base64.URLEncoding
		}
		if body[len(body)-1] != '=' {
			encoding = encoding.WithPadding(base64.NoPadding)
		}
		if decoded, err := encoding.AppendDecode(nil, body); err == nil {
			raw = decoded
		}
	}
	if isNodeLinkList(raw) {
		return nil, diagnostic.New("diagnostic.config.nodeLinks", "subscription contains node sharing links; request a Clash/Mihomo YAML subscription from the provider")
	}
	if err := ValidateSource(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func isNodeLinkList(raw []byte) bool {
	found := false
	for line := range bytes.Lines(raw) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		scheme, address, ok := bytes.Cut(line, []byte("://"))
		if !ok || len(scheme) > len("hysteria2+realm") || len(address) == 0 || bytes.ContainsAny(address, " \t") {
			return false
		}
		switch strings.ToLower(string(scheme)) {
		case "ss", "ssr", "vmess", "vless", "trojan", "hysteria", "hysteria2", "hy2", "hysteria2+realm", "hy2+realm",
			"tuic", "anytls", "socks", "socks5", "socks5+tls", "snell", "wireguard", "wg", "mieru":
			found = true
		default:
			return false
		}
	}
	return found
}
