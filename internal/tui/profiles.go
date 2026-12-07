package tui

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/i18n"
	"github.com/nelvko/lazyclash/internal/tui/components"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

type profilesState struct {
	editor            profileEditorState
	fields            profileCreateState
	runtimeConfig     runtimeConfigViewer
	url               textinput.Model
	drag              profileDragState
	urlError          string
	urlErrorValue     string
	pasteDeadline     time.Time
	expiryAt          int64
	cancelExpiry      context.CancelFunc
	pasteUnavailable  bool
	editing           bool
	importing         bool
	menuProfile       string
	deleteFocus       string
	deleteCurrent     bool
	deleteReplacement string
}

const profilePasteTimeout = 15 * time.Second

func (m *Model) profilesNeedCore() bool {
	return m.snapshotReady && !m.snapshotStale && !m.snapshot.Installed
}

func (m *Model) profileInstallFocus() string {
	if m.installPlatformUnavailable() {
		return "content"
	}
	return "profiles.install"
}

func profileDownloadControl(id string) bool {
	switch id {
	case "profiles.url", "profiles.url.clear", "profiles.url.paste", "profiles.add", "profiles.create", "profiles.update-all":
		return true
	}
	return strings.HasPrefix(id, "profiles.validate.") || strings.HasPrefix(id, "profiles.refresh.") || strings.HasPrefix(id, "profiles.update.")
}

type profilePasteTimeoutMsg struct{ deadline time.Time }

type profileExpiredMsg struct{}

// Wake the idle overview or subscription grid when a displayed subscription expires.
func (m *Model) syncProfileExpiry(msg tea.Msg, previousPage string) tea.Cmd {
	if m.page == previousPage && !m.quitting {
		switch msg.(type) {
		case resultMsg, coreStatusMsg, profileExpiredMsg:
		default:
			return nil
		}
	}
	var next int64
	if !m.quitting && (m.page == "profiles" || m.page == "overview") {
		now := time.Now().Unix()
		for _, info := range m.snapshot.ProfileDetails {
			if m.page == "overview" && info.ID != m.snapshot.Applied {
				continue
			}
			q := info.Quota
			if q != nil && q.ExpiresAt > now && (next == 0 || q.ExpiresAt < next) {
				next = q.ExpiresAt
			}
		}
	}
	if next == m.profilesUI.expiryAt {
		return nil
	}
	if m.profilesUI.cancelExpiry != nil {
		m.profilesUI.cancelExpiry()
		m.profilesUI.cancelExpiry = nil
	}
	m.profilesUI.expiryAt = next
	if next == 0 {
		return nil
	}
	ctx, cancel := context.WithDeadline(m.ctx, time.Unix(next, 0))
	m.profilesUI.cancelExpiry = cancel
	return func() tea.Msg {
		<-ctx.Done()
		if ctx.Err() == context.DeadlineExceeded {
			return profileExpiredMsg{}
		}
		return nil
	}
}

func newProfilesState(locales ...i18n.Localizer) profilesState {
	var locale i18n.Localizer
	if len(locales) > 0 {
		locale = locales[0]
	}
	input := components.NewSearchInput(locale.T("profiles.url_placeholder"), 8192, theme.InputBackground)
	return profilesState{url: input, fields: newProfileCreateState()}
}

func (m *Model) profileURLKey(k tea.KeyPressMsg) (bool, tea.Cmd) {
	if m.page != "profiles" || m.focus != "profiles.url" || m.form != "" || m.sidebarOpen || m.busy || m.quitting {
		return false, nil
	}
	m.profilesUI.editing = true
	m.profilesUI.url.Focus()
	switch k.String() {
	case "tab", "shift+tab":
		m.profilesUI.editing = false
		m.profilesUI.url.Blur()
		return false, nil
	case "esc":
		m.profilesUI.editing = false
		m.profilesUI.url.Blur()
		m.focus = "profiles.add"
		return true, nil
	case "enter":
		return true, m.beginProfileURLImport()
	}
	m.profilesUI.pasteDeadline = time.Time{}
	m.profilesUI.pasteUnavailable = false
	var cmd tea.Cmd
	m.profilesUI.url, cmd = m.profilesUI.url.Update(k)
	m.reconcileProfileValidation()
	return true, cmd
}

