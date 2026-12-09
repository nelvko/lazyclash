package tui

import (
	"context"
	"crypto/sha256"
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

const (
	customizationForm           = "profile-customization"
	profileGlobalOverrideAction = "profiles.global-override"
)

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
	savedEdits    *[sha256.Size]byte
	dirty         bool
	id, origin    string
	page          customizationPage
	history       []customizationPage
	group         mihomo.OutboundRow
	rule          mihomo.RuleRow
	outbound      mihomo.OutboundRow
	text          textarea.Model
	operation     string
	confirmation  string
	viewerTitle   string
	returnFromDoc bool
	incremental   incrementalEditor
	direct        bool
}

type customizationResult struct {
	id          uint64
	operation   string
	draft       app.ProfileCustomization
	editsHash   *[sha256.Size]byte
	err         error
	snapshot    app.Snapshot
	hasSnapshot bool
}

func (m *Model) openProfileCustomization(id, origin string) tea.Cmd {
	return m.openProfileCustomizationPage(id, origin, "hub")
}

func (m *Model) openProfileCustomizationPage(id, origin, page string) tea.Cmd {
	if _, ok := m.backend.(customizationBackend); !ok {
		return nil
	}
	m.profilesUI.Blur()
	m.form, m.name = customizationForm, id
	m.profileDialogs.customization = customizationEditor{
		id: id, origin: origin, page: customizationPage{name: page, focus: customList}, direct: page != "hub",
	}
	focus := m.beginIncrementalEditor()
	return tea.Batch(m.reloadCustomization(), focus)
}

func (m *Model) openGlobalOverride() tea.Cmd {
	if _, ok := m.backend.(customizationBackend); !ok {
		return nil
	}
	m.profilesUI.Blur()
	m.form, m.name = customizationForm, ""
	m.profileDialogs.customization = customizationEditor{
		origin: profileGlobalOverrideAction, page: customizationPage{name: "global", focus: customList},
	}
	return m.reloadCustomization()
}

func (m *Model) runCustomizationJob(operation string, work func(context.Context) (app.ProfileCustomization, error)) tea.Cmd {
	scope, title := m.profileDialogs.customization.id, m.tr("customization.title")
	if scope == "" {
		title = m.tr("customization.global")
	}
	ctx := m.newJob("profile.customization."+operation, m.profileNotification("customization."+operation, title, scope))
	id, backend := m.id, m.backend
	m.message = m.tr("customization.working")
	return tea.Batch(func() tea.Msg {
		draft, err := work(ctx)
		result := customizationResult{id: id, operation: operation, draft: draft, err: err}
		if err == nil {
			// Compare the persisted format off the rendering path.
			if raw, err := mihomo.EncodeConfigEdits(draft.Edits); err == nil {
				hash := sha256.Sum256(raw)
				result.editsHash = &hash
			}
		}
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
		c.incremental.addCount = 0
		c.incremental.outboundSelection = ""
		c.incremental.returnToVisual = false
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
		c.dirty = c.savedEdits == nil || msg.editsHash == nil || *c.savedEdits != *msg.editsHash
		if !c.incrementalPage() {
			c.page.focus = customList
		}
	} else {
		c.savedEdits, c.dirty = msg.editsHash, false
	}
	if msg.operation == "save" {
		if c.incremental.mode == incrementalYAMLMode {
			c.incremental.yamlOriginal = c.incremental.yaml.Value()
			c.incremental.yamlDirty = false
		}
		m.message, m.messageInformational = m.tr("customization.saved"), true
		if c.incrementalPage() {
			m.message = m.customizationSaveMessage(msg)
			if c.page.focus == customSave {
				m.focusIncremental(customBack)
			}
		}
	} else if msg.operation == "override" {
		m.message, m.messageInformational = m.tr("customization.saved"), true
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	if msg.operation == "preview" && c.incrementalPage() {
		if c.incremental.returnToVisual {
			c.incremental.returnToVisual = false
			return m.setIncrementalMode(incrementalFormMode)
		}
		m.finishIncrementalAdd()
	}
	return nil
}

func (m *Model) updateCustomizationEdits(edits mihomo.ConfigEdits) tea.Cmd {
	c := &m.profileDialogs.customization
	draft := c.draft
	draft.Edits = edits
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
	if !c.canSave() || m.busy || m.quitting {
		return nil
	}
	draft := c.draft
	if c.hasUnstagedYAML() {
		edits, err := c.incremental.decodeYAML()
		if err != nil {
			m.failure = m.localizeError(err)
			return m.focusIncremental(incrementalYAMLText)
		}
		draft.Edits = edits
	}
	if c.incrementalPage() {
		m.focusIncremental(customSave)
	}
	backend := m.backend.(customizationBackend)
	return m.runCustomizationJob("save", func(ctx context.Context) (app.ProfileCustomization, error) {
		return backend.SaveProfileCustomization(ctx, draft)
	})
}

func (c *customizationEditor) canSave() bool {
	return c.draft.Token != "" && (c.hasUnstagedYAML() || c.dirty && c.draft.BuildError == nil)
}

func (m *Model) customizationSaveMessage(result customizationResult) string {
	draft, snapshot := result.draft, result.snapshot
	if !draft.Applied {
		return m.tr("customization.saved_inactive")
	}
	if result.hasSnapshot && draft.Applied && !draft.Pending && snapshot.Applied == draft.ProfileID && snapshot.ServiceError == "" {
		switch {
		case snapshot.Service.Active && snapshot.APIError == "":
			return m.tr("customization.saved_applied")
		case snapshot.Service.State == "inactive" || snapshot.Service.State == "failed":
			return m.tr("customization.saved_for_start")
		}
	}
	return m.tr("customization.saved")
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
	if c.origin == profileGlobalOverrideAction {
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
	if c.incrementalPage() && c.direct {
		m.closeCustomization()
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
		return readCustomizationScope(context.WithoutCancel(ctx), documents, profileID)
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
	id, backend := c.id, m.backend
	return m.runCustomizationJob("load", func(ctx context.Context) (app.ProfileCustomization, error) {
		return readCustomizationScope(ctx, backend, id)
	})
}

func readCustomizationScope(ctx context.Context, backend Backend, id string) (app.ProfileCustomization, error) {
	if id != "" {
		return backend.(customizationBackend).GetProfileCustomization(ctx, id)
	}
	doc, err := backend.GetProfileDocument(ctx, "", app.ProfileOverrides)
	return app.ProfileCustomization{HasGlobalOverride: len(doc.Bytes) > 0, GlobalOverrideEnabled: doc.OverrideEnabled}, err
}

func customizationAction(i int) string { return fmt.Sprintf("customization.row.%d", i) }
