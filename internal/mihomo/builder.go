package mihomo

import (
	"cmp"
	"errors"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo/geodata"
)

// BuildOptions describes reproducible inputs, independent of service state.
// Base is one complete configuration. Overrides uses the small schema
// set/prepend-rules/append-rules, never an implicit YAML deep merge.
type BuildOptions struct {
	Base               []byte
	Overrides          []byte
	Controller, Secret string
	MixedPort          int
	Listeners          ListenerOptions
	ProxyUsers         []string
	AccessRules        *AccessRules // nil uses the fresh instance policy.
	Mode               string
	General            GeneralSettings
	TUN                bool
	ServiceName        string
}

// Build preserves unknown Mihomo fields and delegates their final semantics to
// the installed core's -t validation. Errors never include configuration values.
func Build(opts BuildOptions) ([]byte, error) {
	cfg, err := decodeConfig(opts.Base)
	if err != nil {
		return nil, err
	}
	if len(opts.Overrides) != 0 {
		if err := applyOverrides(cfg, opts.Overrides); err != nil {
			return nil, err
		}
	}
	// A malformed mode in a profile or override must still fail validation
	// before the instance's routing mode is applied.
	if _, err := configMode(cfg); err != nil {
		return nil, err
	}
	mode := cmp.Or(opts.Mode, DefaultMode)
	if !ValidMode(mode) {
		return nil, diagnostic.New("diagnostic.api.mode", "Mihomo mode must be rule, global or direct")
	}
	cfg["mode"] = mode
	if opts.General == (GeneralSettings{}) {
		opts.General = DefaultGeneralSettings()
	}
	if err := opts.General.apply(cfg, opts.TUN); err != nil {
		return nil, err
	}
	if err := applyGeoDefaults(cfg); err != nil {
		return nil, err
	}
	if err := validateContainers(cfg); err != nil {
		return nil, err
	}
	if err := normalizeProviderPaths(cfg); err != nil {
		return nil, err
	}
	if err := validateReferences(cfg); err != nil {
		return nil, err
	}
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		return nil, diagnostic.New("diagnostic.config.buildEncoding", "cannot encode Mihomo build inputs")
	}
	rules := AccessRules{LANAllowedIPs: DefaultLANAllowedIPs}
	if opts.AccessRules != nil {
		rules = *opts.AccessRules
	}
	out, err := EffectiveListeners(raw, opts.Controller, opts.Secret, opts.MixedPort, opts.Listeners, opts.ProxyUsers, rules)
	if err != nil {
		return nil, err
	}
	if opts.TUN {
		return WithTUN(out, true, opts.ServiceName)
	}
	return out, nil
}

// On reload Mihomo defaults an omitted mode to the previous process value.
// Materialize the cold-start default so validation, reload and restart agree.
func applyGeoDefaults(cfg map[string]any) error {
	if cfg["geodata-mode"] == nil {
		cfg["geodata-mode"] = false
	}
	urls, ok := cfg["geox-url"].(map[string]any)
	if !ok {
		if cfg["geox-url"] != nil {
			return diagnostic.New("diagnostic.config.geoURLs", "geox-url must be a mapping of GEO download URLs")
		}
		urls = make(map[string]any)
		cfg["geox-url"] = urls
	}
	for kind, source := range geodata.DefaultURLs() {
		if urls[kind] == nil {
			urls[kind] = source
		}
	}
	return nil
}

var sourceRoutingFields = []string{"proxies", "proxy-groups", "proxy-providers", "rules", "rule-providers"}
var sourceSettingsFields = []string{"mode", "dns", "hosts", "sniffer", "profile"}

// ValidateSource checks that a downloaded document contains Mihomo fields.
// Build checks its complete routing and the application's runtime constraints.
func ValidateSource(raw []byte) error {
	cfg, err := decodeConfig(raw)
	if err != nil {
		return err
	}
	// Mihomo ignores unknown YAML fields, so -t alone accepts an API error
	// object or another core's document as an empty, direct-routing profile.
	// Identify the downloaded format before building an effective configuration.
	hasRouting := false
	for _, key := range sourceRoutingFields {
		if _, exists := cfg[key]; exists {
			hasRouting = true
			break
		}
	}
	for _, key := range []string{"outbounds", "inbounds"} {
		if _, exists := cfg[key]; exists && !hasRouting {
			return diagnostic.New("diagnostic.config.otherCore", "subscription appears to use another core's configuration format; expected Mihomo YAML")
		}
	}
	hasField := hasRouting
	for _, key := range sourceSettingsFields {
		if _, exists := cfg[key]; exists {
			hasField = true
			break
		}
	}
	if !hasField {
		return diagnostic.New("diagnostic.config.noFields", "subscription contains no recognized Mihomo configuration fields")
	}
	return validateContainers(cfg)
}