func (m *Model) requestProfilePaste() tea.Cmd {
	m.focus, m.profilesUI.editing = "profiles.url", true
	focus := m.profilesUI.url.Focus()
	if !m.profilesUI.pasteDeadline.IsZero() {
		return focus
	}
	m.profilesUI.pasteUnavailable = false
	deadline := time.Now().Add(profilePasteTimeout)
	m.profilesUI.pasteDeadline = deadline
	return tea.Batch(focus, tea.ReadClipboard, tea.Tick(profilePasteTimeout, func(time.Time) tea.Msg {
		return profilePasteTimeoutMsg{deadline: deadline}
	}))
}

func (m *Model) finishProfilePaste(content string) tea.Cmd {
	if m.profilesUI.pasteDeadline.IsZero() {
		return nil
	}
	m.profilesUI.pasteDeadline = time.Time{}
	if _, id, active := m.activeInputField(); !active || id != "profiles.url" {
		return nil
	}
	if strings.TrimSpace(content) == "" {
		m.profilesUI.pasteUnavailable = true
		return nil
	}
	return m.pasteProfileURL(tea.PasteMsg{Content: content})
}

func (m *Model) pasteProfileURL(paste tea.PasteMsg) tea.Cmd {
	m.profilesUI.pasteDeadline = time.Time{}
	m.profilesUI.pasteUnavailable = false
	m.profilesUI.editing = true
	m.profilesUI.url.Focus()
	var cmd tea.Cmd
	m.profilesUI.url, cmd = m.profilesUI.url.Update(paste)
	return cmd
}

func (p *profilesState) importSource() string {
	return strings.TrimSpace(p.url.Value())
}

func (m *Model) beginProfileURLImport() tea.Cmd {
	if m.profilesNeedCore() {
		m.focus = m.profileInstallFocus()
		return nil
	}
	m.profilesUI.pasteDeadline = time.Time{}
	m.profilesUI.pasteUnavailable = false
	source := m.profilesUI.importSource()
	if source == "" {
		return nil
	}
	if err := validateProfileSource(source); err != nil {
		m.profilesUI.urlError, m.profilesUI.urlErrorValue = m.localizeError(err), m.profilesUI.url.Value()
		m.focus, m.profilesUI.editing = "profiles.url", true
		return m.profilesUI.url.Focus()
	}
	m.clearProfileValidation()
	m.profilesUI.editing = false
	m.profilesUI.url.Blur()
	m.profilesUI.importing = true
	m.focus = "profiles.add"
	return m.beginProfileImport(app.ProfileDraft{Address: source}, "profile.add")
}

func validateProfileSource(source string) error {
	if filepath.IsAbs(source) {
		return nil
	}
	if !strings.HasPrefix(source, "https://") && !strings.HasPrefix(source, "http://") {
		return diagnostic.New("diagnostic.source.address", "subscription source must be an HTTP(S) URL or absolute file path")
	}
	u, err := url.ParseRequestURI(source)
	if err != nil || u.Hostname() == "" {
		return diagnostic.New("diagnostic.source.invalidURL", "invalid subscription URL")
	}
	return nil
}

func (m *Model) clearProfileValidation() {
	m.profilesUI.urlError, m.profilesUI.urlErrorValue = "", ""
}

func (m *Model) reconcileProfileValidation() {
	if m.page != "profiles" || m.profilesUI.url.Value() != m.profilesUI.urlErrorValue {
		m.clearProfileValidation()
	}
}

