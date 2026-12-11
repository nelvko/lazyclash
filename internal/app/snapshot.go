package app

import (
	"context"
	"errors"
	"maps"
	"runtime"
	"sort"
	"time"

	"github.com/nelvko/lazyclash/internal/mihomo"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/mihomo/release"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/service"
	"github.com/nelvko/lazyclash/internal/service/tun"
	"github.com/nelvko/lazyclash/internal/shellintegration"
)

type Snapshot struct {
	TUN                  bool
	TUNActual            *bool
	TUNError             string
	TUNWarning           string `json:",omitempty"`
	TUNWarningDiagnostic error  `json:"-"`
	Installed            bool
	Version              string
	RunningVersion       string
	ConfigReady          bool
	HasRun               bool
	GuideDismissed       bool
	UnvalidatedProfiles  []string
	ServiceObservedAt    time.Time `json:"-"`
	ServiceName          string    `json:"-"`
	Service              service.Status
	ServiceError         string
	ServiceDiagnostic    error `json:"-"`
	Controller           string
	ControlSocket        string
	MixedPort            int
	RuntimeSettings      RuntimeSettings
	CoreSettings         mihomo.GeneralSettings
	GeoRestartPending    bool
	TerminalBypass       BypassPreview `json:"-"`
	TerminalDefault      bool
	TerminalPort         int // Positive only when observed on the owned, running core.
	TerminalProxy        shellintegration.Status
	SystemProxy          SystemProxyStatus
	ProfilePending       bool
	ProfileEditNotices   int `json:",omitempty"`
	Generation           string
	Applied              string
	AppliedRecipeHash    string `json:"-"`
	AppliedName          string
	Profiles             []string
	ProfileDetails       []ProfileInfo
	Groups               []controller.Group
	Proxies              map[string]controller.Proxy
	ProxyMembers         controller.ProxyMembers    `json:"-"`
	ProxyDelaySource     ProxyDelaySource           `json:"-"`
	ClientSettings       preferences.ClientSettings `json:"-"`
	proxyDelayRevisions  map[proxyDelayScope]proxyDelayRevision
	proxyDelayPartial    bool
	APIError             string
	APIDiagnostic        error `json:"-"`
	Desired              DesiredState
	Operation            OperationState
	Drift                string
	Mode                 ModeStatus
	Capabilities         Capabilities

	TerminalAuthRequired      bool
	ReleaseDownloadDiagnostic error `json:"-"`
	ProxyMembersDiagnostic    error `json:"-"`
}

