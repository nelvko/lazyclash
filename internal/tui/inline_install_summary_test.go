package tui

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

func TestInlineInstallSummaryReflowsWithCardWidth(t *testing.T) {
	for _, lang := range []struct{ locale, version, platform string }{
		{"zh-Hans", "安装版本", "目标平台"},
		{"en", "Version", "Target platform"},
	} {
		for _, width := range []int{42, 96, 160, 200} {
			t.Run(fmt.Sprintf("%s/%d", lang.locale, width), func(t *testing.T) {
				m := ready(&fakeBackend{})
				m.locale = i18n.New(lang.locale)
				m.width, m.height = 120, 32
				body, targets := m.inlineInstallBody(width)
				lines := strings.Split(ansi.Strip(body), "\n")
				position := func(value string) (int, int) {
					t.Helper()
					for y, line := range lines {
						if before, _, ok := strings.Cut(line, value); ok {
							return ansi.StringWidth(before), y
						}
					}
					t.Fatalf("missing %q in card:\n%s", value, ansi.Strip(body))
					return 0, 0
				}
				titleX, titleY := position(m.tr("dashboard.overview.service"))
				statusX, statusY := position(m.tr("dashboard.status.notInstalled"))
				if statusY != titleY || statusX <= titleX {
					t.Fatalf("title and status are not grouped:\n%s", ansi.Strip(body))
				}
				valueX, previousY := -1, titleY
				for _, field := range []struct{ label, value string }{
					{lang.version, "Mihomo " + m.wizard.updateCheck.LatestVersion},
					{lang.platform, runtime.GOOS + " / " + mihomo.RecommendedVariant()},
					{m.tr("dashboard.setup.manager"), m.installManagerLabel()},
					{m.tr("dashboard.setup.downloadMethod"), m.wizardSourceName(m.wizard.cfg)},
				} {
					lx, ly := position(field.label)
					vx, vy := position(field.value)
					if lx != titleX || vx <= lx || (valueX >= 0 && vx != valueX) || vy != ly || ly <= previousY {
						t.Fatalf("misaligned field %q:\n%s", field.label, ansi.Strip(body))
					}
					valueX, previousY = vx, ly
				}
				if len(targets) != 2 || targets[0].ID != "setup.more" || targets[1].ID != "setup.install" {
					t.Fatalf("unexpected ready-state actions: %+v", targets)
				}
				more, install := targets[0], targets[1]
				if more.Y <= previousY || install.Y < more.Y || (install.Y == more.Y && install.X < more.X+more.W) ||
					install.X+install.W > min(width-2, titleX+47) {
					t.Fatalf("actions outside the parameter grid or out of order:\n%s", ansi.Strip(body))
				}
			})
		}
	}
}

func TestInlineInstallSummaryFollowsSelectedSource(t *testing.T) {
	m := ready(&fakeBackend{})
	m.locale = i18n.New("zh-Hans")
	m.width, m.height = 120, 32
	m.wizard.specific = true
	m.wizard.version.SetValue("v1.18.0")
	body, _ := m.inlineInstallBody(80)
	if !strings.Contains(body, "v1.18.0") || strings.Contains(body, m.wizard.updateCheck.LatestVersion) {
		t.Fatalf("specific version missing or stale stable release shown:\n%s", ansi.Strip(body))
	}
	m.wizard.localMode = true
	path := "/tmp/" + strings.Repeat("目录/", 9) + "mihomo"
	m.wizard.local.SetValue(path)
	body, _ = m.inlineInstallBody(42)
	joined := strings.Join(strings.Fields(ansi.Strip(body)), "")
	for _, want := range []string{"绝对路径", path, "目标平台"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("local setup missing %q:\n%s", want, ansi.Strip(body))
		}
	}
	pathX := -1
	for line := range strings.SplitSeq(ansi.Strip(body), "\n") {
		if prefix, _, ok := strings.Cut(line, "/tmp/"); ok {
			pathX = ansi.StringWidth(prefix)
		} else if strings.Contains(line, "目标平台") {
			break
		} else if pathX >= 0 && strings.TrimSpace(line) != "" {
			indent := len(line) - len(strings.TrimLeft(line, " "))
			if indent != pathX {
				t.Fatalf("wrapped path starts at %d, want %d:\n%s", indent, pathX, ansi.Strip(body))
			}
		}
	}
	for _, stale := range []string{"v1.18.0", m.tr("dashboard.setup.downloadMethod")} {
		if strings.Contains(body, stale) {
			t.Fatalf("local setup still shows %q:\n%s", stale, ansi.Strip(body))
		}
	}
}

