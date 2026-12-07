package tun

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strconv"

	"github.com/nelvko/lazyclash/internal/service/internal/syscmd"

	"github.com/nelvko/lazyclash/internal/mihomo"
)

type tunLink struct {
	Index int    `json:"ifindex"`
	Name  string `json:"ifname"`
	Alias string `json:"ifalias"`
	Info  struct {
		Kind string `json:"info_kind"`
	} `json:"linkinfo"`
	Addresses []linkAddress `json:"addr_info"`
}

type linkAddress struct {
	Family string `json:"family"`
	Scope  string `json:"scope"`
}

func (l tunLink) hasGlobalIPv6() bool {
	return slices.ContainsFunc(l.Addresses, func(address linkAddress) bool {
		return address.Family == "inet6" && address.Scope == "global"
	})
}

func (t Lifecycle) command(ctx context.Context, args ...string) ([]byte, error) {
	if t.run != nil {
		return t.run(ctx, args...)
	}
	ip, err := syscmd.LookPath("ip")
	if err != nil {
		return nil, fmt.Errorf("host TUN requires iproute2: %w", err)
	}
	cmd := exec.CommandContext(ctx, ip, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/sbin:/usr/bin:/bin", "LANG=C"}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("inspect or clean TUN network resources using iproute2: %w", err)
	}
	return out, nil
}

func (t Lifecycle) links(ctx context.Context) ([]tunLink, error) {
	raw, err := t.command(ctx, "-j", "-d", "address", "show")
	if err != nil {
		return nil, err
	}
	var out []tunLink
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("invalid network link inspection")
	}
	return out, nil
}

func tableNumber(value any) (int, bool) {
	switch value := value.(type) {
	case float64:
		return int(value), value == float64(int(value))
	case string:
		switch value {
		case "main":
			return 254, true
		case "local":
			return 255, true
		case "default":
			return 253, true
		}
		n, err := strconv.Atoi(value)
		return n, err == nil
	}
	return 0, false
}

func normalizeRule(entry map[string]any) {
	delete(entry, "iif_detached")
	delete(entry, "oif_detached")
	if table, ok := tableNumber(entry["table"]); ok {
		entry["table"] = table
	}
	for _, flag := range []string{"not", "nop"} {
		if _, present := entry[flag]; present {
			entry[flag] = true
		}
	}
}

// The policy is fixed by WithTUN. Before readiness has recorded exact rules,
// only these sing-tun-generated signatures can be attributed to this instance.
func startupRulesOwned(rules []json.RawMessage, family string, r mihomo.TUNResources) bool {
	var expected []map[string]any
	add := func(offset int, fields map[string]any) {
		fields["priority"] = r.Rule + offset
		if fields["src"] == nil {
			fields["src"] = "all"
		}
		expected = append(expected, fields)
	}
	add(10, map[string]any{"nop": true})
	if family == "-4" {
		add(0, map[string]any{"dst": "198.18.0.0", "dstlen": 30, "table": r.Table})
		add(1, map[string]any{"not": true, "dport": 53, "table": 254, "suppress_prefixlen": 0})
		add(1, map[string]any{"iif": r.Device, "goto": r.Rule + 10})
		add(2, map[string]any{"not": true, "iif": "lo", "table": r.Table})
		add(2, map[string]any{"iif": "lo", "src": "0.0.0.0", "table": r.Table})
		add(2, map[string]any{"iif": "lo", "src": "198.18.0.0", "srclen": 30, "table": r.Table})
	} else {
		// With IPv4 only, strict-route blocks IPv6 at the first priority.
		add(0, map[string]any{"action": "unreachable"})
		add(0, map[string]any{"not": true, "dport": 53, "table": 254, "suppress_prefixlen": 0})
		add(0, map[string]any{"iif": r.Device, "goto": r.Rule + 10})
		add(0, map[string]any{"iif": "lo", "src": "::", "srclen": 1, "goto": r.Rule + 10})
		add(0, map[string]any{"iif": "lo", "src": "8000::", "srclen": 1, "goto": r.Rule + 10})
		add(1, map[string]any{"iif": "lo", "src": "fdfe:dcba:9876::", "srclen": 126, "table": r.Table})
		add(2, map[string]any{"table": r.Table})
	}
	encoded := make([]json.RawMessage, len(expected))
	for i, entry := range expected {
		encoded[i], _ = json.Marshal(entry)
	}
	return rulesSubset(rules, encoded)
}

func (t Lifecycle) rules(ctx context.Context, family string, r mihomo.TUNResources) ([]json.RawMessage, error) {
	raw, err := t.command(ctx, "-j", family, "rule", "show")
	if err != nil {
		return nil, err
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil, fmt.Errorf("invalid policy rule inspection")
	}
	var out []json.RawMessage
	for _, raw := range entries {
		var entry map[string]any
		if json.Unmarshal(raw, &entry) != nil {
			return nil, fmt.Errorf("invalid policy rule entry")
		}
		priority, ok := entry["priority"].(float64)
		if ok && int(priority) >= r.Rule && int(priority) <= r.Rule+10 {
			normalizeRule(entry)
			canonical, _ := json.Marshal(entry)
			out = append(out, canonical)
		}
	}
	return out, nil
}

func (t Lifecycle) routes(ctx context.Context, family string, r mihomo.TUNResources) ([]json.RawMessage, error) {
	raw, err := t.command(ctx, "-j", family, "route", "show", "table", "all")
	if err != nil {
		return nil, err
	}
	var entries []json.RawMessage
	if json.Unmarshal(raw, &entries) != nil {
		return nil, fmt.Errorf("invalid routing table inspection")
	}
	var out []json.RawMessage
	for _, raw := range entries {
		var entry map[string]any
		if json.Unmarshal(raw, &entry) != nil {
			return nil, fmt.Errorf("invalid routing table entry")
		}
		table, ok := tableNumber(entry["table"])
		if ok && table == r.Table {
			canonical, _ := json.Marshal(entry)
			out = append(out, canonical)
		}
	}
	return out, nil
}

func (t Lifecycle) vacant(ctx context.Context, r mihomo.TUNResources) error {
	links, err := t.links(ctx)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.Info.Kind == "tun" || link.Name == r.Device {
			return fmt.Errorf("TUN conflict: network interface %s already exists; an administrator must stop its owner before enabling TUN", link.Name)
		}
	}
	for _, family := range []string{"-4", "-6"} {
		rules, err := t.rules(ctx, family, r)
		if err != nil {
			return err
		}
		routes, err := t.routes(ctx, family, r)
		if err != nil {
			return err
		}
		if len(rules) != 0 || len(routes) != 0 {
			return fmt.Errorf("TUN conflict: routing table %d or rule priorities %d-%d are occupied", r.Table, r.Rule, r.Rule+10)
		}
	}
	return nil
}

// CheckConflict is a non-mutating preflight for the UI. Prepare repeats it under
// the coordination lock, so a competing start cannot race the check.
func rulesSubset(current, recorded []json.RawMessage) bool {
	available := make([]string, len(recorded))
	for i := range recorded {
		available[i] = string(recorded[i])
	}
	for _, rule := range current {
		index := slices.Index(available, string(rule))
		if index < 0 {
			return false
		}
		available = slices.Delete(available, index, index+1)
	}
	return true
}

// Cleanup runs after every unit exit, including failed startup and SIGKILL.
// It only deletes resources reserved by this invocation, and refuses changed
// interface identities or rules added after successful readiness.
