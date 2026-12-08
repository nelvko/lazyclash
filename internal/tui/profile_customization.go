package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

const customizationForm = "profile-customization"

const (
	customList = "customization.list"
	customText = "customization.text"
	customBack = "customization.back"
	customMore = "customization.more"
	customAdd  = "customization.add"
	customSave = "customization.save"
)

type customizationBackend interface {
	GetProfileCustomization(context.Context, string) (app.ProfileCustomization, error)
	PreviewProfileCustomization(context.Context, app.ProfileCustomization) (app.ProfileCustomization, error)
	SaveProfileCustomization(context.Context, app.ProfileCustomization) (app.ProfileCustomization, error)
	SetProfileOverrideEnabled(context.Context, string, bool) error
}

type customizationPage struct {
	name          string
	selected, top int
	focus         string
}

type customizationEditor struct {
	draft         app.ProfileCustomization
	dirty         bool
	id, origin    string
	page          customizationPage
	history       []customizationPage
	group         mihomo.OutboundRow
	rule          mihomo.RuleRow
	outbound      mihomo.OutboundRow
	change        int
	text          textarea.Model
	operation     string
	confirmation  string
	viewerTitle   string
	returnFromDoc bool
}

type customizationResult struct {
	id          uint64
	operation   string
	draft       app.ProfileCustomization
	err         error
	snapshot    app.Snapshot
	hasSnapshot bool
}

func (m *Model) openProfileCustomization(id, origin string) tea.Cmd {
	backend, ok := m.backend.(customizationBackend)
	if !ok {
		return nil
	}
	m.profilesUI.Blur()
	m.form, m.name = customizationForm, id
	m.profileDialogs.customization = customizationEditor{
		id: id, origin: origin, page: customizationPage{name: "hub", focus: customList},
	}
	return m.runCustomizationJob("load", func(ctx context.Context) (app.ProfileCustomization, error) {
		return backend.GetProfileCustomization(ctx, id)
	})
}

func (m *Model) runCustomizationJob(operation string, work func(context.Context) (app.ProfileCustomization, error)) tea.Cmd {
	ctx := m.newJob("profile.customization."+operation, m.profileNotification("customization."+operation, m.tr("customization.title"), m.profileDialogs.customization.id))
	id, backend := m.id, m.backend
	m.message = m.tr("customization.working")
	return tea.Batch(func() tea.Msg {
		draft, err := work(ctx)
		result := customizationResult{id: id, operation: operation, draft: draft, err: err}
		if err == nil && (operation == "save" || operation == "override") {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 8*time.Second)
			defer cancel()
			snapshot, err := backend.Snapshot(ctx)
			result.snapshot, result.hasSnapshot = snapshot, err == nil
		}
		return result
	}, m.spinner.Tick)
}

func (m *Model) acceptCustomization(msg customizationResult) tea.Cmd {
	if m.form != customizationForm || !m.finishJob(msg.id) {
		return nil
	}
	if m.quitting {
		return tea.Quit
	}
	m.message = ""
	c := &m.profileDialogs.customization
	if msg.err != nil {
		if !errors.Is(msg.err, context.Canceled) {
			m.failure = m.localizeError(msg.err)
		}
		return nil
	}
	if msg.hasSnapshot {
		m.adoptSnapshot(msg.snapshot)
	}
	c.draft = msg.draft
	if msg.operation == "preview" {
		c.page.focus = customList
	}
	if msg.operation == "save" {
		c.dirty = false
		m.message = m.tr("customization.saved")
		m.messageInformational = true
	} else if msg.operation == "override" {
		m.message = m.tr("customization.saved")
		m.messageInformational = true
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	return nil
}

func (m *Model) updateCustomizationEdits(edits mihomo.ConfigEdits) tea.Cmd {
	c := &m.profileDialogs.customization
	draft := c.draft
	draft.Edits = edits
	c.dirty = true
	// Keep the last authoritative view until this candidate finishes building.
	c.draft.Edits = edits
	if c.page.name == "input" || c.page.name == "actions" {
		c.backToList()
	}
	backend := m.backend.(customizationBackend)
	return m.runCustomizationJob("preview", func(ctx context.Context) (app.ProfileCustomization, error) {
		return backend.PreviewProfileCustomization(ctx, draft)
	})
}

func (m *Model) saveCustomization() tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.dirty || c.draft.Token == "" || m.busy || m.quitting {
		return nil
	}
	backend, draft := m.backend.(customizationBackend), c.draft
	return m.runCustomizationJob("save", func(ctx context.Context) (app.ProfileCustomization, error) {
		return backend.SaveProfileCustomization(ctx, draft)
	})
}

func (c *customizationEditor) open(name string) {
	c.history = append(slices.Clone(c.history), c.page)
	c.page = customizationPage{name: name, focus: customList}
}

func (c *customizationEditor) back() {
	if len(c.history) == 0 {
		return
	}
	c.page = c.history[len(c.history)-1]
	c.history = c.history[:len(c.history)-1]
}

