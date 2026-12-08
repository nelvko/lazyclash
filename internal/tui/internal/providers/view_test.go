package providers

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

func renderPanel(m *Frame, width, height int) (string, []layout.Region) {
	modalHeight := height
	if width >= 20 && height >= 7 {
		modalHeight--
	}
	w, h := width, modalHeight
	if width >= 110 && height >= 30 {
		w, h = min(96, w-12), min(34, h-4)
	}
	bounds := layout.Region{X: (width - w) / 2, Y: (height - h) / 2, W: w, H: h}
	return m.Render("", func() components.Surface {
		return components.NewSurface(bounds, width, height, theme.ModalBackground, false)
	})
}

func hasAction(targets []layout.Region, id string) bool {
	for _, hit := range targets {
		if hit.ID == id {
			return true
		}
	}
	return false
}

func findTarget(t *testing.T, targets []layout.Region, id string) layout.Region {
	t.Helper()
	for _, hit := range targets {
		if hit.ID == id {
			return hit
		}
	}
	t.Fatalf("missing target %q", id)
	return layout.Region{}
}

func TestRulesProvidersModalKeepsFixedControlsAndClipsEverySize(t *testing.T) {
	for _, size := range [][2]int{{160, 45}, {110, 30}, {80, 24}, {60, 20}, {40, 16}, {24, 13}, {20, 7}, {5, 2}, {1, 1}} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			m, _ := rulesFrame(t, 35)
			view, hits := renderPanel(m, size[0], size[1])
			assertCanvas(t, view, size[0], size[1])
			assertRegions(t, hits, size[0], size[1])
			close := findTarget(t, hits, "providers.back")
			if size[0] >= 24 && size[1] >= 13 {
				search := findTarget(t, hits, "providers.search")
				all := findTarget(t, hits, "providers.all")
				m.viewport.GotoBottom()
				_, hits = renderPanel(m, size[0], size[1])
				if findTarget(t, hits, "providers.back") != close || findTarget(t, hits, "providers.search") != search || findTarget(t, hits, "providers.all") != all {
					t.Fatal("provider scrolling moved the fixed header or footer")
				}
				if m.bounds.W != size[0] && size[0] < 110 {
					t.Fatal("narrow terminal did not use the full screen")
				}
			}
			m.Key(tea.KeyPressMsg{Code: tea.KeyEscape})
			if !m.CloseRequested {
				t.Fatal("Escape did not close the provider modal at a supported size")
			}
		})
	}
}

func TestRulesProvidersSearchPreservesNamesAndInlineIsReadOnly(t *testing.T) {
	m, backend := rulesFrame(t, 4)
	m.search.SetValue("inline")
	m.reconcileSelection()
	list := m.filtered()
	if len(list) != 1 || list[0].Name != backend.providers[3].Name {
		t.Fatal("provider source type search lost its exact provider")
	}
	if m.activate("provider.update."+list[0].Name) != nil || len(m.updates) != 0 {
		t.Fatal("Inline provider exposed an update operation")
	}
	body := m.body(100, 13)
	for _, target := range body.Targets {
		if strings.HasPrefix(target.ID, "provider.update.") {
			t.Fatal("Inline row included a mouse update target")
		}
	}
	m.search.SetValue("provider-01")
	m.reconcileSelection()
	if m.selected != backend.providers[1].Name {
		t.Fatal("filtered provider selection did not reconcile by name")
	}
	m.editing = true
	m.search.Focus()
	m.searchKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.editing || m.search.Focused() || m.Focus != "provider.row."+backend.providers[1].Name {
		t.Fatal("finishing search did not focus its matching provider")
	}
}

