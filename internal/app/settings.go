package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"syscall"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

// RuntimeSettings owns the listeners independently of the applied profile.
type RuntimeSettings struct {
	mihomo.ListenerOptions
	mihomo.AccessRules
	installationID        string // Bind explicit credential copies to the saved installation.
	secretRevision        string // Detect concurrent rotations without exposing credentials.
	ControllerHost        string `json:"controller_host,omitempty"` // Empty selects 127.0.0.1.
	ExternalControlPaused bool   `json:"external_control_paused,omitempty"`
	NewSecret             string `json:"-"` // Write-only. Empty preserves the existing credential.
	MixedPort             int    `json:"mixed_port"`
	ControllerPort        int    `json:"controller_port"`
	ProxyUserCount        int    `json:"proxy_user_count,omitempty"`
}

type savedController struct {
	Address string `json:"address,omitempty"`
	mihomo.ControllerOptions
}

// ExternalControlEnabled reports whether the saved settings request a network listener.
// The instance management socket is available independently of this setting.
func (s RuntimeSettings) ExternalControlEnabled() bool {
	return !s.ExternalControlPaused && (s.ControllerPort != 0 || s.HTTPSAddress != "")
}

// ListenerEndpoints returns the sockets requested by the current configuration.
func (s RuntimeSettings) ListenerEndpoints() []mihomo.ListenerEndpoint {
	active := s.activeListeners()
	return active.Endpoints(active.controller(), active.MixedPort)
}

func (s RuntimeSettings) activeListeners() RuntimeSettings {
	if s.ExternalControlPaused {
		s.ExternalControlPaused = false
		s.ControllerHost, s.ControllerPort = "", 0
		s.ControllerOptions = mihomo.ControllerOptions{}
	}
	return s
}

type RuntimeSettingsPlan struct {
	Current         RuntimeSettings `json:"current"`
	Proposed        RuntimeSettings `json:"proposed"`
	ControllerHost  string          `json:"controller_host"`
	Active          bool            `json:"active"`
	Changed         bool            `json:"changed"`
	AppliedProfile  string          `json:"applied_profile"`
	SecretChanged   bool            `json:"secret_changed"`
	RestartRequired bool            `json:"restart_required"`
	accountsChanged bool
	replacement     func() string
	proxyAuth       *proxyAuthEdit
	guard, seal     string
}

type RuntimeSettingsResult struct {
	Settings   RuntimeSettings `json:"settings"`
	Controller string          `json:"controller"`
	Restarted  bool            `json:"restarted"`
	HotApplied bool            `json:"hot_applied"`
	Changed    bool            `json:"changed"`
}

func manifestSettings(m manifest) RuntimeSettings {
	address := m.Controller
	if m.PausedController != nil {
		address, m.Listeners.ControllerOptions = m.PausedController.Address, m.PausedController.ControllerOptions
	}
	host, port, _ := net.SplitHostPort(address)
	if host == "127.0.0.1" {
		host = ""
	}
	controllerPort, _ := strconv.Atoi(port)
	return RuntimeSettings{
		installationID: m.ID, secretRevision: m.SecretRevision,
		ListenerOptions: m.Listeners, AccessRules: m.accessRules,
		ControllerHost: host, ControllerPort: controllerPort, ExternalControlPaused: m.PausedController != nil,
		MixedPort: m.Port, ProxyUserCount: len(m.proxyUsers),
	}
}

func (a *App) GetRuntimeSettings(ctx context.Context) (RuntimeSettings, error) {
	var settings RuntimeSettings
	err := a.locked(ctx, func() error {
		m, _, err := a.load()
		if err != nil {
			return err
		}
		settings = manifestSettings(m)
		return nil
	})
	return settings, err
}

func (s RuntimeSettings) controller() string {
	if s.ControllerPort == 0 {
		return ""
	}
	host := s.ControllerHost
	if host == "" {
		host = "127.0.0.1"
	}
	return net.JoinHostPort(host, strconv.Itoa(s.ControllerPort))
}

// Only the reviewed plan retains a write-only replacement. Ordinary formatting
// of the public plan and its JSON representation cannot reveal it.
func (p RuntimeSettingsPlan) replacementSecret() string {
	if p.replacement == nil {
		return ""
	}
	return p.replacement()
}

func runtimeSettingsSeal(plan RuntimeSettingsPlan) string {
	raw, _ := json.Marshal(plan)
	return digest(append(raw, []byte(plan.guard+digest([]byte(plan.replacementSecret())))...))
}

