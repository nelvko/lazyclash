// Package tui presents shared application use cases in a terminal.
package tui

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/preferences"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/internal/providers"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/pages/logs"
	overview "github.com/nelvko/lazyclash/internal/tui/pages/overview"
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
	proxies "github.com/nelvko/lazyclash/internal/tui/pages/proxies"
	rulepage "github.com/nelvko/lazyclash/internal/tui/pages/rules"
	settingspage "github.com/nelvko/lazyclash/internal/tui/pages/settings"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type parentCanceledMsg struct{}

// Bubble Tea receives a Model value at each update boundary. Internal helpers
// use pointer receivers to avoid copying all the page and input states again.
type Model struct {
	locale                i18n.Localizer
	languageOverride      string
	savedLanguage         string
	startPage             string
	initialPreferencesErr error
	editorPreference      string
	theme                 string
	terminalLight         bool
	ctx                   context.Context
	backend               Backend
	websites              websiteStore
	snapshot              app.Snapshot
	snapshotReady         bool
	snapshotReadError     error
	inlineVersionCtx      context.Context
	inlineVersionCancel   context.CancelFunc
	snapshotStale         bool // A mutation finished without a new full observation.
	busy, quitting        bool
	ctrlQuit              ctrlCState
	id                    uint64
	cancel                context.CancelFunc
	opCtx                 context.Context
	job, message, failure string
	notification          notificationState
	messageTransient      bool
	messageInformational  bool
	page, focus, hover    string
	tooltip               tooltipState
	scroll, total         int
	logoFrame             int
	logoGeneration        uint64
	logoIntro             logoIntroState
	sidebarOpen           bool
	sidebar               sidebarState
	keyHints              keyHintsState
	pageViews             map[string]pageViewState
	form, name            string
	inputFocus            string // The single-field dialog owns focus while its page keeps the opener.
	overview              overview.Model
	websiteMenu           preferences.Website
	websiteEditor         websiteEditorState
	websiteList           *websiteListState
	tunFocus              string
	settings              settingspage.Model
	clientSetting         preferences.ClientSetting
	clientUpdate          clientUpdateState
	profilesUI            profilepage.Model
	profileDialogs        profileDialogs
	proxies               proxies.Model
	menu                  components.Menu
	input                 textinput.Model
	paths                 pathCompletion
	spinner               spinner.Model
	probeSpinner          spinner.Model
	width, height         int
	targets               []layout.Region
	screen                string
	colorProfile          colorprofile.Profile
	noColor               bool
	statusGeneration      uint64
	statusCancel          context.CancelFunc
	wizard                wizardState
	completedInstall      *wizardState
	runtime               runtimeState
	connections           connectionsState
	rules                 rulepage.Model
	providersOpen         bool
	providers             providers.Model
	logs                  logs.Model
	ports                 portsState
}

func New(ctx context.Context, backend Backend, websites websiteStore, languages ...string) Model {
	if ctx == nil {
		ctx = context.Background()
	}
	input := textinput.New()
	input.CharLimit = 8192
	components.StyleInput(&input, theme.InputBackground, false)
	spin := spinner.New()
	spin.Spinner = spinner.Dot
	opCtx, cancel := context.WithCancel(ctx)
	m := Model{ctx: ctx, backend: backend, websites: websites, busy: true, id: 1, cancel: cancel, opCtx: opCtx, job: "refresh", input: input, spinner: spin, width: 80, height: 24, wizard: newWizard(), proxies: proxies.New()}
	m.probeSpinner = spinner.New(spinner.WithSpinner(spinner.MiniDot))
	if len(languages) > 0 {
		m.languageOverride = languages[0]
	}
	// Read the small, atomically published preference file before rendering.
	// The first frame can show the selected page while the service snapshot loads.
	prefs, err := backend.ReadPreferences(ctx)
	if err != nil {
		m.initialPreferencesErr = err
		prefs = preferences.Values{}
	}
	m.snapshot.ClientSettings = prefs.Client
	m.overview.SetSites(prefs.Sites())
	m.startPage = cmp.Or(prefs.StartPage, preferences.StartPageOverview)
	m.page = m.startPage
	if m.page == preferences.StartPageOverview {
		m.focus = "core.install"
	}
	m.savedLanguage, _ = i18n.Normalize(prefs.Language)
	m.savedLanguage = cmp.Or(m.savedLanguage, i18n.Auto)
	m.locale = i18n.New(i18n.Resolve(m.languageOverride, m.savedLanguage, os.Getenv))
	m.theme = cmp.Or(prefs.Theme, preferences.ThemeDark)
	m.editorPreference = prefs.Editor
	m.keyHints.hidden = prefs.HideKeyHints
	m.wizard.cfg = prefs.Network.Normalized()
	m.wizard.draft = m.wizard.cfg
	m.profilesUI = profilepage.New(m.locale)
	m.profileDialogs.fields = newProfileCreateState()
	m.message = m.tr("model.loading")
	m.connections = newConnectionsState(m.locale)
	m.rules = rulepage.New(m.locale)
	m.providers = providers.New()
	m.logs = logs.New(m.locale)
	env := theme.ColorEnvironment(os.Environ())
	m.colorProfile = theme.Profile(env, colorprofile.Env(env))
	m.noColor = env.Getenv("NO_COLOR") != ""
	m.prepareNotification("refresh", "")
	m.syncNotification()
	m.layout()
	return m
}

func Run(ctx context.Context, backend Backend, websites websiteStore, languages ...string) error {
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	last, err := tea.NewProgram(New(runCtx, backend, websites, languages...),
		tea.WithEnvironment(theme.ColorEnvironment(os.Environ())), tea.WithoutSignalHandler()).Run()
	cancel()
	if m, ok := last.(Model); ok {
		m.proxies.WaitForTests()
		if m.profileDialogs.editor.tempDir != "" {
			fmt.Fprintln(os.Stderr, m.tr("profile_editor.recovery_file", layout.Clean(m.profileDialogs.editor.path)))
		}
	}
	return err
}

func (m Model) Init() tea.Cmd {
	ctx := m.ctx
	var background tea.Cmd
	if m.theme == preferences.ThemeAuto {
		background = tea.RequestBackgroundColor
	}
	return tea.Batch(m.snapshotCmd(m.id, m.opCtx, true), background, m.spinner.Tick, func() tea.Msg { <-ctx.Done(); return parentCanceledMsg{} })
}

// Bubble Tea 2.1.2 probes named terminals and Windows Terminal over SSH, but
// skips generic TERM values such as xterm-256color. Query the remote PTY once
// at startup so Bubble Tea can enable synchronized output on a positive reply.
func querySSHSynchronizedOutput(env tea.EnvMsg) tea.Cmd {
	if env.Getenv("SSH_TTY") == "" {
		return nil
	}
	termType := env.Getenv("TERM")
	if termType == "" || termType == "dumb" {
		return nil
	}
	if _, ok := env.LookupEnv("WT_SESSION"); ok {
		return nil
	}
	for _, name := range []string{"ghostty", "wezterm", "alacritty", "kitty", "rio"} {
		if strings.Contains(termType, name) {
			return nil
		}
	}
	return tea.Raw(ansi.RequestModeSynchronizedOutput)
}

func (m *Model) probeSpinnerVisible() bool {
	return m.page == "proxies" && !m.quitting && m.proxies.TestsRunning() || m.page == "overview" && !m.quitting &&
		m.snapshotReady && !m.snapshotStale && overview.ProxyAvailable(m.snapshot) && m.overview.ProbesPending()
}