func (c *customizationEditor) backToList() {
	for c.page.name == "input" || c.page.name == "actions" || c.page.name == "rule-placement" || c.page.name == "choose-member" {
		c.back()
	}
	c.text = textarea.Model{}
	c.operation = ""
}

func (c *customizationEditor) category() string {
	for i := len(c.history) - 1; i >= 0; i-- {
		switch c.history[i].name {
		case "rules", "proxies", "groups":
			return c.history[i].name
		}
	}
	return c.page.name
}

func (m *Model) closeCustomization() {
	c := m.profileDialogs.customization
	m.profileDialogs.customization = customizationEditor{}
	m.form, m.name, m.failure, m.message = "", "", "", ""
	if c.origin == "profiles.customize" {
		m.focus = c.origin
	} else {
		m.focusProfileByID(c.id)
	}
}

func (m *Model) customizationBack() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy {
		if m.job == "profile.customization.preview" {
			return nil
		}
		m.cancelTask(false)
		return nil
	}
	if c.page.name == "input" {
		c.text = textarea.Model{}
		c.operation = ""
	}
	if len(c.history) != 0 {
		c.back()
		m.failure = ""
		return nil
	}
	if c.dirty {
		c.confirmation = "discard"
		c.open("confirm")
		c.page.focus = customBack
		return nil
	}
	m.closeCustomization()
	return nil
}

func (m *Model) customizationOverrideID() string {
	c := &m.profileDialogs.customization
	if c.page.name == "global" || c.page.name == "confirm" && len(c.history) > 0 && c.history[len(c.history)-1].name == "global" {
		return ""
	}
	return c.id
}

func (m *Model) changeCustomizationOverride(remove bool) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	id, profileID := m.customizationOverrideID(), c.id
	backend, documents := m.backend.(customizationBackend), m.backend
	enabled := c.draft.ProfileOverrideEnabled
	if id == "" {
		enabled = c.draft.GlobalOverrideEnabled
	}
	if remove {
		c.back()
	}
	return m.runCustomizationJob("override", func(ctx context.Context) (app.ProfileCustomization, error) {
		var err error
		if remove {
			var doc app.ProfileDocument
			doc, err = documents.GetProfileDocument(ctx, id, app.ProfileOverrides)
			if err == nil {
				err = documents.SaveProfileDocument(ctx, doc, nil)
			}
		} else {
			err = backend.SetProfileOverrideEnabled(ctx, id, !enabled)
		}
		if err != nil {
			return app.ProfileCustomization{}, err
		}
		return backend.GetProfileCustomization(context.WithoutCancel(ctx), profileID)
	})
}

func (m *Model) editCustomizationOverride() tea.Cmd {
	c := &m.profileDialogs.customization
	if c.dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	c.returnFromDoc = true
	return m.openProfileEditor(m.customizationOverrideID(), app.ProfileOverrides)
}

func (m *Model) openCustomizationPreview(title string, source []byte) tea.Cmd {
	c := &m.profileDialogs.customization
	c.viewerTitle = m.tr("customization." + title)
	m.form = "runtime-config"
	m.message = m.tr("profiles.runtime_loading")
	m.profileDialogs.runtimeConfig = runtimeConfigViewer{view: viewport.New()}
	m.profileDialogs.runtimeConfig.view.SetContent(m.message)
	ctx := m.newJob("profile.customization.document")
	request, sourceConfig, effective := m.id, c.draft.Source, c.draft.Effective
	empty := m.tr("customization.no_diff")
	return func() tea.Msg {
		content := string(source)
		if title == "diff" {
			content = customizationDiff(sourceConfig, effective, empty)
		}
		if err := ctx.Err(); err != nil {
			return runtimeConfigLoadedMsg{request: request, err: err}
		}
		view := newRuntimeConfigViewer(strings.TrimSuffix(cleanMultiline(content), "\n"))
		if title == "diff" {
			view.styled = styleCustomizationDiff(view.lines)
		}
		return runtimeConfigLoadedMsg{request, view, ctx.Err()}
	}
}

func (m *Model) customizationBackFromPreview() bool {
	c := &m.profileDialogs.customization
	if c.viewerTitle == "" {
		return false
	}
	c.viewerTitle = ""
	m.form = customizationForm
	return true
}

func (m *Model) customizationBackFromDocument() bool {
	c := &m.profileDialogs.customization
	if !c.returnFromDoc {
		return false
	}
	c.returnFromDoc = false
	m.form, m.name = customizationForm, c.id
	return true
}

func (m *Model) reloadCustomization() tea.Cmd {
	c := &m.profileDialogs.customization
	id, backend := c.id, m.backend.(customizationBackend)
	return m.runCustomizationJob("load", func(ctx context.Context) (app.ProfileCustomization, error) {
		return backend.GetProfileCustomization(ctx, id)
	})
}

func customizationAction(i int) string { return fmt.Sprintf("customization.row.%d", i) }