func TestRulesProvidersNarrowRowsKeepNamesWithoutInvisibleUpdateTargets(t *testing.T) {
	m, _ := rulesFrame(t, 3)
	provider := m.snapshot.Providers[0]
	label, _ := m.updateLabel(provider)
	for _, width := range []int{1, 5, 10, ansi.StringWidth(label) + 7} {
		body := m.body(width, 16)
		for _, target := range body.Targets {
			if strings.HasPrefix(target.ID, "provider.update.") {
				t.Fatalf("width %d retained an action where its button cannot fit", width)
			}
		}
		for _, line := range body.Lines {
			if ansi.StringWidth(line) > width {
				t.Fatalf("width %d overflowed: %q", width, ansi.Strip(line))
			}
		}
	}
	m.activate("provider.row." + provider.Name)
	if command := m.enqueue([]string{provider.Name}); command == nil {
		t.Fatal("hiding narrow mouse actions also disabled the selected provider update")
	}
}

func TestRulesProvidersModalWheelOnlyScrollsItsBody(t *testing.T) {
	m, _ := rulesFrame(t, 35)
	_, hits := renderPanel(m, 160, 45)
	p := m.Model
	for _, point := range [][2]int{{0, 0}, {p.bounds.X + 3, p.bounds.Y + 1}, {p.bounds.X + 3, p.bounds.Y + p.bounds.H - 2}} {
		m.Mouse(tea.MouseWheelMsg{X: point[0], Y: point[1], Button: tea.MouseWheelDown}, hits)
		if p.viewport.YOffset() != 0 {
			t.Fatal("wheel outside the provider body moved its viewport")
		}
	}
	m.Mouse(tea.MouseWheelMsg{X: p.bodyBounds.X + 1, Y: p.bodyBounds.Y + 1, Button: tea.MouseWheelDown}, hits)
	if p.viewport.YOffset() == 0 {
		t.Fatal("wheel inside the provider body did not move its viewport")
	}
	_, hits = renderPanel(m, 160, 45)
	m.Key(tea.KeyPressMsg{Code: tea.KeyEnd})
	_, hits = renderPanel(m, 160, 45)
	last := m.filtered()[34]
	if !hasAction(hits, "provider.row."+last.Name) {
		t.Fatal("End did not reveal its selected provider inside the modal viewport")
	}
}

func TestRulesProvidersEndingSearchRevealsItsFocusedProvider(t *testing.T) {
	for _, finish := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: tea.KeyEscape}} {
		t.Run(finish.String(), func(t *testing.T) {
			m, backend := rulesFrame(t, 35)
			_, _ = renderPanel(m, 160, 45)
			m.Key(tea.KeyPressMsg{Code: tea.KeyEnd})
			m.Key(tea.KeyPressMsg{Code: tea.KeyUp})
			_, _ = renderPanel(m, 160, 45)
			selected := m.selected
			m.focusSearch()
			_, _ = renderPanel(m, 160, 45)
			if m.viewport.YOffset() != 0 {
				t.Fatal("starting provider search did not reveal its top")
			}
			m.Key(finish)
			_, hits := renderPanel(m, 160, 45)
			if m.Focus != "provider.row."+selected || !hasAction(hits, m.Focus) {
				t.Fatal("ending unchanged search left its focused provider outside the viewport")
			}
			var updated string
			backend.update = func(_ context.Context, name string) error { updated = name; return nil }
			command := m.Key(tea.KeyPressMsg{Code: 'u', Text: "u"})
			providerMessages(command)
			if updated != selected {
				t.Fatalf("update targeted %q instead of the visible focused provider %q", updated, selected)
			}
		})
	}
}

func TestRulesProvidersResizeRevealsFocusWithoutPinningWheelScrolling(t *testing.T) {
	m, _ := rulesFrame(t, 35)
	_, _ = renderPanel(m, 160, 45)
	m.Key(tea.KeyPressMsg{Code: tea.KeyEnd})
	renderPanel(m, 160, 45)
	focused := m.Focus
	_, hits := renderPanel(m, 80, 24)
	if m.Focus != focused || !hasAction(hits, focused) {
		t.Fatal("shrinking the provider modal hid its focused provider")
	}
	m.viewport.GotoTop()
	_, hits = renderPanel(m, 80, 24)
	if m.viewport.YOffset() != 0 || hasAction(hits, focused) {
		t.Fatal("a normal render overrode independent provider scrolling")
	}
	_, hits = renderPanel(m, 40, 16)
	if !hasAction(hits, focused) {
		t.Fatal("a subsequent provider resize did not restore focus visibility")
	}
}