func (a *App) Snapshot(ctx context.Context) (Snapshot, error) {
	var out Snapshot
	var observed controller.Configuration
	var terminalPublicationError error
	err := a.locked(ctx, func() error {
		out.Capabilities = a.serviceCapabilities()
		if out.Capabilities.Runtime.Supported {
			out.ReleaseDownloadDiagnostic = release.CheckArchitecture(runtime.GOARCH)
		}
		prefs, _, err := preferences.Read(a.SettingsDir)
		if err != nil {
			return err
		}
		out.ClientSettings = prefs.Client
		out.TerminalDefault = prefs.TerminalDefault
		out.TerminalBypass.Custom = prefs.TerminalBypass
		out.HasRun = prefs.HasRun
		out.GuideDismissed = prefs.GuideDismissed
		m, generation, err := a.load()
		if err != nil && !a.installationAbsent(err) {
			return err
		}
		if err == nil {
			out.TUN = m.TUN
			out.Installed = true
			out.ConfigReady = true
			out.Version = m.Version
			out.ServiceName = m.Service
			out.Controller = m.Controller
			out.ControlSocket = a.controlSocket()
			out.MixedPort = m.Port
			out.RuntimeSettings = manifestSettings(m)
			out.CoreSettings = m.CoreSettings
			out.Applied = m.selectedProfile()
			out.ProfileEditNotices = m.EditNotices
			if m.Build != nil {
				out.AppliedRecipeHash = m.Build.fingerprint()
			}
			out.Generation = generation
			r, _, err := a.loadRuntimeRecord(m)
			if err != nil {
				return err
			}
			out.Desired, out.Operation = r.Desired, r.Operation
			stopped, err := a.stopIntent()
			if err != nil {
				return err
			}
			if stopped != nil {
				out.Desired.Known, out.Desired.Running = true, false
			}
			out.Mode.Desired = m.Mode
		}
		if a.Service == nil {
			out.Service.State = "unsupported"
			if a.PlatformError != nil {
				out.ServiceError = a.PlatformError.Error()
				out.ServiceDiagnostic = a.PlatformError
			}
		} else {
			s, err := a.Service.Inspect(ctx)
			out.Service = s
			if err != nil {
				out.ServiceError = err.Error()
				out.ServiceDiagnostic = err
			}
		}
		out.ServiceObservedAt = time.Now()
		out.GeoRestartPending = m.GeoScheduleAtStart.pending(out.Service, m.CoreSettings)
		if out.Installed && a.Service != nil && out.ServiceError == "" {
			bin, config, data := a.paths()
			if err := a.Service.Verify(ctx, bin, config, data); err != nil {
				out.ServiceError = err.Error()
				out.ServiceDiagnostic = err
			}
		}
		stopped := !out.Service.Active && out.Service.PID == 0 && (out.Service.State == "inactive" || out.Service.State == "failed" || out.Service.State == "not-found")
		lib, _, err := a.library().Load()
		if err != nil {
			return err
		}
		out.Profiles = lib.OrderedProfileIDs()
		out.ProfileDetails = make([]ProfileInfo, 0, len(lib.Profiles))
		for _, name := range out.Profiles {
			info, err := a.profileInfo(lib, name, m, out.Installed)
			if err != nil {
				return err
			}
			out.ProfileDetails = append(out.ProfileDetails, info)
			if !info.Validated {
				out.UnvalidatedProfiles = append(out.UnvalidatedProfiles, name)
			}
			if name == out.Applied {
				out.ProfilePending = info.Pending
				out.AppliedName = info.Name
			}
		}
		sort.Strings(out.UnvalidatedProfiles)
		if out.Installed && out.ServiceError != "" {
			out.APIError = "Managed service is unavailable; resolve the service diagnostic first"
		} else if out.Installed && out.Service.Active {
			revisions := a.proxyDelayRevisions()
			client, closeReads := a.client(m, out.Service.PID).ReadSession()
			defer closeReads()
			out.RunningVersion, err = client.Version(ctx)
			if err != nil {
				out.APIError = err.Error()
				out.APIDiagnostic = err
			} else if !prefs.HasRun {
				// An owned running engine also proves a first run completed,
				// including starts performed outside this CLI.
				if err := a.markHasRunLocked(ctx); err != nil {
					return err
				}
				out.HasRun = true
			}
			out.Proxies, err = client.Proxies(ctx)
			if err != nil {
				out.APIError = err.Error()
				out.APIDiagnostic = err
			} else {
				out.Groups = controller.ProxyGroups(out.Proxies)
				if len(out.Groups) > 0 {
					// The group directory remains usable if supplemental metadata is unavailable.
					out.ProxyMembers, err = readProxyMembers(ctx, client, out.Proxies)
					out.ProxyMembersDiagnostic = err
				}
				out.ProxyDelaySource = proxyDelaySource(runtimeIdentity{installation: m.ID, pid: out.Service.PID, started: out.Service.StartTimestampMonotonic}, generation, revisions)
				out.proxyDelayRevisions = revisions
				out.proxyDelayPartial = !maps.Equal(revisions, a.proxyDelayRevisions())
			}
			out.Mode.Running = true
			cfg, err := client.Configuration(ctx)
			if err != nil {
				out.Mode.Error = err.Error()
				out.Mode.ErrorDiagnostic = err
			} else {
				out.Mode.Actual = cfg.Mode
				observed = cfg
				out.TUNActual = &cfg.TUN
				if cfg.TUN != out.TUN {
					out.TUNError = "Running TUN differs from the saved policy; restart the service"
				} else if cfg.TUN {
					lifecycle := tun.Lifecycle{Home: a.Home, Name: a.Name, InstanceID: m.ID, Enabled: true}
					if warning := lifecycle.TCPWarning(); warning != nil {
						out.TUNWarning, out.TUNWarningDiagnostic = warning.Error(), warning
					}
				}
			}
		} else if out.Installed {
			out.APIError = "Start the service to view proxy groups"
		}
		out.Drift = runtimeDrift(out.Desired, out.Service, out.APIError, out.Capabilities.Autostart.Supported)
		if out.Drift == "" && out.Mode.Actual != "" && out.Mode.Desired != out.Mode.Actual {
			out.Drift = "The running mode differs from the saved configuration; apply the desired mode again"
		}
		terminalPort, desktopPort := out.RuntimeSettings.observedLoopbackPorts(observed)
		if terminalPort >= 0 {
			endpoint, probeErr := a.probeTerminalEndpoint(ctx, terminalPort, m.proxyUsers, prefs.TerminalBypass)
			switch {
			case probeErr == nil:
				out.TerminalPort, out.TerminalAuthRequired = terminalPort, endpoint.AuthHash != ""
				terminalPublicationError = publishTerminalEndpoint(endpoint)
			case errors.Is(probeErr, errTerminalAuthRequired):
				// A live listener has requested credentials the instance cannot supply.
				out.TerminalPort, out.TerminalAuthRequired = terminalPort, true
				terminalPublicationError = publishTerminalEndpoint(a.terminalEndpoint(0))
			}
		} else if !out.Installed || out.ServiceError == "" && stopped {
			desktopPort = 0
		}
		out.Capabilities.SystemProxy, out.SystemProxy = a.observeSystemProxy(ctx, desktopPort, prefs.SystemBypass)
		out.SystemProxy.Bypass.Custom = prefs.SystemBypass
		return ctx.Err()
	})
	out.TerminalProxy = a.terminalProxyStatus()
	out.TerminalBypass = terminalBypassPreview(out.TerminalBypass.Custom, out.TerminalProxy)
	if terminalPublicationError != nil {
		out.TerminalProxy.Detail = terminalPublicationError.Error()
	}
	return out, err
}
