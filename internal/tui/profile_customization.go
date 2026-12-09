package tui

import (
	"bytes"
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
	profilepage "github.com/nelvko/lazyclash/internal/tui/pages/profiles"
)

const (
	customizationForm           = "profile-customization"
	profileGlobalOverrideAction = profilepage.GlobalOverrideID
	globalOverridePage          = "global-manager"
	inheritedGlobalPage         = "global"
)

const (
	customList           = "customization.list"
	customText           = "customization.text"
	customBack           = "customization.back"
	customAdd            = "customization.add"
	customSave           = "customization.save"
	customDocument       = "customization.document"
	customOpenDocument   = "customization.open-document"
	customOverrideToggle = "customization.override.toggle"
	customOverrideDelete = "customization.override.delete"
	customOverrideEdit   = "customization.override.edit"
	customManageGlobal   = "customization.global.manage"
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
	savedEdits    *[sha256.Size]byte // Fingerprint of the last loaded or saved canonical edits.
	draftEdits    *[sha256.Size]byte // Fingerprint of the current approved preview.
	global        *app.ProfileDocument
	refreshParent bool
	dirty         bool
	id, origin    string
	page          customizationPage
	history       []customizationPage
	rule          mihomo.RuleRow
	text          textarea.Model
	operation     string
	confirmation  string
	viewerTitle   string
	returnFromDoc bool
	previewTab    string
	inlineKey     string
	inline        runtimeConfigViewer
	inlineLimited bool
	incremental   incrementalEditor
	direct        bool
}

type customizationResult struct {
	id          uint64
	operation   string
	draft       app.ProfileCustomization
	editsHash   *[sha256.Size]byte
	global      *app.ProfileDocument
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
	c := &m.profileDialogs.customization
	*c = customizationEditor{
		id: id, origin: origin, page: customizationPage{name: page, focus: customizationAction(0)}, previewTab: "rules", direct: page != "hub",
	}
	m.failure = ""
	focus := m.beginIncrementalEditor()
	if focus != nil {
		return tea.Batch(m.reloadCustomization(), focus)
	}
	return m.reloadCustomization()
}

func (m *Model) openGlobalOverride() tea.Cmd {
	if _, ok := m.backend.(customizationBackend); !ok {
		return nil
	}
	c := &m.profileDialogs.customization
	if m.form == customizationForm && c.page.name == inheritedGlobalPage {
		c.page.focus = customManageGlobal
		c.open(globalOverridePage)
	} else {
		m.profilesUI.Blur()
		m.form, m.name = customizationForm, ""
		*c = customizationEditor{origin: profileGlobalOverrideAction, page: customizationPage{name: globalOverridePage}}
	}
	c.global = nil
	c.page.focus = customBack
	m.failure = ""
	return m.reloadCustomization()
}