func TestAuxiliaryProviderEmptyStatesUseTheirContentViewport(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, kind := range []string{"empty", "empty-with-query", "filtered", "stopped", "failed", "loading"} {
			m, _ := rulesFrame(t, 1)
			m.Locale = i18n.New(language)
			if kind != "filtered" {
				m.snapshot.Providers = nil
			}
			want, action := "providers.none.rules", ""
			switch kind {
			case "empty-with-query":
				m.search.SetValue("missing")
			case "filtered":
				m.search.SetValue("missing")
				want = "providers.no_matches.rules"
			case "stopped":
				m.snapshot.State = "stopped"
				m.search.SetValue("missing")
				want = "providers.core_idle.rules"
			case "failed":
				m.err = errors.New("fixture provider read failed")
				m.search.SetValue("missing")
				want, action = "empty.providers.read_failed", "providers.reload"
			case "loading":
				m.received = false
				want = "providers.loading"
			}
			doc := m.body(74, 12)
			if len(doc.Lines) != 12 {
				t.Fatalf("%s/%s used %d rows outside the provider viewport", language, kind, len(doc.Lines))
			}
			label := m.tr(want)
			if action != "" {
				label += " " + ansi.Strip(components.Button(m.tr("providers.retry"), m.buttonOptions(action, components.ButtonModalSecondary)))
			}
			if row := assertAuxiliaryCentered(t, doc.Lines, label, 74); row <= 0 || row >= 10 {
				t.Fatalf("%s/%s placed its title at row %d", language, kind, row)
			}
			if action == "" && len(doc.Targets) != 0 || action != "" && (len(doc.Targets) != 1 || doc.Targets[0].ID != action) {
				t.Fatalf("%s/%s showed the wrong body actions: %+v", language, kind, doc.Targets)
			}
			if kind == "filtered" && strings.TrimSpace(ansi.Strip(strings.Join(doc.Lines, "\n"))) != m.tr(want) {
				t.Fatal("filtered providers should only show the centered message in the body")
			}
			if kind == "failed" && !strings.Contains(ansi.Strip(strings.Join(doc.Lines, "\n")), "fixture provider read failed") {
				t.Fatal("provider failure lost its diagnostic")
			}
		}
	}
}

func TestEmptyProviderPanelDiscardsOldListScroll(t *testing.T) {
	m, _ := rulesFrame(t, 40)
	renderPanel(m, 160, 45)
	m.viewport.SetYOffset(80)
	m.snapshot.Providers = nil
	view, _ := renderPanel(m, 160, 45)
	if m.viewport.YOffset() != 0 || !strings.Contains(ansi.Strip(view), m.tr("providers.none.rules")) {
		t.Fatal("empty provider panel retained its old list scroll")
	}
}

func assertAuxiliaryCentered(t *testing.T, lines []string, label string, width int) int {
	t.Helper()
	for row, line := range lines {
		plain := ansi.Strip(line)
		if !strings.Contains(plain, label) {
			continue
		}
		left := ansi.StringWidth(plain[:strings.Index(plain, label)])
		if want := (width - ansi.StringWidth(label)) / 2; left != want {
			t.Fatalf("%q starts at %d, want centered at %d", label, left, want)
		}
		return row
	}
	t.Fatalf("missing empty-state title %q:\n%s", label, ansi.Strip(strings.Join(lines, "\n")))
	return -1
}