func (a *App) PrepareRuntimeSettings(ctx context.Context, proposed RuntimeSettings) (RuntimeSettingsPlan, error) {
	return a.prepareRuntimeSettings(ctx, nil, proposed, nil)
}

// PrepareRuntimeSettingsEdit rejects drafts based on superseded listener settings.
func (a *App) PrepareRuntimeSettingsEdit(ctx context.Context, original, proposed RuntimeSettings) (RuntimeSettingsPlan, error) {
	return a.prepareRuntimeSettings(ctx, &original, proposed, nil)
}

func (a *App) prepareRuntimeSettings(ctx context.Context, original *RuntimeSettings, proposed RuntimeSettings, auth *proxyAuthEdit) (RuntimeSettingsPlan, error) {
	var plan RuntimeSettingsPlan
	err := a.locked(ctx, func() error {
		var checked *checkedRuntimeSettings
		var err error
		plan, _, _, checked, err = a.prepareRuntimeSettingsLocked(ctx, original, proposed, auth)
		if err == nil {
			checked.geo.Close()
		}
		return err
	})
	return plan, err
}

type checkedRuntimeSettings struct {
	config []byte
	geo    *geoCandidate
}

func (a *App) prepareRuntimeSettingsLocked(ctx context.Context, original *RuntimeSettings, proposed RuntimeSettings, auth *proxyAuthEdit) (RuntimeSettingsPlan, manifest, string, *checkedRuntimeSettings, error) {
	var plan RuntimeSettingsPlan

	if err := a.requireService(); err != nil {
		return plan, manifest{}, "", nil, err
	}
	m, target, err := a.load()
	if err != nil {
		return plan, m, target, nil, err
	}
	current := manifestSettings(m)
	if original != nil {
		// Value-based edit callers can supply their previously applied settings.
		// A snapshot from the app additionally identifies its installation.
		expected := current
		if original.installationID == "" {
			expected.installationID = ""
		}
		if *original != expected {
			return plan, m, target, nil, diagnostic.New("diagnostic.settings.editChanged", "listener settings changed while editing; reopen the editor")
		}
	}
	users := m.proxyUsers
	authChanged := false
	if auth != nil {
		proposed = current
		draft, err := auth.resolve(m.proxyUsers, target)
		if err != nil {
			return plan, m, target, nil, err
		}
		authChanged = !slices.Equal(draft, m.proxyUsers)
		if authChanged {
			users = draft
		}
		proposed.SkipAuthPrefixes, err = mihomo.NormalizePrefixes(auth.prefixes)
		if err != nil {
			return plan, m, target, nil, err
		}
	} else {
		if original == nil {
			// Existing callers of PrepareRuntimeSettings replace listeners without editing source access.
			proposed.AccessRules = m.accessRules
		}
		proposed.SkipAuthPrefixes = m.accessRules.SkipAuthPrefixes
		proposed.LANAllowedIPs, err = mihomo.NormalizePrefixes(proposed.LANAllowedIPs)
		if err != nil {
			return plan, m, target, nil, err
		}
		proposed.LANDisallowedIPs, err = mihomo.NormalizePrefixes(proposed.LANDisallowedIPs)
		if err != nil {
			return plan, m, target, nil, err
		}
	}
	proposed.BindAddress, err = mihomo.NormalizeBindAddress(proposed.ConfiguredBindAddress())
	if err != nil {
		return plan, m, target, nil, err
	}
	if proposed.BindAddress == "*" {
		proposed.BindAddress = ""
	}
	proposed.ProxyUserCount = len(m.proxyUsers)
	proposed.preserveHiddenPorts(m.Listeners)
	bin, config, data := a.paths()
	if err := a.Service.Verify(ctx, bin, config, data); err != nil {
		return plan, m, target, nil, err
	}
	status, err := a.Service.Inspect(ctx)
	if err != nil {
		return plan, m, target, nil, err
	}
	if status.State == "activating" || status.State == "deactivating" || status.State == "reloading" {
		return plan, m, target, nil, diagnostic.New("diagnostic.settings.serviceChanging", "service is changing state; wait and review the port settings again")
	}
	resolve := func(address, saved string) (string, error) {
		// Pausing must still work after the previously bound interface disappears.
		if address == "" || (proposed.ExternalControlPaused && address == saved) {
			return address, nil
		}
		return mihomo.ResolveController(ctx, address)
	}
	controller, err := resolve(proposed.controller(), current.controller())
	if err != nil {
		return plan, m, target, nil, err
	}
	host, _, _ := net.SplitHostPort(controller)
	proposed.HTTPSAddress, err = resolve(proposed.HTTPSAddress, current.HTTPSAddress)
	if err != nil {
		return plan, m, target, nil, err
	}
	proposed.ControllerHost = host
	if host == "127.0.0.1" {
		proposed.ControllerHost = ""
	}
	secret := m.Secret
	if proposed.NewSecret != "" {
		secret = proposed.NewSecret
	}
	if proposed.ExternalControlPaused {
		// Check retained values without reserving dormant endpoints against proxy ports.
		dormant := mihomo.ListenerOptions{ControllerOptions: proposed.ControllerOptions}
		if err := dormant.Validate(controller, secret, 0); err != nil {
			return plan, m, target, nil, err
		}
	}
	proposed.NewSecret = ""
	proposed.installationID, proposed.secretRevision = current.installationID, current.secretRevision
	plan = RuntimeSettingsPlan{Current: current, Proposed: proposed, ControllerHost: host, Active: status.Active, AppliedProfile: m.selectedProfile(), SecretChanged: secret != m.Secret}
	if plan.SecretChanged {
		plan.replacement = func() string { return secret }
	}
	plan.proxyAuth = auth
	plan.accountsChanged = authChanged
	plan.RestartRequired = status.Active && (plan.SecretChanged || plan.Current.controlSettingsChanged(proposed))
	plan.Changed = plan.Current != plan.Proposed || plan.SecretChanged || authChanged
	// Read the actual applied generation, not the saved source: a raw profile
	// may have been edited since the user last applied it.
	raw, err := store.Read(config)
	if err != nil {
		return plan, m, target, nil, err
	}
	active := proposed.activeListeners()
	effective, err := mihomo.EffectiveListeners(raw, active.controller(), secret, active.MixedPort, active.ListenerOptions, users, active.AccessRules)
	if err != nil {
		return plan, m, target, nil, err
	}
	if m.TUN {
		effective, err = mihomo.WithTUN(effective, true, a.Name)
		if err != nil {
			return plan, m, target, nil, err
		}
	}
	if authChanged {
		plan.Proposed.ProxyUserCount = len(users)
	}
	guard, err := a.generationGuard(target)
	if err != nil {
		return plan, m, target, nil, err
	}
	identity, _ := json.Marshal([]any{a.Home, a.Name, target, guard, m.BinarySHA, status.Active, status.State, profileProcess(status)})
	plan.guard = digest(identity)
	checked := &checkedRuntimeSettings{config: effective}
	if plan.Changed {
		if err := a.checkListenerFiles(ctx, proposed); err != nil {
			return plan, m, target, nil, err
		}
		if err := checkRuntimePorts(ctx, m, proposed, status); err != nil {
			return plan, m, target, nil, err
		}
		checked.geo, err = a.prepareGeoCandidate(ctx, bin, m, effective)
		if err != nil {
			return plan, m, target, nil, err
		}
		if status.Active && geoCandidateNeedsPublication(checked.geo, m) {
			plan.RestartRequired = true
		}
	}
	if err := ctx.Err(); err != nil {
		checked.geo.Close()
		return plan, m, target, nil, err
	}
	plan.seal = runtimeSettingsSeal(plan)
	m.accessRules = proposed.AccessRules
	m.proxyUsers = users
	return plan, m, target, checked, nil
}

