package mihomo

import (
	"bytes"
	"io"
	"slices"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"gopkg.in/yaml.v3"
)

// CheckOverride validates the document independently of its subscription.
func CheckOverride(raw []byte) error {
	_, err := decodeOverride(raw)
	return err
}

func decodeOverride(raw []byte) (map[string]any, error) {
	if len(raw) > MaxConfigSize {
		return nil, diagnostic.New("diagnostic.config.overrideSize", "YAML override exceeds 8 MiB")
	}
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc yaml.Node
	err := decoder.Decode(&doc)
	if err == io.EOF {
		return nil, nil
	}
	invalid := func() error {
		return diagnostic.New("diagnostic.config.overridesMapping", "override must be one YAML mapping with unique keys")
	}
	if err != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return nil, invalid()
	}
	if err := decoder.Decode(&yaml.Node{}); err != io.EOF {
		return nil, invalid()
	}
	if !standardYAMLTags(&doc) {
		return nil, diagnostic.New("diagnostic.config.overrideTag", "YAML overrides only accept standard YAML tags")
	}
	var fields map[string]any
	if err := doc.Decode(&fields); err != nil || fields == nil {
		return nil, invalid()
	}
	for _, key := range []string{"set", "prepend-rules", "append-rules"} {
		if _, exists := fields[key]; exists {
			return nil, diagnostic.New("diagnostic.config.overrideLegacy", "override contains retired field %s. Use native Mihomo fields and the configuration editors", key)
		}
	}
	return fields, nil
}

func standardYAMLTags(node *yaml.Node) bool {
	switch node.ShortTag() {
	case "", "!!map", "!!seq", "!!str", "!!null", "!!bool", "!!int", "!!float",
		"!!timestamp", "!!binary", "!!merge", "!!set", "!!omap", "!!pairs":
	default:
		return false
	}
	for _, child := range node.Content {
		if !standardYAMLTags(child) {
			return false
		}
	}
	return true
}

func applyOverrideLayers(cfg map[string]any, global, profile []byte, report *ConfigEditView) error {
	instance, err := decodeOverride(global)
	if err != nil {
		return diagnostic.New("diagnostic.config.globalOverrideLayer", "global YAML override: %w", err)
	}
	local, err := decodeOverride(profile)
	if err != nil {
		return diagnostic.New("diagnostic.config.profileOverrideLayer", "profile YAML override: %w", err)
	}
	mergeMapping(cfg, instance)
	mergeMapping(cfg, local)
	if report != nil {
		report.overlay = make(map[string]EditSource)
		for _, key := range []string{"rules", "proxies", "proxy-groups"} {
			if _, exists := local[key]; exists {
				report.overlay[key] = EditSourceOverlay
			} else if _, exists := instance[key]; exists {
				report.overlay[key] = EditSourceGlobalOverlay
			}
		}
		report.Managed = authoredManagedFields(instance, local)
	}
	return nil
}

// These paths are assigned by the instance's policy when generating a config.
var managedOverridePaths = []string{
	"mode", "external-controller", "secret", "mixed-port", "port", "socks-port", "redir-port", "tproxy-port",
	"allow-lan", "bind-address", "authentication", "lan-allowed-ips", "lan-disallowed-ips", "skip-auth-prefixes",
	"routing-mark", "external-controller-routing-mark", "external-controller-tls", "external-controller-unix",
	"external-controller-pipe", "external-controller-cors", "external-doh-server", "external-ui", "external-ui-name",
	"external-ui-url", "ss-config", "vmess-config", "interface-name", "listeners", "tunnels", "tun", "tuic-server",
	"iptables", "ntp", "dns.listen", "ipv6", "unified-delay", "tcp-concurrent", "disable-keep-alive", "log-level",
	"find-process-mode", "etag-support", "keep-alive-idle", "keep-alive-interval", "geo-auto-update",
	"geo-update-interval", "geodata-loader", "profile.store-fake-ip",
}

func authoredManagedFields(layers ...map[string]any) []string {
	var managed []string
	for _, path := range managedOverridePaths {
		if anyLayerDefines(layers, path) {
			managed = append(managed, path)
		}
	}
	for _, name := range controllerTLSFields {
		if path := "tls." + name; anyLayerDefines(layers, path) {
			managed = append(managed, path)
		}
	}
	slices.Sort(managed)
	return managed
}

func anyLayerDefines(layers []map[string]any, path string) bool {
	parent, child, nested := strings.Cut(path, ".")
	for _, layer := range layers {
		value, exists := layer[parent]
		if nested {
			fields, _ := value.(map[string]any)
			_, exists = fields[child]
		}
		if exists {
			return true
		}
	}
	return false
}