func configEntries(cfg map[string]any, key string) ([]any, error) {
	value, exists := cfg[key]
	if !exists || value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, diagnostic.New("diagnostic.config.list", "Mihomo %s must be a YAML list", key)
	}
	return items, nil
}

func configRules(cfg map[string]any) ([]string, error) {
	entries, err := configEntries(cfg, "rules")
	if err != nil {
		return nil, err
	}
	rules := make([]string, 0, len(entries))
	for _, entry := range entries {
		rule, ok := entry.(string)
		if !ok || strings.TrimSpace(rule) == "" {
			return nil, diagnostic.New("diagnostic.config.ruleStrings", "Mihomo rules must contain nonempty strings")
		}
		rules = append(rules, rule)
	}
	return rules, nil
}

// GLOBAL may be an explicit group, or the core creates it automatically. The
// remaining names are concrete outbounds installed before parsing user entries.
var builtinOutbounds = map[string]bool{
	"DIRECT": true, "REJECT": true, "REJECT-DROP": true,
	"COMPATIBLE": true, "PASS": true, "PASS-RULE": true,
}

func validateContainers(cfg map[string]any) error {
	names := make(map[string]bool)
	for _, key := range []string{"proxies", "proxy-groups"} {
		entries, err := configEntries(cfg, key)
		if err != nil {
			return err
		}
		for i, item := range entries {
			entry, ok := item.(map[string]any)
			if !ok {
				return invalidEntryError(key, i)
			}
			name, named := entry["name"].(string)
			kind, typed := entry["type"].(string)
			if !named || !typed || strings.TrimSpace(name) == "" || strings.TrimSpace(kind) == "" {
				return invalidEntryError(key, i)
			}
			if names[name] || builtinOutbounds[name] || (key == "proxies" && name == "GLOBAL") {
				return diagnostic.New("diagnostic.config.names", "Mihomo %s entry %d has a duplicate or reserved outbound name", key, i+1)
			}
			names[name] = true
		}
	}
	if _, err := configRules(cfg); err != nil {
		return err
	}
	for _, key := range []string{"proxy-providers", "rule-providers"} {
		value, exists := cfg[key]
		if !exists || value == nil {
			continue
		}
		providers, ok := value.(map[string]any)
		if !ok {
			return diagnostic.New("diagnostic.config.mapping", "Mihomo %s must be a mapping", key)
		}
		for name, item := range providers {
			if _, ok := item.(map[string]any); !ok || name == "" {
				return diagnostic.New("diagnostic.config.namedMappings", "Mihomo %s entries must be named mappings", key)
			}
		}
	}
	return nil
}

func invalidEntryError(key string, index int) error {
	return diagnostic.New("diagnostic.config.entry", "Mihomo %s entry %d requires a mapping with nonempty name and type", key, index+1)
}

// These settings belong to lazyclash's listener/permission policy. A patch must
// fail explicitly rather than appear successful while Effective discards it.
var managedOverrideFields = map[string]bool{
	"external-controller": true, "secret": true, "mixed-port": true,
	"allow-lan": true, "bind-address": true, "authentication": true,
	"port": true, "socks-port": true, "redir-port": true, "tproxy-port": true,
	"routing-mark": true, "external-controller-routing-mark": true,
	"external-controller-tls": true, "external-controller-unix": true,
	"external-controller-pipe": true, "external-controller-cors": true,
	"external-doh-server": true, "external-ui": true, "external-ui-url": true,
	"external-ui-name": true, "ss-config": true, "vmess-config": true,
	"interface-name": true, "listeners": true, "tunnels": true, "tun": true,
	"tuic-server": true, "iptables": true, "ntp": true,
}

func decodeOverrides(raw []byte) (map[string]any, error) {
	patch, err := decodeConfig(raw)
	if err != nil {
		return nil, diagnostic.New("diagnostic.config.overridesMapping", "invalid profile overrides: expected one YAML mapping with unique keys")
	}
	return patch, nil
}

