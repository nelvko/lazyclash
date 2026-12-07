package app

import (
	"context"
	"encoding/json"
	"net"
	"slices"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/store"
)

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