func (m *Model) focusProfileControl(id string) {
	m.focus = id
	_, hits := m.pageBody(dashboardBodyWidth(dashboardOptions{Width: m.width, Height: m.height, Page: m.page}))
	for _, hit := range hits {
		if hit.ID == id {
			m.revealBodyTarget(hit)
			break
		}
	}
}

// Detail actions follow a profile's identity when another interface changes the
// library order. A stale numeric focus must never apply a different profile.
func (m *Model) reconcileProfiles() {
	m.reconcileProfileValidation()
	if m.page == "profiles" && m.form == "" {
		if m.focus == profileCancelImportID && !m.importingProfile() {
			m.focus = "profiles.url.paste"
		}
		if m.profilesNeedCore() && profileDownloadControl(m.focus) {
			m.focus, m.profilesUI.editing = m.profileInstallFocus(), false
			m.profilesUI.url.Blur()
		} else if !m.profilesNeedCore() && m.focus == "profiles.install" {
			m.enterContent()
		}
	}
	if m.profileSourceReadOnly(m.profilesUI.fields.field) {
		m.profileCreateSetField(profileCreateName)
	}
	if m.profilesUI.importSource() == "" {
		if m.page == "profiles" && m.focus == "profiles.add" && !m.importingProfile() {
			m.focus = "profiles.create"
		}
	}
	if !m.profilesUI.pasteDeadline.IsZero() {
		if _, id, active := m.activeInputField(); !active || id != "profiles.url" {
			m.profilesUI.pasteDeadline = time.Time{}
		}
	}
	if m.page != "profiles" {
		m.profilesUI.pasteUnavailable = false
	}
	if m.form == "profile-settings" && !slices.Contains(m.profiles(), m.name) {
		m.closeProfileCreate()
	}
}

func profileActionIndex(id, prefix string, size int) (int, bool) {
	if !strings.HasPrefix(id, prefix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(id, prefix))
	return n, err == nil && n >= 0 && n < size
}

// Mouse clicks switch installed configurations. Enter opens settings.
func (m *Model) profileCardClick(id string) (bool, tea.Cmd) {
	index, card := profileActionIndex(id, "profile.", len(m.profiles()))
	if m.page != "profiles" || !card {
		return false, nil
	}
	if m.busy || m.quitting {
		return true, nil
	}
	if !m.snapshot.Installed {
		return m.profileAction(id)
	}
	m.profilesUI.editing = false
	m.profilesUI.url.Blur()
	name := m.profiles()[index]
	if name == m.snapshot.Applied {
		return true, nil
	}
	return m.profileAction(fmt.Sprintf("profiles.apply.%d", index))
}

