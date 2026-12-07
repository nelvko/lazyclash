package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/tui/internal/profileview"
	"github.com/nelvko/lazyclash/internal/tui/layout"
	"github.com/nelvko/lazyclash/internal/tui/theme"
)

// The full address is read only when the user opens this form. The card list
// and its status snapshots carry only a display-safe origin.
type profileSettingsLoadedMsg struct {
	request uint64
	values  app.ProfileSettings
	err     error
}

func (m *Model) profileFieldsForm() bool {
	return m.form == "profile-create" || m.form == "profile-settings"
}

func (m *Model) openProfileSettings(id string) tea.Cmd {
	m.name = id
	m.openProfileFields("profile-settings", profileCreateName)
	m.message = m.tr("profile_settings.loading")
	ctx := m.newJob("profile.settings.load", m.profileNotification("settings.load", m.tr("dashboard.page.settings"), id))
	request, backend := m.id, m.backend
	return func() tea.Msg {
		values, err := backend.GetProfileSettings(ctx, id)
		return profileSettingsLoadedMsg{request, values, err}
	}
}

func (m *Model) acceptProfileSettings(msg profileSettingsLoadedMsg) tea.Cmd {
	if msg.request != m.id {
		return nil
	}
	m.cancel()
	m.busy, m.job, m.message = false, "", ""
	if m.quitting {
		return tea.Quit
	}
	if m.form != "profile-settings" {
		return nil
	}
	if msg.err != nil {
		m.closeProfileCreate()
		m.notification.operation.Dialog = false
		m.failure = m.localizeError(msg.err)
		return nil
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	m.profileDialogs.fields.settings = &msg.values
	m.profileDialogs.fields.name.SetValue(msg.values.Name)
	m.profileDialogs.fields.description.SetValue(msg.values.Description)
	m.profileDialogs.fields.source.SetValue(msg.values.Address)
	m.profileDialogs.fields.userAgent.SetValue(msg.values.UserAgent)
	return textinput.Blink
}

func (m *Model) profileSettingsDirty() bool {
	record := m.profileDialogs.fields.settings
	return record != nil && (m.profileDialogs.fields.name.Value() != record.Name ||
		m.profileDialogs.fields.description.Value() != record.Description ||
		m.profileDialogs.fields.source.Value() != record.Address ||
		m.profileDialogs.fields.effectiveUserAgent() != record.UserAgent)
}

func (m *Model) profileSourceReadOnly(field int) bool {
	return m.form == "profile-settings" && (field == profileCreateSource || field == profileCreateUserAgent) && m.profilesNeedCore()
}

func (m *Model) saveProfileSettings() tea.Cmd {
	if m.profileDialogs.fields.settings == nil {
		return nil
	}
	if !m.profileSettingsDirty() {
		m.closeProfileCreate()
		return nil
	}
	values := *m.profileDialogs.fields.settings
	values.Name = m.profileDialogs.fields.name.Value()
	values.Description = m.profileDialogs.fields.description.Value()
	values.UserAgent = m.profileDialogs.fields.effectiveUserAgent()
	address := strings.TrimSpace(m.profileDialogs.fields.source.Value())
	if m.profilesNeedCore() && (address != values.Address || values.UserAgent != m.profileDialogs.fields.settings.UserAgent) {
		m.failure = m.tr("profiles.install_required")
		return nil
	}
	if address != values.Address {
		normalized, err := resolveLocalPath(address)
		if err == nil {
			err = validateProfileSource(normalized)
		}
		if err != nil {
			m.failure = m.localizeError(err)
			return nil
		}
		address = normalized
	}
	values.Address = address
	m.profileDialogs.fields.submitting = true
	label := m.tr("profile_settings.saving")
	return m.begin(label, m.tr("profile_settings.saved"), func(ctx context.Context) error {
		return m.backend.SaveProfileSettings(ctx, values)
	}, m.profileNotification("settings.save", m.tr("profile_settings.save"), values.ID))
}

func (m *Model) focusProfileByID(id string) {
	if i := slices.Index(profileview.IDs(m.snapshot.Profiles), id); i >= 0 {
		m.focusProfileControl(fmt.Sprintf("profile.%d", i))
		m.rememberPageView()
	} else {
		m.enterContent()
	}
}

func (m *Model) deactivateProfileFromSettings() tea.Cmd {
	id := m.name
	if m.profileDialogs.fields.settings == nil || m.profileSettingsDirty() {
		m.failure = m.tr("profile_settings.save_first")
		return nil
	}
	if !m.canUseDefaultFrom(id) {
		return nil
	}
	m.closeProfileCreate()
	return m.begin(m.tr("profiles.deactivating"), m.tr("feedback.deactivated", m.profileFeedbackName(id)), func(ctx context.Context) error {
		return m.backend.DeactivateProfile(ctx, id)
	}, m.profileNotification("deactivate", m.tr("profile_settings.deactivate"), id))
}

func (m *Model) profileSettingsMetadata(info app.ProfileInfo, width int) layout.Block {
	type metadataField struct{ label, value string }
	var fields []metadataField
	add := func(label, value string) {
		fields = append(fields, metadataField{m.tr(label), value})
	}
	if !info.UpdatedAt.IsZero() {
		add("profiles.updated_date", info.UpdatedAt.Local().Format(time.DateTime))
	}
	quota, expiresAt := profileview.Quota(info)
	if quota != "" {
		add("profiles.used", quota)
	}
	if expiresAt > 0 {
		add("profiles.expires", time.Unix(expiresAt, 0).Format(time.DateOnly))
	}
	var block layout.Block
	if len(fields) == 0 {
		return block
	}

	const gutter = 2
	var labelWidth, valueWidth, columnsWidth int
	for _, field := range fields {
		labelWidth = max(labelWidth, ansi.StringWidth(field.label))
		valueWidth = max(valueWidth, ansi.StringWidth(field.value))
		columnsWidth += max(ansi.StringWidth(field.label), ansi.StringWidth(field.value))
	}
	if spare := width - columnsWidth - gutter*(len(fields)-1); spare >= 0 {
		gap := strings.Repeat(" ", gutter+spare/len(fields))
		var labels, values []string
		for _, field := range fields {
			column := max(ansi.StringWidth(field.label), ansi.StringWidth(field.value))
			labels = append(labels, layout.Pad(field.label, column))
			values = append(values, layout.Pad(field.value, column))
		}
		block.Lines = []string{
			theme.Render(strings.Join(labels, gap), theme.Muted, modalBackground, false),
			theme.Render(strings.Join(values, gap), theme.Foreground, modalBackground, false),
		}
		return block
	}
	for _, field := range fields {
		label := theme.Render(field.label, theme.Muted, modalBackground, false)
		if labelWidth+gutter+valueWidth <= width {
			block.Lines = append(block.Lines, layout.Pad(label, labelWidth+gutter)+theme.Render(field.value, theme.Foreground, modalBackground, false))
			continue
		}
		block.Lines = append(block.Lines, label)
		for _, line := range strings.Split(layout.Wrap(field.value, width), "\n") {
			block.Lines = append(block.Lines, theme.Render(line, theme.Foreground, modalBackground, false))
		}
	}
	return block
}
