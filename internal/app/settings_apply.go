package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/store"
)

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
			prefs, _, err := preferences.Read(a.SettingsDir)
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