// profileAction routes interface actions into shared app use cases. It does
// not recreate schema or active-profile validation.
func (m *Model) profileAction(id string) (bool, tea.Cmd) {
	if id == "page.refresh" {
		if m.page == "profiles" && !m.busy && !m.quitting {
			return true, m.refresh()
		}
		return true, nil
	}
	index, card := profileActionIndex(id, "profile.", len(m.profiles()))
	if !card && !strings.HasPrefix(id, "profiles.") && !strings.HasPrefix(id, "profile.delete.") {
		return false, nil
	}
	if id == "profiles.install" {
		if m.page == "profiles" && m.profilesNeedCore() && !m.quitting {
			m.navigate("overview")
		}
		return true, nil
	}
	if id == profileCancelImportID {
		if m.importingProfile() && !m.quitting {
			m.cancelTask(false)
		}
		return true, nil
	}
	if m.busy || m.quitting {
		return true, nil
	}
	if m.profilesNeedCore() && profileDownloadControl(id) {
		m.focus = m.profileInstallFocus()
		return true, nil
	}
	if index, ok := profileActionIndex(id, "profiles.menu.", len(m.profiles())); ok {
		m.openProfileMenuForCard(index)
		return true, nil
	}
	if id == "profiles.url" {
		m.focus, m.profilesUI.editing = id, true
		return true, m.profilesUI.url.Focus()
	}
	if id == "profiles.url.paste" && m.page == "profiles" {
		return true, m.requestProfilePaste()
	}
	if id == "profiles.add" {
		return true, m.beginProfileURLImport()
	}
	m.profilesUI.editing = false
	m.profilesUI.url.Blur()
	if card {
		return true, m.openProfileSettings(m.profiles()[index])
	}
	switch id {
	case "profiles.create":
		return true, m.openProfileCreate()
	case "profiles.runtime":
		if m.page == "profiles" && m.snapshot.ConfigReady {
			return true, m.openRuntimeConfig()
		}
		return true, nil
	case "profiles.update-all":
		if len(m.profiles()) == 0 {
			return true, nil
		}
		label := m.tr("profiles.updating_all")
		backend, locale := m.backend, m.locale
		return true, m.beginAction(label, func(ctx context.Context) resultMsg {
			summary, err := backend.RefreshAllProfiles(ctx)
			result := resultMsg{err: err, standaloneFailure: summary.Failed > 0}
			switch {
			case summary.Failed > 0 && summary.Updated == 0:
				result.success = locale.T("feedback.refresh_all_failed", summary.Failed)
			case summary.Failed > 0:
				result.success = locale.T("feedback.refresh_partial", summary.Updated, summary.Failed)
			case err == nil || summary.Updated > 0:
				result.success = locale.T("feedback.refreshed_all", summary.Updated)
			}
			return result
		}, notificationOperation{Key: "profile.refresh-all", Context: m.tr("header.updateAll")})

	}
	profiles := m.profiles()
	for _, action := range []struct{ prefix, operation string }{
		{"profiles.validate.", "validate"}, {"profiles.apply.", "apply"}, {"profiles.refresh.", "refresh"}, {"profiles.update.", "refresh"},
		{"profiles.delete.", "delete"}, {"profile.delete.", "delete"},
	} {
		i, ok := profileActionIndex(id, action.prefix, len(profiles))
		if !ok {
			continue
		}
		name := profiles[i]
		switch action.operation {
		case "validate":
			return true, m.beginProfileValidation(name)
		case "apply":
			return true, m.applyProfile(name)
		case "refresh":
			return true, m.begin(m.tr("profiles.updating"), m.tr("feedback.refreshed", m.profileFeedbackName(name)), func(ctx context.Context) error { return m.backend.Refresh(ctx, name) },
				m.profileNotification("refresh", m.tr("profiles.update"), name))
		case "delete":
			m.openProfileDelete(name)
			return true, nil
		}
	}
	return true, nil
}

func (m *Model) canUseDefaultFrom(name string) bool {
	return m.snapshotReady && m.snapshot.Installed && name != "" && name != "default" && name == m.snapshot.Applied
}

func (m *Model) applyProfile(name string) tea.Cmd {
	label := m.tr("profiles.applying")
	return m.begin(label, m.tr("feedback.selected", m.profileFeedbackName(name)), func(ctx context.Context) error { return m.backend.Apply(ctx, name) },
		m.profileNotification("apply", m.tr("profiles.use"), name))
}

func (m *Model) profileNotification(operation, label, name string) notificationOperation {
	return notificationOperation{
		Key:     notificationKey("profile."+operation, name),
		Context: label + " · " + m.profileFeedbackName(name),
	}
}

func (m *Model) closeProfileForm() {
	m.form, m.name = "", ""
	m.profilesUI.deleteFocus, m.profilesUI.deleteReplacement, m.profilesUI.deleteCurrent = "", "", false
	m.input.Reset()
	m.input.Blur()
}

func (m *Model) profileDeleteSetFocus(id string) tea.Cmd {
	m.profilesUI.deleteFocus = id
	m.input.Blur()
	return nil
}

