package app

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/nelvko/lazyclash/internal/desktopproxy"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/localproxy"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

// BypassPreview contains display-safe observations for the local settings editor.
type BypassPreview struct {
	Custom, Inherited, Current string
	Hidden, Reversed           bool
}

func (p BypassPreview) Effective(scope localproxy.BypassScope, custom string) string {
	list := localproxy.MergeBypass(p.Inherited, localproxy.Bypass, custom)
	if scope == localproxy.TerminalBypass && slices.Contains(strings.Split(list, ","), "*") {
		return "*"
	}
	return list
}

func terminalBypassPreview(custom string, status shellintegration.Status) BypassPreview {
	current, hidden := localproxy.DisplayBypass(os.Getenv("no_proxy"), os.Getenv("NO_PROXY"))
	preview := BypassPreview{Custom: custom, Current: current, Inherited: current, Hidden: hidden}
	var owner string
	if status.Loaded {
		owner = status.SessionID
	} else if shellintegration.ManualShell(status.Shell) {
		owner = "manual:" + strconv.Itoa(os.Getppid())
	}
	if owner != "" {
		if base, ok := strings.CutPrefix(os.Getenv("LAZYCLASH_SHELL_BYPASS_BASE"), owner+"|"); ok {
			var omitted bool
			preview.Inherited, omitted = localproxy.DisplayBypass(base)
			preview.Hidden = preview.Hidden || omitted
		}
	}
	return preview
}

func configuredSystemBypass(custom string) []string {
	return strings.Split(localproxy.MergeBypass(localproxy.Bypass, custom), ",")
}

func (a *App) publishTerminalBypass(value string) error {
	manager, err := shellintegration.New()
	if err == nil {
		err = manager.PublishBypass(a.proxyNamespace(), value)
	}
	if err != nil {
		return diagnostic.New("bypass.sync", "List saved. Synchronization failed: %w", err)
	}
	return nil
}

// SaveSystemProxyBypass also works outside a desktop session. An owned desktop
// reconciles after the preference commit and can retry on a subsequent snapshot.
func (a *App) SaveSystemProxyBypass(ctx context.Context, original, draft string) error {
	value, err := localproxy.NormalizeBypass(localproxy.SystemBypass, draft)
	if err != nil {
		return err
	}
	return a.locked(ctx, func() error {
		p, raw, err := preferences.Read(a.SettingsDir)
		if err != nil {
			return err
		}
		if p.SystemBypass != value {
			if p.SystemBypass != original {
				return diagnostic.New("bypass.stale", "The saved list changed. Reopen the editor to load it.")
			}
			p.SystemBypass = value
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := preferences.Write(ctx, a.SettingsDir, p, raw); err != nil {
				return err
			}
		}
		status, err := desktopproxy.Inspect(ctx, a.proxyNamespace())
		if err == nil && status.Owned && !status.Conflict && status.Applied {
			err = desktopproxy.Reconcile(ctx, a.proxyNamespace(), status.Port, configuredSystemBypass(value))
		}
		if err != nil {
			return diagnostic.New("bypass.sync", "List saved. Synchronization failed: %w", err)
		}
		return nil
	})
}