func TestInstallLookupNoticeSpacing(t *testing.T) {
	for _, width := range []int{40, 140} {
		for _, pending := range []bool{true, false} {
			m := ready(&fakeBackend{})
			m.locale = i18n.New("zh-Hans")
			m.width, m.height = width, 24
			message := m.tr("dashboard.setup.versionCheckFailed")
			if pending {
				m.busy, m.job = true, "check-update"
				message = m.tr("dashboard.setup.checking")
			} else {
				m.wizard.failedKind, m.wizard.err = "install-check", "unavailable"
			}
			body, _ := m.inlineInstallBody(width)
			lines := strings.Split(ansi.Strip(body), "\n")
			found := false
			for i, line := range lines {
				prefix, _, ok := strings.Cut(line, message)
				if !ok {
					continue
				}
				found = true
				if i < 1 || i+2 >= len(lines) || strings.TrimSpace(lines[i-1]) != "" || !strings.Contains(prefix, "▌") {
					t.Fatalf("width %d: lookup notice lacks spacing:\n%s", width, ansi.Strip(body))
				}
				if pending {
					if strings.TrimSpace(lines[i+1]) != "" {
						t.Fatalf("width %d: pending notice should occupy one line:\n%s", width, ansi.Strip(body))
					}
					break
				}
				buttonPrefix, _, ok := strings.Cut(lines[i+2], m.tr("dashboard.setup.changeRoute"))
				if strings.TrimSpace(lines[i+1]) != "▌" || !ok || ansi.StringWidth(prefix)+1 != ansi.StringWidth(buttonPrefix) {
					t.Fatalf("width %d: message and action are misaligned:\n%s", width, ansi.Strip(body))
				}
			}
			if !found {
				t.Fatalf("width %d: missing %q", width, message)
			}
		}
	}
}

func TestInstallManagerReflectsServiceScope(t *testing.T) {
	m := ready(&fakeBackend{})
	m.locale = i18n.New("zh-Hans")
	for _, tc := range []struct {
		supported             bool
		backend, scope, label string
	}{
		{true, "systemd", "system", "systemd（系统级）"},
		{true, "systemd", "user", "systemd（用户级）"},
		{true, "builtin", "system", "内置监护（系统级）"},
		{true, "builtin", "user", "内置监护（用户级）"},
		{false, "", "user", m.tr("dashboard.status.unavailable")},
	} {
		m.snapshot.Capabilities.Runtime.Supported = tc.supported
		m.snapshot.Capabilities.Backend = tc.backend
		m.snapshot.Capabilities.Scope = tc.scope
		if got := m.installManagerLabel(); got != tc.label {
			t.Fatalf("supported=%v scope=%s: got %q, want %q", tc.supported, tc.scope, got, tc.label)
		}
	}
}

func TestInstallJobFooterKeepsReturnAndRetryAtOppositeEdges(t *testing.T) {
	for _, width := range []int{40, 160} {
		m := ready(&fakeBackend{})
		m.locale = i18n.New("zh-Hans")
		m.width, m.height = width, 32
		m.wizard.step, m.wizard.err = stepResult, "下载中断"
		body, targets := m.inlineInstallBody(width)
		if len(targets) != 3 || targets[0].ID != "setup.done" || targets[1].ID != "setup.job-route" || targets[2].ID != "setup.retry" {
			t.Fatalf("%d columns: unexpected actions %+v", width, targets)
		}
		back, retry := targets[0], targets[2]
		if back.X != 2 || retry.X+retry.W != width-2 || retry.Y < back.Y {
			t.Fatalf("%d columns: misplaced footer %+v", width, targets)
		}
		lines := strings.Split(ansi.Strip(body), "\n")
		dividerRow, elapsedRow := -1, -1
		for i, line := range lines {
			if strings.TrimSpace(line) == strings.Repeat("─", width-4) {
				dividerRow = i
			}
			if strings.Contains(line, m.tr("dashboard.setup.elapsed", "0:00")) {
				elapsedRow = i
			}
		}
		if elapsedRow < 1 || elapsedRow > 2 || dividerRow <= elapsedRow || back.Y <= dividerRow {
			t.Fatalf("%d columns: misplaced header clock or footer:\n%s", width, ansi.Strip(body))
		}
		m.wizard.err = ""
		m.snapshot = onboardingDefaultSnapshot()
		m.wizard.result.InstalledVersion = m.snapshot.Version
		body, targets = m.inlineInstallBody(width)
		if len(targets) != 3 || targets[0].ID != "setup.done" || targets[1].ID != "setup.start" || targets[2].ID != "setup.import" {
			t.Fatalf("%d columns: unexpected result actions %+v", width, targets)
		}
		view, start, add := targets[0], targets[1], targets[2]
		if view.X != 2 || add.X+add.W != width-2 || start.Y < view.Y || start.Y == view.Y && start.X < view.X+view.W ||
			add.Y < start.Y || add.Y == start.Y && add.X < start.X+start.W {
			t.Fatalf("%d columns: misplaced result actions %+v", width, targets)
		}
		if !strings.Contains(ansi.Strip(body), "查看概览") || !strings.Contains(ansi.Strip(body), "启动内核") {
			t.Fatalf("%d columns: missing result actions:\n%s", width, ansi.Strip(body))
		}
	}
}