func (m *Model) runCustomizationJob(operation string, work func(context.Context) customizationResult) tea.Cmd {
	c := &m.profileDialogs.customization
	c.incremental.blockedDelete = nil
	title, profileID := m.tr("customization.title"), c.id
	if c.page.name == globalOverridePage {
		title, profileID = m.tr("customization.global"), ""
	}
	ctx := m.newJob("profile.customization."+operation, m.profileNotification("customization."+operation, title, profileID))
	id, backend := m.id, m.backend
	m.message = m.tr("customization.working")
	if operation == "save" && c.incrementalPage() {
		m.message = m.incrementalLabel("saving")
	}
	return tea.Batch(func() tea.Msg {
		result := work(ctx)
		result.id, result.operation = id, operation
		if result.err == nil && result.global == nil {
			// Compare the persisted format, not Go slice identity or editor text.
			// Do this off the rendering path; recipes can be large.
			if raw, err := mihomo.EncodeConfigEdits(result.draft.Edits); err == nil {
				hash := sha256.Sum256(raw)
				result.editsHash = &hash
			}
		}
		if result.err == nil && (operation == "save" || operation == "override") {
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
	if c.page.name == globalOverridePage && msg.operation == "override" && msg.global != nil {
		c.refreshParent = true
	}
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
	if msg.global != nil {
		c.global = msg.global
	} else {
		if c.page.name == inheritedGlobalPage {
			c.refreshParent = false
		}
		c.draft, c.draftEdits = msg.draft, msg.editsHash
		if msg.operation == "preview" {
			// With no canonical image, do not incorrectly hide a pending edit.
			c.dirty = c.savedEdits == nil || msg.editsHash == nil || *c.savedEdits != *msg.editsHash
		} else {
			c.savedEdits, c.dirty = msg.editsHash, false
		}
	}
	c.inlineKey = ""
	if msg.operation == "preview" {
		if !c.incrementalPage() {
			c.page.focus = customList
		}
	}
	if msg.operation == "save" {
		if c.incrementalPage() {
			return m.finishIncrementalSave(msg)
		}
		if c.incremental.mode == incrementalYAMLMode {
			c.incremental.yamlOriginal = c.incremental.yaml.Value()
			c.incremental.yamlDirty = false
		}
		m.message = m.customizationSaveMessage(msg)
		m.messageInformational = true
	} else if msg.operation == "override" {
		m.message = m.tr("customization.saved")
		m.messageInformational = true
	}
	m.resolveNotificationIssue(m.notification.operation.Key)
	if msg.operation == "preview" && c.incrementalPage() {
		if c.incremental.returnToVisual {
			c.incremental.returnToVisual = false
			return m.setIncrementalMode(incrementalFormMode)
		}
		return m.finishIncrementalAdd()
	}
	return nil
}

func (m *Model) updateCustomizationEdits(edits mihomo.ConfigEdits) tea.Cmd {
	c := &m.profileDialogs.customization
	draft := c.draft
	draft.Edits = edits
	if c.page.name == "input" {
		c.backToList()
	}
	backend := m.backend.(customizationBackend)
	return m.runCustomizationJob("preview", func(ctx context.Context) customizationResult {
		draft, err := backend.PreviewProfileCustomization(ctx, draft)
		return customizationResult{draft: draft, err: err}
	})
}

func (m *Model) saveCustomization() tea.Cmd {
	c := &m.profileDialogs.customization
	if !c.canSave() || m.busy || m.quitting {
		return nil
	}
	draft := c.draft
	if c.hasUnstagedYAML() {
		edits, err := c.decodeIncrementalYAML()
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
	return m.runCustomizationJob("save", func(ctx context.Context) customizationResult {
		draft, err := backend.SaveProfileCustomization(ctx, draft)
		return customizationResult{draft: draft, err: err}
	})
}

func (c *customizationEditor) canSave() bool {
	return c.draft.Token != "" && (c.hasUnstagedYAML() || c.dirty && c.draft.BuildError == nil)
}

func (m *Model) finishIncrementalSave(result customizationResult) tea.Cmd {
	label := "customization.editor.saved"
	if result.draft.Reloaded && result.draft.Applied && !result.draft.Pending {
		label = "customization.editor.saved_applied"
	}
	m.closeCustomization()
	m.resolveNotificationIssue(m.notification.operation.Key)
	// Publish only this terminal result; progress and failures belong to the editor.
	m.notification.operation.Dialog = false
	m.notification.operation.Context = ""
	m.message = m.tr(label)
	return nil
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
	for c.page.name == "input" || c.page.name == "rule-placement" {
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
		m.focusProfileControl(c.origin)
	} else {
		m.focusProfileByID(c.id)
	}
}

func (m *Model) customizationBack() tea.Cmd {
	c := &m.profileDialogs.customization
	if m.busy {
		if m.job == "profile.customization.preview" || c.incrementalPage() && m.job == "profile.customization.save" {
			return nil
		}
		m.cancelTask(false)
		return nil
	}
	if c.incrementalPage() {
		if c.incremental.picking {
			_, cmd := m.incrementalClick(incrementalMemberDone)
			return cmd
		}
		if c.incrementalChanged() {
			c.confirmation = "discard"
			c.open("confirm")
			c.page.focus = customBack
		} else {
			m.closeIncrementalEditor()
		}
		return nil
	}
	if c.page.name == "input" {
		c.text = textarea.Model{}
		c.operation = ""
	}
	if len(c.history) != 0 {
		leavingGlobal := c.page.name == globalOverridePage
		c.back()
		m.failure = ""
		if leavingGlobal {
			if doc := c.global; doc != nil {
				c.refreshParent = c.refreshParent || doc.OverrideEnabled != c.draft.GlobalOverrideEnabled ||
					!bytes.Equal(doc.Bytes, c.draft.GlobalOverride)
			}
			c.global = nil
		}
		if leavingGlobal && c.refreshParent {
			return m.reloadCustomization()
		}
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

func (c *customizationEditor) editableOverrideID() (string, bool) {
	switch c.page.name {
	case "profile":
		return c.id, true
	case globalOverridePage:
		return "", c.global != nil
	default:
		return "", false
	}
}

func (m *Model) changeCustomizationOverride(remove bool) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	if remove {
		c.back()
	}
	id, editable := c.editableOverrideID()
	_, present, enabled := c.currentOverride(id == "")
	if !editable || !present {
		return nil
	}
	if remove {
		c.page.focus = customOverrideEdit
	}
	backend, documents, global := m.backend.(customizationBackend), m.backend, c.global
	read := m.customizationReader()
	return m.runCustomizationJob("override", func(ctx context.Context) customizationResult {
		var err error
		if remove {
			var doc app.ProfileDocument
			if id == "" {
				doc = *global
			} else {
				doc, err = documents.GetProfileDocument(ctx, id, app.ProfileOverrides)
			}
			if err == nil {
				err = documents.SaveProfileDocument(ctx, doc, nil)
			}
		} else {
			err = backend.SetProfileOverrideEnabled(ctx, id, !enabled)
		}
		if err != nil {
			return customizationResult{err: err}
		}
		return read(context.WithoutCancel(ctx))
	})
}

func (m *Model) editCustomizationOverride() tea.Cmd {
	c := &m.profileDialogs.customization
	id, editable := c.editableOverrideID()
	if !editable {
		return nil
	}
	if c.dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	c.page.focus = customOverrideEdit
	c.returnFromDoc = true
	return m.openProfileEditor(id, app.ProfileOverrides)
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
	return m.runCustomizationJob("load", m.customizationReader())
}

func (m *Model) refreshCustomizationDocument() tea.Cmd {
	c := &m.profileDialogs.customization
	if c.page.name == globalOverridePage {
		c.refreshParent = true
	}
	return m.reloadCustomization()
}

func (m *Model) customizationReader() func(context.Context) customizationResult {
	c := &m.profileDialogs.customization
	id, global, backend := c.id, c.page.name == globalOverridePage, m.backend
	return func(ctx context.Context) customizationResult {
		if global {
			doc, err := backend.GetProfileDocument(ctx, "", app.ProfileOverrides)
			return customizationResult{global: &doc, err: err}
		}
		draft, err := backend.(customizationBackend).GetProfileCustomization(ctx, id)
		return customizationResult{draft: draft, err: err}
	}
}

func customizationAction(i int) string { return fmt.Sprintf("customization.row.%d", i) }
