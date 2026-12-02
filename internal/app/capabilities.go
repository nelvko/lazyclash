package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/service"
)

type Capability struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

type Capabilities struct {
	Scope       string     `json:"scope"`
	Backend     string     `json:"backend,omitempty"`
	Runtime     Capability `json:"runtime"`
	Autostart   Capability `json:"autostart"`
	TUN         Capability `json:"tun"`
	SystemProxy Capability `json:"system_proxy"`
}

type autostartService interface {
	SetEnabled(context.Context, bool) error
}

// The service scope controls host TUN authorization independently of the backend.
func (a *App) serviceCapabilities() Capabilities {
	_, canEnable := a.Service.(autostartService)
	backend := a.backendName()
	c := Capabilities{
		Scope:     "user",
		Backend:   backend,
		Runtime:   Capability{Supported: a.Service != nil},
		Autostart: Capability{Supported: canEnable && backend != service.BuiltinBackend},
		TUN:       Capability{Reason: "TUN controls host traffic and requires a root-managed system service; the user service supports ordinary HTTP/SOCKS proxying"},
	}
	if backend == service.BuiltinBackend {
		c.Autostart.Reason = "The built-in supervisor does not configure startup at boot"
	}
	if s, ok := a.Service.(interface{ ServiceScope() service.Scope }); ok && s.ServiceScope() == service.System {
		c.Scope = "system"
		c.TUN = Capability{Supported: true}
	}
	if a.Service == nil {
		c.Runtime.Reason = "Core management requires Linux"
		if a.PlatformError != nil {
			c.Runtime.Reason = a.PlatformError.Error()
		}
	}
	return c
}