// A stopped settings edit probes newly configured sockets. A start passes an
// empty current manifest to probe every socket. For a running instance, hot apply verifies
// the resulting sockets against the managed PID after Mihomo has rebound them.
func checkRuntimePorts(ctx context.Context, current manifest, next RuntimeSettings, status service.Status) error {
	owned := current.Listeners.Endpoints(current.Controller, current.Port)
	endpoints := next.ListenerEndpoints()
	if status.Active && next.AllowLAN && current.Listeners.ProxyListenHost() != next.ProxyListenHost() {
		// A previous wildcard socket can overlap a nonexistent local IP. Verify
		// the new address separately before skipping occupied, owned ports.
		host := next.ProxyListenHost()
		if ip := net.ParseIP(host); ip != nil && !ip.IsUnspecified() && slices.ContainsFunc(endpoints, func(ep mihomo.ListenerEndpoint) bool {
			return !next.ExternalControlEnabled() || (ep.Address != next.controller() && ep.Address != next.HTTPSAddress)
		}) {
			probe, err := net.Listen("tcp", net.JoinHostPort(host, "0"))
			if err != nil {
				return diagnostic.New("diagnostic.settings.proxyBindLocal", "cannot bind the proxy to this local address")
			}
			if err := probe.Close(); err != nil {
				return err
			}
		}
	}
	for _, endpoint := range endpoints {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !status.Active && slices.Contains(owned, endpoint) {
			continue
		}
		if status.Active && slices.ContainsFunc(owned, endpoint.Conflicts) {
			continue
		}
		if err := probeListener(endpoint); err != nil {
			var occupied *occupiedListener
			if status.Active && errors.As(err, &occupied) && redirOwnsUDPConflict(status.PID, current.Listeners, endpoint) {
				continue
			}
			return err
		}
	}
	return ctx.Err()
}