func TestCompactProviderReadErrorKeepsRetryAndItsDiagnostic(t *testing.T) {
	for _, size := range [][2]int{{70, 13}, {40, 8}, {24, 7}} {
		m, backend := rulesFrame(t, 1)
		m.editing = true
		m.search.Focus()
		m.Focus = "providers.search"
		m.snapshot = snapshot{State: "unavailable", Error: "fixture read failed"}
		view, hits := renderPanel(m, size[0], size[1])
		retry := findTarget(t, hits, "providers.reload")
		close := findTarget(t, hits, "providers.back")
		plain := ansi.Strip(view)
		unwrapped := strings.Join(strings.Fields(plain), " ")
		if !strings.Contains(unwrapped, m.tr("empty.providers.read_failed")) || !strings.Contains(unwrapped, "fixture read failed") ||
			retry.Y >= close.Y || m.Focus != retry.ID || m.editing || m.search.Focused() {
			t.Fatalf("%v lost the failure, retry or focus on resize:\n%s", size, plain)
		}
		for _, delta := range []int{1, -1} {
			m.CycleFocus(delta)
			if m.Focus != close.ID {
				t.Fatalf("%v focus failed to reach close", size)
			}
			m.CycleFocus(delta)
			if m.Focus != retry.ID {
				t.Fatalf("%v focus failed to reach retry", size)
			}
		}
		m.Key(tea.KeyPressMsg{Code: '/', Text: "/"})
		if m.editing || m.Focus != retry.ID {
			t.Fatal("compact failure entered a hidden search field")
		}
		var retryRead tea.Cmd
		if size[1] == 13 {
			retryRead = m.Key(tea.KeyPressMsg{Code: tea.KeyEnter})
		} else {
			retryRead = m.Mouse(tea.MouseClickMsg{X: retry.X + retry.W/2, Y: retry.Y, Button: tea.MouseLeft}, hits)
		}
		if retryRead == nil || !m.pending {
			t.Fatalf("%v did not start the retry", size)
		}
		m.acceptRead(retryRead().(ReadResult))
		_, hits = renderPanel(m, size[0], size[1])
		if m.CloseRequested || len(m.filtered()) != len(backend.providers) || !hasAction(hits, m.Focus) {
			t.Fatalf("%v retry did not restore the provider list and visible focus", size)
		}
	}
}

func assertCanvas(t *testing.T, value string, width, height int) {
	t.Helper()
	lines := strings.Split(value, "\n")
	if len(lines) > height {
		t.Fatalf("%dx%d: got %d lines", width, height, len(lines))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w > width {
			t.Fatalf("%dx%d: line %d width %d: %q", width, height, i, w, ansi.Strip(line))
		}
	}
}

func assertRegions(t *testing.T, regions []layout.Region, width, height int) {
	t.Helper()
	for _, r := range regions {
		if r.X < 0 || r.Y < 0 || r.W <= 0 || r.H <= 0 || r.X+r.W > width || r.Y+r.H > height {
			t.Fatalf("outside %dx%d: %+v", width, height, r)
		}
	}
}

type proxyBackend struct{ list []controller.ProxyProvider }

func (b proxyBackend) ProxyProviders(ctx context.Context) (app.ProxyProviderSnapshot, error) {
	return app.ProxyProviderSnapshot{State: "ready", Providers: b.list}, ctx.Err()
}
func (proxyBackend) UpdateProxyProvider(ctx context.Context, _ string) error { return ctx.Err() }

func providerFrame(t *testing.T, kind Kind) *Frame {
	t.Helper()
	if kind == Rules {
		frame, _ := rulesFrame(t, 3)
		return frame
	}
	model := New()
	backend := proxyBackend{list: []controller.ProxyProvider{
		{Name: "proxy-0-中文", Type: "Proxy", VehicleType: "HTTP", ProxyCount: 8},
		{Name: "proxy-1-中文", Type: "Proxy", VehicleType: "Compatible", ProxyCount: 2},
	}}
	m := &Frame{Model: &model, Context: t.Context(), Access: AccessFor(backend, Proxies), Locale: i18n.New(i18n.English), Visible: true, Focus: "providers.search"}
	m.Open(kind)
	m.Update(m.Sync()())
	t.Cleanup(m.Stop)
	return m
}