// CheckNewOverrideAccess rejects access policy in a user-supplied override.
// Rebuilding a saved recipe still accepts these keys and applies the instance policy.
func CheckNewOverrideAccess(raw []byte) error {
	if len(raw) == 0 {
		return nil
	}
	patch, err := decodeOverrides(raw)
	if err != nil {
		return err
	}
	fields, _ := patch["set"].(map[string]any)
	var accessKeys []string
	for _, key := range []string{"lan-allowed-ips", "lan-disallowed-ips"} {
		if _, exists := fields[key]; exists {
			accessKeys = append(accessKeys, key)
		}
	}
	var issues []error
	if len(accessKeys) > 0 {
		issues = append(issues, diagnostic.New("diagnostic.config.overrideAccessRules", "profile overrides cannot set %s. Use Core Settings → Ports & access → Access rules", strings.Join(accessKeys, ", ")))
	}
	if _, exists := fields["skip-auth-prefixes"]; exists {
		issues = append(issues, diagnostic.New("diagnostic.config.overrideAuthExceptions", "profile overrides cannot set skip-auth-prefixes. Use Core Settings → Ports & access → User authentication → Exceptions"))
	}
	return errors.Join(issues...)
}

func applyOverrides(cfg map[string]any, raw []byte) error {
	patch, err := decodeOverrides(raw)
	if err != nil {
		return err
	}
	for key := range patch {
		if key != "set" && key != "prepend-rules" && key != "append-rules" {
			return diagnostic.New("diagnostic.config.overrideOperation", "unknown profile override operation; use set, prepend-rules or append-rules")
		}
	}
	if value, exists := patch["set"]; exists {
		fields, ok := value.(map[string]any)
		if !ok || containsNull(fields) {
			return diagnostic.New("diagnostic.config.overrideSet", "override set must be a mapping without null values")
		}
		for key, value := range fields {
			if managedOverrideFields[key] {
				return diagnostic.New("diagnostic.config.managedField", "override set contains an application-managed field; change application settings instead")
			}
			if key == "tls" {
				fields, ok := value.(map[string]any)
				if !ok {
					return diagnostic.New("diagnostic.config.tlsMapping", "tls must be a mapping")
				}
				for _, name := range controllerTLSFields {
					if _, exists := fields[name]; exists {
						return diagnostic.New("diagnostic.config.managedField", "override set contains an application-managed field; change application settings instead")
					}
				}
			}
			if key == "profile" {
				if _, ok := value.(map[string]any); !ok {
					return diagnostic.New("diagnostic.config.profileMapping", "override profile must be a mapping")
				}
			}
			if key == "dns" {
				if dns, ok := value.(map[string]any); ok {
					if _, exists := dns["listen"]; exists {
						return diagnostic.New("diagnostic.config.dnsListener", "dns.listen is managed by lazyclash; resolver settings may be overridden without a listener")
					}
				}
			}
			cfg[key] = value // Explicit whole-field replacement, including mappings.
		}
	}
	rules, err := configRules(cfg)
	if err != nil {
		return err
	}
	prepend, err := overrideRules(patch, "prepend-rules")
	if err != nil {
		return err
	}
	appendRules, err := overrideRules(patch, "append-rules")
	if err != nil {
		return err
	}
	if len(appendRules) != 0 {
		// MATCH may route to PASS, or to a group whose selection resolves to
		// PASS. Reject only the terminal builtins whose behavior is certain;
		// never reject an existing full profile merely for later rules.
		for _, rule := range append(prepend, rules...) {
			parts := strings.Split(rule, ",")
			if strings.EqualFold(strings.TrimSpace(parts[0]), "MATCH") && len(parts) >= 2 {
				switch strings.TrimSpace(parts[1]) {
				case "DIRECT", "REJECT", "REJECT-DROP":
					return diagnostic.New("diagnostic.config.appendMatch", "override append-rules would follow a terminal MATCH rule; prepend rules or replace the rule list")
				}
			}
		}
	}
	if len(prepend) != 0 || len(appendRules) != 0 {
		rules = append(append(prepend, rules...), appendRules...)
		entries := make([]any, len(rules))
		for i, rule := range rules {
			entries[i] = rule
		}
		cfg["rules"] = entries
	}
	return nil
}

func containsNull(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case map[string]any:
		for _, child := range v {
			if containsNull(child) {
				return true
			}
		}
	case map[any]any:
		for _, child := range v {
			if containsNull(child) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if containsNull(child) {
				return true
			}
		}
	}
	return false
}

func overrideRules(patch map[string]any, key string) ([]string, error) {
	value, exists := patch[key]
	if !exists {
		return nil, nil
	}
	if value == nil {
		return nil, diagnostic.New("diagnostic.config.overrideRules", "override %s must be a list of nonempty rule strings", key)
	}
	rules, err := configRules(map[string]any{"rules": value})
	if err != nil {
		return nil, diagnostic.New("diagnostic.config.overrideRules", "override %s must be a list of nonempty rule strings", key)
	}
	return rules, nil
}