func probeListener(endpoint mihomo.ListenerEndpoint) error {
	var closer io.Closer
	var err error
	if endpoint.Network == "udp" {
		closer, err = net.ListenPacket("udp", endpoint.Address)
	} else {
		closer, err = net.Listen("tcp", endpoint.Address)
	}
	if err != nil {
		if errors.Is(err, os.ErrPermission) {
			return diagnostic.New("diagnostic.settings.portPermission", "permission denied binding local %s listener %s", endpoint.Network, endpoint.Address)
		}
		if errors.Is(err, syscall.EADDRINUSE) {
			return &occupiedListener{endpoint: endpoint, err: diagnostic.New("diagnostic.settings.portInUse", "local %s port %s is unavailable (address already in use)", endpoint.Network, endpoint.Address)}
		}
		return diagnostic.New("diagnostic.settings.portUnavailable", "local %s port %s is unavailable; no other service was stopped", endpoint.Network, endpoint.Address)
	}
	if err := closer.Close(); err != nil {
		return diagnostic.New("diagnostic.settings.probeCleanup", "port check could not release its temporary socket")
	}
	return nil
}

// ApplyRuntimeSettings accepts only a reviewed, unchanged plan. The persistent
// generation pointer and manifest move together; the existing apply journal
// restores the previous ports and prior running state after errors or crashes.
func (a *App) ApplyRuntimeSettings(ctx context.Context, plan RuntimeSettingsPlan) (RuntimeSettingsResult, error) {
	return a.ApplyTerminalSettings(ctx, plan, TerminalPreferences{}, TerminalPreferences{})
}

type TerminalPreferences struct {
	DefaultEnabled bool
	Bypass         string
}

// changedFields selects only the preferences edited alongside the port.
func (p TerminalPreferences) changedFields(other TerminalPreferences) (enabled *bool, bypass *string) {
	if p.DefaultEnabled != other.DefaultEnabled {
		enabled = &p.DefaultEnabled
	}
	if p.Bypass != other.Bypass {
		bypass = &p.Bypass
	}
	return
}

// ApplyTerminalSettings commits edited terminal preferences and the reviewed
// mixed port together. Untouched fields retain the last writer's values.
func (a *App) ApplyTerminalSettings(ctx context.Context, plan RuntimeSettingsPlan, original, next TerminalPreferences) (RuntimeSettingsResult, error) {
	var result RuntimeSettingsResult
	bypass, err := localproxy.NormalizeBypass(localproxy.TerminalBypass, next.Bypass)
	if err != nil {
		return result, err
	}
	next.Bypass = bypass
	err = a.locked(ctx, func() error {
		if plan.Current.NewSecret != "" || plan.Proposed.NewSecret != "" || plan.seal == "" || plan.seal != runtimeSettingsSeal(plan) {
			return diagnostic.New("diagnostic.settings.planChanged", "port settings plan changed; review the settings again")
		}
		proposed := plan.Proposed
		proposed.NewSecret = plan.replacementSecret()
		fresh, m, old, checked, err := a.prepareRuntimeSettingsLocked(ctx, &plan.Current, proposed, plan.proxyAuth)
		if err != nil {
			return err
		}
		defer checked.geo.Close()
		if fresh.guard != plan.guard || fresh.RestartRequired && !plan.RestartRequired {
			return diagnostic.New("diagnostic.settings.reviewChanged", "installation or service changed since review; review the port settings again")
		}
		if original != next {
			prefs, _, err := preferences.Read(a.Home)
			if err != nil {
				return err
			}
			if original.DefaultEnabled != next.DefaultEnabled && prefs.TerminalDefault != original.DefaultEnabled {
				return diagnostic.New("network.terminalConfig.defaultChanged", "The new-terminal preference changed while editing. Reopen these settings.")
			}
			if original.Bypass != next.Bypass && prefs.TerminalBypass != original.Bypass {
				return diagnostic.New("bypass.stale", "The saved list changed. Reopen the editor to load it.")
			}
			if !original.DefaultEnabled && next.DefaultEnabled {
				if err := prepareTerminalIntegration(ctx); err != nil {
					return err
				}
			}
		}
		return a.applyCheckedRuntimeSettingsLocked(ctx, fresh, m, old, checked, original, next, &result)
	})
	return result, err
}