func TestProviderPanelUsesTheSameViewForRuleAndProxyMetadata(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, kind := range []Kind{Rules, Proxies} {
			for _, size := range [][2]int{{160, 45}, {80, 24}, {40, 16}, {24, 13}, {20, 7}} {
				t.Run(fmt.Sprintf("%s/%s/%dx%d", language, kind, size[0], size[1]), func(t *testing.T) {
					m := providerFrame(t, kind)
					m.Locale = i18n.New(language)
					view, hits := renderPanel(m, size[0], size[1])
					assertCanvas(t, view, size[0], size[1])
					assertRegions(t, hits, size[0], size[1])
					findTarget(t, hits, "providers.back")
					if size[0] < 24 {
						return
					}
					if size[0] > 24 && !strings.Contains(ansi.Strip(view), m.title()) {
						t.Fatal("shared panel lost its kind-specific title")
					}
					row := m.snapshot.Providers[0]
					text := ansi.Strip(strings.Join(m.rowLines(row, 100), "\n"))
					if !strings.Contains(text, m.tr("providers.entries."+string(kind), row.Count)) {
						t.Fatalf("shared row lost kind-specific count: %s", text)
					}
					if kind == Proxies && (row.Behavior != "" || row.Format != "" || !strings.Contains(text, m.tr("providers.unknown_time"))) {
						t.Fatalf("proxy metadata gained invented rule fields or time: %s", text)
					}
					search := findTarget(t, hits, "providers.search")
					assertCount := func(want string) {
						t.Helper()
						lines := strings.Split(view, "\n")
						x, y := search.X+search.W+2, search.Y+1
						if size[0] == 24 {
							x, y = search.X, search.Y+search.H
						}
						if got := ansi.Strip(ansi.Cut(lines[y], x, x+ansi.StringWidth(want))); got != want {
							t.Fatalf("count at (%d, %d) = %q, want %q", x, y, got, want)
						}
					}
					total := len(m.snapshot.Providers)
					assertCount(fmt.Sprint(total))
					m.search.SetValue("missing-provider")
					view, hits = renderPanel(m, size[0], size[1])
					assertCount(fmt.Sprintf("0 / %d", total))
					if findTarget(t, hits, "providers.search") != search || m.search.Width() != search.InputWidth {
						t.Fatal("filtering changed search geometry or desynchronized the Bubbles input width")
					}
				})
			}
		}
	}
}

func TestProviderHintsFollowSearchFocusAndUpdateEligibility(t *testing.T) {
	for _, language := range []string{i18n.English, i18n.Chinese} {
		for _, kind := range []Kind{Proxies, Rules} {
			m := providerFrame(t, kind)
			m.Locale = i18n.New(language)
			renderPanel(m, 160, 45)
			row := m.snapshot.Providers[0]
			m.selected, m.Focus = row.Name, "provider.row."+row.Name
			if hint := m.ContextHelp(); !strings.Contains(hint, "u ") || strings.Contains(hint, "Enter") {
				t.Fatalf("provider row advertised the wrong activation: %s", hint)
			}
			m.Focus = "provider.update." + row.Name
			if !strings.Contains(m.ContextHelp(), m.tr("navigation.providers.activate", m.tr("providers.update"))) {
				t.Fatal("update button lost its Enter action")
			}
			cmd := m.Key(tea.KeyPressMsg{Code: 'u', Text: "u"})
			if cmd == nil || m.updates[row.Name].state != "updating" {
				t.Fatal("advertised provider update did not begin")
			}
			if hint := m.ContextHelp(); strings.Contains(hint, "u ") || strings.Contains(hint, "Enter") {
				t.Fatalf("running provider advertised a duplicate update: %s", hint)
			}
			m.Stop()
			m.active = true
			m.snapshot.Providers[0].updateable = false
			m.Focus = "provider.row." + row.Name
			if strings.Contains(m.ContextHelp(), "u ") {
				t.Fatal("read-only provider advertised an update")
			}
			m.focusSearch()
			if hint := m.ContextHelp(); strings.Contains(hint, "q ") || strings.Contains(hint, "u ") || !strings.Contains(hint, m.tr("navigation.providers.searching")) {
				t.Fatalf("provider search advertised keys owned by text input: %s", hint)
			}
			m.Key(tea.KeyPressMsg{Code: 'u', Text: "u"})
			if m.search.Value() != "u" {
				t.Fatal("provider search did not own the update key")
			}
			m.Key(tea.KeyPressMsg{Code: tea.KeyEscape})
			if m.editing || m.CloseRequested {
				t.Fatal("search Escape should end input without closing providers")
			}
		}
	}
}
