package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/preferences"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
)

func TestAppSettingsTabsAreIndependentAndStable(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, width := range []int{24, 40, 80} {
			t.Run(fmt.Sprintf("%s/%d", language, width), func(t *testing.T) {
				o := settingspage.Options{Locale: i18n.New(language), Snapshot: settingsTestSnapshot()}
				baseHeight := 0
				rows := []string{"editor.configure", string(preferences.SubscriptionUserAgent), string(preferences.ManualDelayEndpoint)}
				for i, tab := range []settingspage.AppTab{settingspage.AppGeneral, settingspage.AppSubscriptions, settingspage.AppSpeedTest} {
					o.AppTab = tab
					card := settingspage.Interface(o, width)
					if baseHeight == 0 {
						baseHeight = len(card.Lines)
					}
					body := ansi.Strip(strings.Join(card.Lines, "\n"))
					if strings.Contains(body, "%!") || (width == 80 && tab == settingspage.AppSubscriptions &&
						!strings.Contains(body, o.Locale.T("settings.seconds", "45"))) {
						t.Fatalf("invalid or missing visible timeout: %s", body)
					}
					if len(card.Lines) != baseHeight {
						t.Fatalf("app card height changed with tab: base=%d got=%d", baseHeight, len(card.Lines))
					}
					for j, id := range rows {
						if (i == j) != hasAction(card.Targets, id) {
							t.Fatalf("app tab %s exposed wrong actions: %v", tab.ID(), card.Targets)
						}
					}
					for _, tabID := range []string{settingspage.AppGeneral.ID(), settingspage.AppSubscriptions.ID(), settingspage.AppSpeedTest.ID()} {
						if !hasAction(card.Targets, tabID) {
							t.Fatalf("missing tab target %s", tabID)
						}
					}
				}
			})
		}
	}
}

func TestAppSettingsSelectSaveResetAndCancel(t *testing.T) {
	for _, width := range []int{118, 80} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			b := &fakeBackend{snapshot: settingsTestSnapshot()}
			m := ready(b)
			m.page, m.focus, m.width, m.height = "settings", settingspage.AppGeneral.ID(), width, 32
			m.layout()
			m, _ = update(m, special(tea.KeyRight))
			if m.settings.AppTab != settingspage.AppSubscriptions || m.settings.Tab != settingspage.Access ||
				m.focus != settingspage.AppSubscriptions.ID() {
				t.Fatal("arrow navigation did not switch only app tabs")
			}
			id := string(preferences.SubscriptionTimeout)
			m, _ = click(m, findTarget(t, m, id))
			if m.form != clientPreferenceForm || m.input.Placeholder != "45" || m.input.Value() != "" {
				t.Fatalf("not editing the optional default timeout: %q %q", m.input.Value(), m.input.Placeholder)
			}
			m.input.SetValue("invalid")
			if cmd := m.saveClientSetting(); m.busy || m.failure == "" {
				t.Fatalf("invalid timeout not stopped in the form: %v", cmd != nil)
			}
			m.input.SetValue("80")
			cmd := m.saveClientSetting()
			if cmd == nil || !m.busy {
				t.Fatal("valid timeout did not queue a save")
			}
			m, _ = update(m, cmd())
			if m.form != "" || m.focus != id || m.snapshot.ClientSettings.TimeoutSeconds() != 80 ||
				b.snapshot.ClientSettings.TimeoutSeconds() != 80 || m.settings.AppTab != settingspage.AppSubscriptions {
				t.Fatal("save did not return to its control with committed data")
			}
			m, _ = click(m, findTarget(t, m, id))
			m.input.SetValue("")
			m, _ = update(m, m.saveClientSetting()())
			if m.snapshot.ClientSettings.TimeoutSeconds() != 45 || m.snapshot.ClientSettings.SubscriptionTimeoutSeconds != 0 {
				t.Fatal("clear-and-save did not reset the default timeout")
			}
			m, _ = click(m, findTarget(t, m, settingspage.AppSpeedTest.ID()))
			delay := string(preferences.ManualDelayEndpoint)
			m, _ = click(m, findTarget(t, m, delay))
			m.input.SetValue("https://example.invalid/test")
			m, _ = update(m, special(tea.KeyEscape))
			if m.form != "" || m.focus != delay || m.snapshot.ClientSettings.DelayURL() != controller.DefaultProxyDelayURL {
				t.Fatal("Cancel lost the opener or wrote the draft")
			}
			m, _ = click(m, findTarget(t, m, settingspage.AppGeneral.ID()))
			m.revealContentFocus()
			m.layout()
			if !strings.Contains(ansi.Strip(m.screen), m.tr(settingspage.ClientUpdateID)) {
				t.Fatal("General tab lost the existing update control")
			}
		})
	}
}

func TestProxyDelaySamplesFollowChangedAppSettingWithoutLosingLocation(t *testing.T) {
	m, _ := proxiesModel(t, 150, 34)
	m.focus = "node.0.1"
	const target = "https://probe.test/new"
	leaf := m.snapshot.Proxies["HK 01"]
	leaf.History = []controller.ProxyHistory{{Time: time.Now(), Delay: 999}}
	leaf.DelayByURL = map[string]controller.ProxyURLHistory{
		target:                          {History: []controller.ProxyHistory{{Time: time.Now(), Delay: 71}}},
		controller.DefaultProxyDelayURL: {History: []controller.ProxyHistory{{Time: time.Now(), Delay: 37}}},
	}
	m.snapshot.Proxies["HK 01"] = leaf
	setProxyTestMeasurement(t, &m, "PROXY", "HK 01", controller.ProxyDelay{State: "success", Delay: 19, URL: controller.DefaultProxyDelayURL})
	if got := m.proxyFrame().Delay("PROXY", "HK 01").Result.Delay; got != 19 {
		t.Fatalf("fixture expected manual sample, got %d", got)
	}
	m.snapshot.ClientSettings.ManualDelayURL = target
	m.syncProxies()
	if result := m.proxyFrame().Delay("PROXY", "HK 01").Result; result.Delay != 71 || result.URL != target {
		t.Fatalf("wrong URL history after preference change: %+v", result)
	}
	if m.focus != "node.0.1" || m.proxies.ActiveGroup != "PROXY" || len(m.proxies.Latency.Samples) != 0 {
		t.Fatal("URL update lost browsing context or retained inapplicable samples")
	}
	m.snapshot.ClientSettings.ManualDelayURL = "https://probe.test/unused"
	m.syncProxies()
	if result := m.proxyFrame().Delay("PROXY", "HK 01").Result; result.State != "" || result.Delay != 0 {
		t.Fatalf("aggregate core history was incorrectly shown for a different endpoint: %+v", result)
	}
}