func (a *App) applyCheckedRuntimeSettingsLocked(ctx context.Context, fresh RuntimeSettingsPlan, m manifest, old string, checked *checkedRuntimeSettings, originalPrefs, nextPrefs TerminalPreferences, result *RuntimeSettingsResult) error {
	active := fresh.Proposed.activeListeners()
	controllerAddress := active.controller()
	enabled, bypass := nextPrefs.changedFields(originalPrefs)
	if !fresh.Changed {
		if err := a.saveTerminalPreferencesLocked(ctx, enabled, bypass); err != nil {
			return err
		}
		*result = RuntimeSettingsResult{Settings: fresh.Current, Controller: controllerAddress, Changed: originalPrefs != nextPrefs}
		if bypass != nil {
			return a.publishTerminalBypass(*bypass)
		}
		return nil
	}
	oldManifest := m
	oldManifest.accessRules = fresh.Current.AccessRules
	m.Controller, m.Port, m.Listeners = controllerAddress, active.MixedPort, active.ListenerOptions
	m.PausedController = nil
	if fresh.Proposed.ExternalControlPaused {
		m.PausedController = &savedController{Address: fresh.Proposed.controller(), ControllerOptions: fresh.Proposed.ControllerOptions}
	}
	if fresh.SecretChanged {
		m.Secret = fresh.replacementSecret()
		m.SecretRevision = randomID()
		fresh.Proposed.secretRevision = m.SecretRevision
	}
	change := planGeoTransition(m.GeoSources, checked.geo)
	m.GeoSources = checked.geo.Sources
	base := filepath.Join(a.Home, "installation")
	next, err := a.writeGeneration(base, m, checked.config)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.RemoveAll(filepath.Join(base, next))
		}
	}()
	oldGuard, err := a.generationGuard(old)
	if err != nil {
		return err
	}
	newGuard, err := a.generationGuard(next)
	if err != nil {
		return err
	}
	// Validation may be slow; inspect again immediately before authorizing
	// any live change. A different running process needs a new user review.
	status, err := a.Service.Inspect(ctx)
	if err != nil {
		return err
	}
	identity, _ := json.Marshal([]any{a.Home, a.Name, old, oldGuard, m.BinarySHA, status.Active, status.State, profileProcess(status)})
	if digest(identity) != fresh.guard {
		return diagnostic.New("diagnostic.settings.checkChanged", "service changed while checking the settings; review them again")
	}
	bin, activeConfig, data := a.paths()
	if err := a.Service.Verify(ctx, bin, activeConfig, data); err != nil {
		return err
	}
	// A saved address edited while paused changes only the manifest.
	// No live patch or recovery restart is needed for that generation switch.
	hot := fresh.Active && !fresh.RestartRequired && (fresh.accountsChanged || fresh.Current.activeListeners() != active)
	p := pending{Old: old, New: next, Active: hot || fresh.RestartRequired, OldGuard: oldGuard, NewGuard: newGuard, HotReload: hot, ListenerPatch: hot && !fresh.accountsChanged, Geo: change}
	p.PreviousTerminalDefault, p.PreviousTerminalBypass = originalPrefs.changedFields(nextPrefs)
	if err := a.checkGeoUndoDestination(p); err != nil {
		return err
	}
	raw, _ := json.Marshal(p)
	journal := filepath.Join(a.Home, "apply-pending.json")
	if err := store.Replace(journal, raw, nil, 0600); err != nil {
		_, statErr := os.Lstat(journal)
		keep = statErr == nil
		return err
	}
	keep = true
	rollback := func(cause error) error {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		recoveryErr := a.recover(cleanup)
		if recoveryErr != nil {
			if !hot {
				return errors.Join(cause, recoveryErr)
			}
			return diagnostic.New("diagnostic.profile.reloadRecovery", "reload failed and recovery could not be confirmed: %w", errors.Join(cause, recoveryErr))
		}
		// A directory sync failure can be reported after the journal was removed.
		// Never unlink the generation that current still references.
		target, linkErr := os.Readlink(filepath.Join(base, "current"))
		keep = linkErr != nil || target != old
		if hot && !keep {
			return diagnostic.New("diagnostic.profile.reloadRestored", "previous configuration restored: %w", cause)
		}
		return cause
	}
	current, previous := filepath.Join(base, "current"), old
	if change != nil {
		if err := a.installGeoCandidate(ctx, current, &p, &raw, checked.geo); err != nil {
			return rollback(err)
		}
		previous = geoBarrier(old)
	} else if fresh.RestartRequired {
		if err := a.Service.Action(ctx, "stop"); err != nil {
			return rollback(err)
		}
	}
	if fresh.RestartRequired {
		stopped, err := a.Service.Inspect(ctx)
		if err != nil || stopped.Active {
			return rollback(errors.Join(diagnostic.New("diagnostic.settings.stopRequired", "managed service did not stop before changing ports"), err))
		}
		// Once our old sockets are gone, repeat the preflight without exemptions.
		if err := a.checkListenerFiles(ctx, fresh.Proposed); err != nil {
			return rollback(err)
		}
		if err := checkRuntimePorts(ctx, manifest{}, fresh.Proposed, service.Status{}); err != nil {
			return rollback(err)
		}
	}
	if p.ListenerPatch {
		if err := a.patchSettingsReady(ctx, oldManifest, m, status, &p, &raw); err != nil {
			return rollback(err)
		}
	}
	if err := store.Switch(current, next, previous); err != nil {
		return rollback(err)
	}
	switch {
	case hot && fresh.accountsChanged:
		if err := a.applyProfileReady(ctx, m, status, &p, &raw, controller.Client.Reload); err != nil {
			return rollback(err)
		}
		if err := a.confirmSettings(ctx, oldManifest, m, status); err != nil {
			return rollback(err)
		}
	case fresh.RestartRequired:
		if err := a.restartReady(ctx, m); err != nil {
			return rollback(err)
		}
		if err := a.client(m, 0).ConfirmProxyPorts(ctx, changedProxyPorts(oldManifest, m)); err != nil {
			return rollback(err)
		}
	default:
		// A process could have started or respawned while current still
		// pointed to the previous generation.
		if err := a.checkProfileProcess(ctx, status); err != nil {
			return rollback(err)
		}
	}
	if err := ctx.Err(); err != nil {
		return rollback(err)
	}
	if err := a.saveTerminalPreferencesLocked(ctx, enabled, bypass); err != nil {
		return rollback(err)
	}
	if change != nil {
		if err := a.commitGeoJournal(&p, &raw); err != nil {
			return err
		}
	} else if err := store.Remove(journal, raw); err != nil {
		return rollback(err)
	}
	*result = RuntimeSettingsResult{Settings: fresh.Proposed, Controller: controllerAddress, Restarted: fresh.RestartRequired, HotApplied: hot, Changed: true}
	port := result.Settings.LoopbackMixedPort()
	var desktopErr error
	if !fresh.Active || port == 0 {
		desktopErr = a.reconcileManagedDesktop(ctx, 0)
	} else {
		desktopErr = a.syncRunningDesktopLocked(ctx)
	}
	if !fresh.Active {
		port = 0
	}
	endpoint, err := a.configuredTerminalEndpointLocked(ctx, port, m.proxyUsers)
	if errors.Is(err, errTerminalAuthRequired) {
		endpoint = a.terminalEndpoint(0)
	} else if err != nil {
		return errors.Join(desktopErr, err)
	}
	if publishErr := publishTerminalEndpoint(endpoint); publishErr != nil {
		return errors.Join(desktopErr, diagnostic.New("diagnostic.settings.endpointPublish", "ports were saved, but terminal proxy endpoint could not be published: %w", publishErr))
	}
	return desktopErr
}

