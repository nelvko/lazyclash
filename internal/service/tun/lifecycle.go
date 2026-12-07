package tun

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/store"
)

// Lifecycle is invoked by the system unit, including direct systemctl starts
// and automatic restarts. Its short-lived hooks share a persistent claim; a
// process-scoped lock in ExecStartPre would end before the core starts.
type Lifecycle struct {
	Home, Name, InstanceID string
	Enabled                bool
	root                   string
	invocation             string
	namespace              string
	privileged             func() bool
	run                    func(context.Context, ...string) ([]byte, error)
}

func (t Lifecycle) CheckConflict(ctx context.Context) error {
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	claim, _, err := t.claim()
	if err == nil {
		if claim.Instance == t.InstanceID && claim.Home == t.Home && claim.Service == t.Name {
			return nil
		}
		return fmt.Errorf("TUN conflict: root's instance %s (%s) owns TUN; stop it explicitly before transferring ownership", claim.Service, claim.Home)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r, _ := mihomo.ManagedTUN(t.Name)
	return t.vacant(ctx, r)
}

func (t Lifecycle) Prepare(ctx context.Context) error {
	if !t.Enabled {
		return nil
	}
	invocation, err := t.invocationID()
	if err != nil {
		return err
	}
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	c, _, err := t.claim()
	if err == nil {
		if t.owns(c, invocation) {
			return nil
		}
		return fmt.Errorf("TUN conflict: root's instance %s (%s) owns TUN; stop it explicitly before transferring ownership", c.Service, c.Home)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	r, _ := mihomo.ManagedTUN(t.Name)
	if err := t.vacant(ctx, r); err != nil {
		return err
	}
	return t.save(tunClaim{Home: t.Home, Service: t.Name, Instance: t.InstanceID, Invocation: invocation, Resources: r}, nil)
}

func (t Lifecycle) Ready(ctx context.Context) error {
	if !t.Enabled {
		return nil
	}
	invocation, err := t.invocationID()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for {
		ready, err := t.recordReady(ctx, invocation)
		if err != nil || ready {
			return err
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("TUN interface and routing did not become ready: %w", ctx.Err())
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func (t Lifecycle) recordReady(ctx context.Context, invocation string) (bool, error) {
	unlock, err := t.lock(ctx)
	if err != nil {
		return false, err
	}
	defer unlock()
	c, old, err := t.claim()
	if err != nil || !t.owns(c, invocation) {
		return false, errors.Join(err, fmt.Errorf("TUN ownership changed while starting"))
	}
	c.Rules4, err = t.rules(ctx, "-4", c.Resources)
	if err != nil {
		return false, err
	}
	c.Routes4, err = t.routes(ctx, "-4", c.Resources)
	if err != nil {
		return false, err
	}
	// Read the addresses after observing IPv4 routing. Mihomo configures
	// the interface addresses before installing its routes and rules.
	links, err := t.links(ctx)
	if err != nil {
		return false, err
	}
	var present, hasIPv6 bool
	for _, link := range links {
		if link.Name == c.Resources.Device {
			if link.Info.Kind != "tun" {
				return false, fmt.Errorf("reserved TUN name belongs to another network device")
			}
			alias := "lazyclash:" + c.Instance + ":" + c.Invocation
			if c.IfIndex != 0 && (c.IfIndex != link.Index || link.Alias != alias) {
				return false, fmt.Errorf("TUN interface ownership changed")
			}
			if _, err := t.command(ctx, "link", "set", "dev", link.Name, "alias", alias); err != nil {
				return false, err
			}
			c.IfIndex, c.Alias = link.Index, alias
			present, hasIPv6 = true, link.hasGlobalIPv6()
			break
		}
	}
	c.Rules6, err = t.rules(ctx, "-6", c.Resources)
	if err != nil {
		return false, err
	}
	c.Routes6, err = t.routes(ctx, "-6", c.Resources)
	if err != nil {
		return false, err
	}
	ipv4Ready := len(c.Rules4) > 0 && len(c.Routes4) > 0
	ipv6Ready := len(c.Rules6) > 0 && len(c.Routes6) > 0
	c.Ready = present && ipv4Ready && (!hasIPv6 || ipv6Ready)
	return c.Ready, t.save(c, old)
}

func (t Lifecycle) Cleanup(ctx context.Context) error {
	invocation, err := t.invocationID()
	if err != nil {
		return err
	}
	unlock, err := t.lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	c, old, err := t.claim()
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !t.owns(c, invocation) {
		return nil // A failed competing start must never release its owner's claim.
	}
	links, err := t.links(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, link := range links {
		if link.Name != c.Resources.Device {
			continue
		}
		if c.IfIndex == 0 || link.Info.Kind != "tun" || link.Index != c.IfIndex || link.Alias != c.Alias {
			return fmt.Errorf("TUN interface changed; preserving claim and network resources for administrator inspection")
		}
		found = true
	}
	currentRules := make(map[string][]json.RawMessage)
	currentRoutes := make(map[string][]json.RawMessage)
	for _, family := range []string{"-4", "-6"} {
		rules, err := t.rules(ctx, family, c.Resources)
		if err != nil {
			return err
		}
		recorded := c.Rules4
		if family == "-6" {
			recorded = c.Rules6
		}
		if (c.Ready && !rulesSubset(rules, recorded)) || (!c.Ready && !startupRulesOwned(rules, family, c.Resources)) {
			return fmt.Errorf("TUN routing rules changed or are not attributable to this instance; preserving claim for administrator inspection")
		}
		routes, err := t.routes(ctx, family, c.Resources)
		if err != nil {
			return err
		}
		recordedRoutes := c.Routes4
		if family == "-6" {
			recordedRoutes = c.Routes6
		}
		if c.Ready && !rulesSubset(routes, recordedRoutes) {
			return fmt.Errorf("TUN routing table changed; preserving claim for administrator inspection")
		}
		for _, raw := range routes {
			var route struct {
				Device string `json:"dev"`
			}
			if json.Unmarshal(raw, &route) != nil || route.Device != c.Resources.Device {
				return fmt.Errorf("TUN routing table contains foreign routes; preserving claim")
			}
		}
		currentRules[family], currentRoutes[family] = rules, routes
	}
	for _, family := range []string{"-4", "-6"} {
		// The range was empty when this invocation reserved it. Before readiness,
		// startup can leave a subset of sing-tun's rules without an interface.
		for _, raw := range currentRules[family] {
			var rule struct {
				Priority int `json:"priority"`
			}
			if err := json.Unmarshal(raw, &rule); err != nil {
				return err
			}
			if _, err := t.command(ctx, family, "rule", "delete", "priority", strconv.Itoa(rule.Priority)); err != nil {
				return err
			}
		}
		if len(currentRoutes[family]) > 0 {
			if _, err := t.command(ctx, family, "route", "flush", "table", strconv.Itoa(c.Resources.Table), "dev", c.Resources.Device); err != nil {
				return err
			}
		}
	}
	if found {
		if _, err := t.command(ctx, "link", "delete", "dev", c.Resources.Device); err != nil {
			return err
		}
	}
	path, _ := t.path()
	return store.Remove(path, old)
}