func stringReferences(entry map[string]any, key string) ([]string, error) {
	value, exists := entry[key]
	if !exists {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, diagnostic.New("diagnostic.config.groupReferences", "proxy-group references must be lists of nonempty strings")
	}
	refs := make([]string, 0, len(items))
	for _, item := range items {
		ref, ok := item.(string)
		if !ok || ref == "" {
			return nil, diagnostic.New("diagnostic.config.groupReferences", "proxy-group references must be lists of nonempty strings")
		}
		refs = append(refs, ref)
	}
	return refs, nil
}

func validateReferences(cfg map[string]any) error {
	outbounds := map[string]bool{"GLOBAL": true}
	for name := range builtinOutbounds {
		outbounds[name] = true
	}
	groups := make(map[string]map[string]any)
	nodes, _ := configEntries(cfg, "proxies")
	groupEntries, _ := configEntries(cfg, "proxy-groups")
	for _, item := range nodes {
		entry := item.(map[string]any)
		outbounds[entry["name"].(string)] = true
	}
	for _, item := range groupEntries {
		entry := item.(map[string]any)
		name := entry["name"].(string)
		outbounds[name], groups[name] = true, entry
	}
	providers, _ := cfg["proxy-providers"].(map[string]any)
	edges := make(map[string][]string)
	for name, group := range groups {
		refs, err := stringReferences(group, "proxies")
		if err != nil {
			return err
		}
		for _, ref := range refs {
			if !outbounds[ref] {
				return diagnostic.New("diagnostic.config.unknownOutbound", "proxy-group references an unknown outbound")
			}
			edges[name] = append(edges[name], ref)
		}
		uses, err := stringReferences(group, "use")
		if err != nil {
			return err
		}
		for _, ref := range uses {
			if _, ok := providers[ref]; !ok {
				return diagnostic.New("diagnostic.config.unknownProvider", "proxy-group references an unknown proxy provider")
			}
		}
	}
	if hasReferenceCycle(edges) {
		return diagnostic.New("diagnostic.config.referenceCycle", "proxy-groups contain a reference cycle")
	}
	// Nodes may dial through groups or other nodes. Validate the complete
	// namespace, including node-to-node loops.
	for _, item := range nodes {
		node := item.(map[string]any)
		value, exists := node["dialer-proxy"]
		if !exists || value == "" {
			continue
		}
		ref, ok := value.(string)
		if !ok || !outbounds[ref] {
			return diagnostic.New("diagnostic.config.unknownDialer", "proxy dialer-proxy references an unknown outbound")
		}
		edges[node["name"].(string)] = append(edges[node["name"].(string)], ref)
	}
	if hasReferenceCycle(edges) {
		return diagnostic.New("diagnostic.config.dialerCycle", "outbound dialer references contain a cycle")
	}
	rules, _ := configRules(cfg)
	ruleProviders, _ := cfg["rule-providers"].(map[string]any)
	for i, rule := range rules {
		parts := strings.Split(rule, ",")
		kind := strings.ToUpper(strings.TrimSpace(parts[0]))
		// Logical and sub-rule expressions have nested syntax. The core is the
		// authoritative parser; splitting them as simple CSV would reject valid input.
		if kind == "AND" || kind == "OR" || kind == "NOT" || kind == "SUB-RULE" {
			continue
		}
		if kind == "RULE-SET" && len(parts) >= 3 {
			if _, ok := ruleProviders[strings.TrimSpace(parts[1])]; !ok {
				return diagnostic.New("diagnostic.config.ruleProvider", "rule %d references an unknown rule provider", i+1)
			}
		}
		target := 2
		switch kind {
		case "MATCH":
			target = 1
		case "DOMAIN-REGEX", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
			// Mihomo treats commas inside these payloads as part of the regex
			// and takes the last component as the target, without rule params.
			target = len(parts) - 1
		}
		if len(parts) > target && !outbounds[strings.TrimSpace(parts[target])] {
			return diagnostic.New("diagnostic.config.ruleOutbound", "rule %d references an unknown outbound", i+1)
		}
	}
	return nil
}

func hasReferenceCycle(edges map[string][]string) bool {
	state := make(map[string]uint8)
	var visit func(string) bool
	visit = func(name string) bool {
		if state[name] == 1 {
			return true
		}
		if state[name] == 2 {
			return false
		}
		state[name] = 1
		for _, next := range edges[name] {
			if visit(next) {
				return true
			}
		}
		state[name] = 2
		return false
	}
	for name := range edges {
		if visit(name) {
			return true
		}
	}
	return false
}