func changedProxyPorts(old, next manifest) map[string]int {
	changes := make(map[string]int)
	for _, port := range []struct {
		key      string
		from, to int
	}{
		{"mixed-port", old.Port, next.Port},
		{"port", old.Listeners.HTTPPort, next.Listeners.HTTPPort},
		{"socks-port", old.Listeners.SOCKSPort, next.Listeners.SOCKSPort},
		{"redir-port", old.Listeners.RedirPort, next.Listeners.RedirPort},
		{"tproxy-port", old.Listeners.TProxyPort, next.Listeners.TProxyPort},
	} {
		if port.from != port.to {
			changes[port.key] = port.to
		}
	}
	return changes
}

func (s *RuntimeSettings) preserveHiddenPorts(installed mihomo.ListenerOptions) {
	s.CoreOS = installed.CoreOS
	if !installed.SupportsRedirect() {
		s.RedirPort = installed.RedirPort
	}
	if !installed.SupportsTProxy() {
		s.TProxyPort = installed.TProxyPort
	}
}

// generationGuard protects both settings metadata and bytes. Recovery checks
// both generations before moving the pointer, preserving any later user edits.
func (a *App) generationGuard(target string) (string, error) {
	if !generationName.MatchString(target) {
		return "", diagnostic.New("diagnostic.settings.generationInvalid", "invalid configuration generation")
	}
	dir := filepath.Join(a.Home, "installation", target)
	if err := existingDir(dir); err != nil {
		return "", err
	}
	raw, err := store.Read(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return "", err
	}
	config, err := store.Read(filepath.Join(dir, "config.yaml"))
	if err != nil {
		return "", err
	}
	var m manifest
	if json.Unmarshal(raw, &m) != nil || m.ID == "" || m.Service != a.Name || digest(config) != m.SHA {
		return "", diagnostic.New("diagnostic.settings.generationChanged", "configuration generation changed; preserving files for manual inspection")
	}
	tree, err := installationTree(dir)
	if err != nil {
		return "", err
	}
	if tree["manifest.json"] != "file:"+digest(raw) || tree["config.yaml"] != "file:"+digest(config) {
		return "", diagnostic.New("diagnostic.settings.generationCheckChanged", "configuration changed while checking its generation; review again")
	}
	identity, _ := json.Marshal(tree)
	return digest(identity), nil
}

