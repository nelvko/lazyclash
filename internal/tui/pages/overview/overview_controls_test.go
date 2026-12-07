package overview

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/service"
)

func TestOverviewControlStatesRemainExplicit(t *testing.T) {
	o := View{Snapshot: app.Snapshot{
		Installed: true, Service: service.Status{Active: true, State: "active"},
		Capabilities: app.Capabilities{Scope: "user", Runtime: app.Capability{Supported: true}},
		Mode:         app.ModeStatus{Desired: "rule", Actual: "rule", Running: true},
	}}
	o.Snapshot.TerminalProxy.State = "off"
	block := overviewNetworkCard(o, 56)
	plain := ansi.Strip(strings.Join(block.Lines, "\n"))
	if hasAction(block.Targets, "tun.toggle") || !strings.Contains(plain, "System only") || strings.Contains(plain, "Unsupported") || strings.Contains(plain, "System proxy") || !hasAction(block.Targets, "network.configure") {
		t.Fatal("network card must show only available capabilities and one settings entry")
	}
	o.Busy = true
	core := overviewCoreCard(o, 56)
	if hasAction(core.Targets, "core.toggle") {
		t.Fatal("busy core exposed its status switch as actionable")
	}
	if block := overviewModeCard(o, 56); len(block.Targets) != 0 {
		t.Fatal("busy mode control retained an actionable target")
	}
}