func (m *Model) renderProfileForm(base string) (string, []layout.Region) {
	if m.form == "runtime-config" {
		return m.renderRuntimeConfig(base)
	}
	if m.form == "editor-preference" {
		return m.renderEditorPreference(base)
	}
	if m.form == "profile-document" {
		return m.renderProfileEditor(base)
	}
	if m.profileFieldsForm() {
		return m.renderProfileFieldsForm(base)
	}
	if m.form == "profile-delete" {
		return m.renderProfileDeleteForm(base)
	}
	boxW, boxH := min(inputImportMaxWidth+2*modalPaddingX, m.width), min(18, m.modalHeight())
	if boxW < 24 || boxH < 6 {
		return m.renderModalNotice(m.resizeDialogMessage())
	}
	title, label, hint := m.tr("profiles.add_subscription"), m.tr("profiles.source_label"), m.tr("profiles.source_hint")
	inner := boxW - 2*modalPaddingX
	surface := m.newModalSurface(boxW, boxH)
	put := func(row int, value string) { surface.put(modalPaddingX, row, layout.Crop(value, inner)) }
	put(1, theme.Render(layout.Crop(title, inner), theme.Foreground, modalBackground, false))
	inputRow := 2
	if boxH >= 11 {
		put(2, theme.Render(layout.Crop(hint, inner), theme.Muted, modalBackground, false))
		put(3, theme.Render(layout.Crop(label, inner), theme.Muted, modalBackground, false))
		inputRow = 5
	} else if boxH >= 9 {
		put(2, theme.Render(layout.Crop(label, inner), theme.Muted, modalBackground, false))
		inputRow = 3
	}
	footer := m.singleInputFooter(inner)
	footerY := boxH - len(footer.Lines) - 1
	field := m.formInputField(inner, footerY-inputRow < 4, m.hover)
	hits := surface.putBlock(modalPaddingX, inputRow, field)
	bodyEnd := inputRow + len(field.Lines)
	lastRow := footerY - 1
	if lastRow > bodyEnd {
		surface.divider(lastRow)
		lastRow--
	}
	if m.failure != "" && lastRow >= bodyEnd {
		put(lastRow, theme.Render(layout.Crop(m.failure, inner), theme.Error, modalBackground, false))
		lastRow--
	}
	if m.input.Focused() {
		for i, line := range m.paths.view(inner, lastRow-bodyEnd+1, m.locale) {
			put(bodyEnd+i, line)
		}
	}
	hits = append(hits, surface.putBlock(modalPaddingX, footerY, footer)...)
	return surface.render(base), hits
}

func (m *Model) formInputField(width int, compact bool, hover string) layout.Block {
	m.input = components.PrepareInput(m.input, components.InputFieldTextWidth(width, 0, true), modalBackground, m.failure != "")
	return components.InputField(m.input, components.InputFieldOptions{
		ID: formInputID, ClearID: formClearID, Width: width, Surface: modalBackground, Compact: compact,
		ClearHovered: hover == formClearID, ClearFocused: m.inputFocus == formClearID,
		Focused: m.input.Focused(), Hovered: hover == "import-input", Invalid: m.failure != "", Disabled: m.busy || m.quitting,
	})
}

func (m *Model) profiles() []string {
	var p []string
	seen := map[string]bool{"default": true}
	for _, n := range m.snapshot.Profiles {
		if !seen[n] {
			p = append(p, n)
			seen[n] = true
		}
	}
	return p
}

func (m *Model) openForm() tea.Cmd {
	if m.profilesNeedCore() {
		m.navigate("profiles")
		m.focus = m.profileInstallFocus()
		return nil
	}
	m.form = "source"
	m.name = ""
	m.input.Reset()
	m.paths.reset()
	m.input.EchoMode = textinput.EchoNormal
	m.input.Placeholder = m.tr("model.source_placeholder")
	return m.focusFormInput(formInputID)
}