// Only fields owned by Mihomo's external control server require its lifecycle.
func (s RuntimeSettings) controlSettingsChanged(next RuntimeSettings) bool {
	s, next = s.activeListeners(), next.activeListeners()
	return s.controller() != next.controller() || s.ControllerOptions != next.ControllerOptions
}

func (a *App) patchSettingsReady(ctx context.Context, from, to manifest, status service.Status, p *pending, raw *[]byte) error {
	client := a.client(to, status.PID)
	err := a.trackedReload(ctx, status, p, raw, func() (bool, error) {
		// Mihomo rebinds each protocol in order. Release any port moving
		// between protocols before another listener tries to acquire it.
		interim := from
		held := []*int{&interim.Port, &interim.Listeners.HTTPPort, &interim.Listeners.SOCKSPort, &interim.Listeners.RedirPort, &interim.Listeners.TProxyPort}
		wanted := []int{to.Port, to.Listeners.HTTPPort, to.Listeners.SOCKSPort, to.Listeners.RedirPort, to.Listeners.TProxyPort}
		release := false
		for i, port := range held {
			if *port != 0 && *port != wanted[i] && slices.Contains(wanted, *port) {
				*port = 0
				release = true
			}
		}
		if release {
			if replied, err := client.PatchListeners(ctx, interim.Listeners, interim.Port, interim.accessRules); err != nil {
				return replied, err
			}
		}
		return client.PatchListeners(ctx, to.Listeners, to.Port, to.accessRules)
	})
	if err != nil {
		return err
	}
	if err := a.confirmSettings(ctx, from, to, status); err != nil {
		return err
	}
	if err := a.waitReady(ctx, to); err != nil {
		return err
	}
	return a.checkProfileProcess(ctx, status)
}

func (a *App) confirmSettings(ctx context.Context, from, to manifest, status service.Status) error {
	if err := a.confirmListenerSockets(status.PID, from, to); err != nil {
		return err
	}
	if err := a.client(to, status.PID).ConfirmListeners(ctx, to.Listeners, to.Port, to.accessRules); err != nil {
		return err
	}
	return a.checkProfileProcess(ctx, status)
}
