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
	"github.com/nelvko/lazyclash/internal/profile"
)

const (
	customizationForm           = "profile-customization"
	profileGlobalOverrideAction = "profiles.global-override"
	globalOverridePage          = "global-manager"
)

const (
	customList            = "customization.list"
	customText            = "customization.text"
	customBack            = "customization.back"
	customClose           = "customization.close"
	customAdd             = "customization.add"
	customSave            = "customization.save"
	customDocument        = "customization.document"
	customIncrementalEdit = "customization.incremental.edit"
	customOpenDocument    = "customization.open-document"
	customOverrideToggle  = "customization.override.toggle"
	customOverrideDelete  = "customization.override.delete"
	customOverrideEdit    = "customization.override.edit"
)

type customizationBackend interface {
	GetProfileCustomization(context.Context, string) (app.ProfileCustomization, error)
	PreviewProfileCustomization(context.Context, app.ProfileCustomization) (app.ProfileCustomization, error)
	SaveProfileCustomization(context.Context, app.ProfileCustomization) (app.ProfileCustomization, error)
	SetProfileOverrideEnabled(context.Context, string, bool) error
	BuildProfileLocalBaseline(context.Context, app.ProfileCustomization) ([]byte, error)
}

type customizationPage struct {
	name          string
	selected, top int
	focus         string
}

type customizationInlineState struct {
	key     string
	viewer  runtimeConfigViewer
	limited bool
}

type customizationEditor struct {
	draft          app.ProfileCustomization
	savedDocuments profile.Customization // Last loaded or saved authored YAML.
	savedCounts    [3]workspaceOperationCount
	savedEdits     *[sha256.Size]byte // Fingerprint of the last loaded or saved canonical edits.
	draftEdits     *[sha256.Size]byte // Fingerprint of the current approved preview.
	global         *app.ProfileDocument
	refreshParent  bool
	parentInline   *customizationInlineState
	dirty          bool
	id, origin     string
	page           customizationPage
	history        []customizationPage
	rule           mihomo.RuleRow
	text           textarea.Model
	operation      string
	confirmation   string
	viewerTitle    string
	returnFromDoc  bool
	previewTab     string
	previewFocus   string
	fullDiff       bool
	localDiff      workspaceLocalDiff
	inlineKey      string
	inline         runtimeConfigViewer
	inlineLimited  bool
	inlineStale    bool
	railTop        int
	saveNoticeID   uint64
	incremental    incrementalEditor
	direct         bool
}

type customizationResult struct {
	id          uint64
	operation   string
	draft       app.ProfileCustomization
	editsHash   *[sha256.Size]byte
	savedCounts [3]workspaceOperationCount
	global      *app.ProfileDocument
	err         error
	snapshot    app.Snapshot
	hasSnapshot bool
}

func (m *Model) openProfileCustomization(id, origin string) tea.Cmd {
	return m.openProfileCustomizationPage(id, origin, "hub")
}

func (m *Model) openProfileDiagnostics(id string) tea.Cmd {
	cmd := m.openProfileCustomization(id, "profile-diagnostics")
	if cmd == nil {
		return nil
	}
	c := &m.profileDialogs.customization
	c.previewTab = "diagnostics"
	if !m.customizationWide() {
		c.open("preview")
	}
	c.page.focus = customizationPreviewPrefix + c.previewTab
	return cmd
}

func (m *Model) openProfileCustomizationPage(id, origin, page string) tea.Cmd {
	if _, ok := m.backend.(customizationBackend); !ok {
		return nil
	}
	m.profilesUI.Blur()
	m.form, m.name = customizationForm, id
	c := &m.profileDialogs.customization
	c.resetWorkspaceLocalDiff()
	*c = customizationEditor{
		id: id, origin: origin, page: customizationPage{name: page, focus: customizationAction(0)}, previewTab: "effective", direct: page != "hub",
	}
	m.failure = ""
	if page == "hub" {
		c.page.focus = customizationRailPreview
	}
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
	if m.form == customizationForm && c.workspacePage() {
		c.parentInline = &customizationInlineState{c.inlineKey, c.inline, c.inlineLimited}
		c.open(globalOverridePage)
	} else {
		m.profilesUI.Blur()
		m.form, m.name = customizationForm, ""
		c.resetWorkspaceLocalDiff()
		*c = customizationEditor{origin: profileGlobalOverrideAction, page: customizationPage{name: globalOverridePage}}
	}
	c.global, c.refreshParent = nil, false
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
			// Normalize semantic equality off the rendering path. The raw
			// authored documents are compared separately when accepting a draft.
			result.editsHash = customizationEditsHash(result.draft.Edits)
			if operation != "preview" {
				result.savedCounts = savedWorkspaceOperationCounts(result.draft.Documents)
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

func customizationEditsHash(edits mihomo.ConfigEdits) *[sha256.Size]byte {
	h := sha256.New()
	write := func(raw []byte, err error) bool {
		if err != nil {
			return false
		}
		h.Write(raw)
		// Canonical YAML escapes NULs; this delimiter cannot alias content.
		h.Write([]byte{0})
		return true
	}
	if !write(mihomo.EncodeRuleEditorYAML(edits.Rules)) ||
		!write(mihomo.EncodeOutboundEditorYAML(edits.Proxies)) ||
		!write(mihomo.EncodeOutboundEditorYAML(edits.Groups)) {
		return nil
	}
	var sum [sha256.Size]byte
	h.Sum(sum[:0])
	return &sum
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
		c.draft, c.draftEdits = msg.draft, msg.editsHash
		if msg.operation == "preview" {
			// With no canonical image, do not incorrectly hide a pending edit.
			c.dirty = c.savedDocuments != c.draft.Documents || c.savedEdits == nil || msg.editsHash == nil || *c.savedEdits != *msg.editsHash
		} else {
			c.resetWorkspaceLocalDiff()
			c.savedDocuments, c.savedCounts, c.savedEdits, c.dirty = c.draft.Documents, msg.savedCounts, msg.editsHash, false
		}
	}
	if msg.operation != "preview" || !c.incrementalPage() {
		c.inlineStale = true
	}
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
	return m.previewCustomization(draft)
}

func (m *Model) previewCustomization(draft app.ProfileCustomization) tea.Cmd {
	c := &m.profileDialogs.customization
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
		var err error
		draft, err = c.incrementalYAMLSubmission()
		if err != nil {
			m.failure = m.localizeError(err)
			return m.focusIncremental(incrementalYAMLText)
		}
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
	c := &m.profileDialogs.customization
	m.resolveNotificationIssue(m.notification.operation.Key)
	if len(c.history) > 0 && incrementalPreviewKind(c.history[len(c.history)-1].name) != "" {
		c.back()
		c.incremental = incrementalEditor{}
		m.publishWorkspaceSaveNotice(m.tr(label))
		return nil
	}
	m.closeCustomization()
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
	m.profileDialogs.customization.resetWorkspaceLocalDiff()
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
		if c.page.name == "preview" {
			c.previewFocus = c.page.focus
		}
		c.back()
		m.failure = ""
		if leavingGlobal {
			refresh := c.refreshParent
			if doc := c.global; doc != nil {
				refresh = refresh || doc.OverrideEnabled != c.draft.GlobalOverrideEnabled || !bytes.Equal(doc.Bytes, c.draft.GlobalOverride)
			}
			c.global, c.refreshParent = nil, false
			if parent := c.parentInline; parent != nil {
				c.inlineKey, c.inline, c.inlineLimited = parent.key, parent.viewer, parent.limited
				// The aggregate diff can finish while the manager is open.
				// Repaint from that result while keeping the old scroll offsets.
				c.inlineStale = true
				c.parentInline = nil
			}
			if refresh {
				return m.reloadCustomization()
			}
		}
		return nil
	}
	m.requestCustomizationClose()
	return nil
}

func (m *Model) requestCustomizationClose() {
	c := &m.profileDialogs.customization
	if c.dirty {
		c.confirmation = "discard"
		c.open("confirm")
		c.page.focus = customBack
		return
	}
	m.closeCustomization()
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

func (m *Model) changeGlobalCustomizationOverride(remove bool) tea.Cmd {
	c := &m.profileDialogs.customization
	if c.dirty {
		m.failure = m.tr("customization.finish_draft")
		return nil
	}
	if remove {
		c.back()
	}
	if c.page.name != globalOverridePage || c.global == nil || len(c.global.Bytes) == 0 {
		return nil
	}
	if remove {
		c.page.focus = customOverrideEdit
	}
	backend, documents, global := m.backend.(customizationBackend), m.backend, *c.global
	read := m.customizationReader()
	return m.runCustomizationJob("override", func(ctx context.Context) customizationResult {
		var err error
		if remove {
			err = documents.SaveProfileDocument(ctx, global, nil)
		} else {
			err = backend.SetProfileOverrideEnabled(ctx, "", !global.OverrideEnabled)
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
	return m.readProfileEditor(id, app.ProfileOverrides, true)
}

func (m *Model) openCustomizationPreview(title string, source []byte) tea.Cmd {
	c := &m.profileDialogs.customization
	c.viewerTitle = m.tr("customization." + title)
	zoom := c.aggregatePreview(m.customizationWide()) || c.incrementalPreview()
	x, y := c.inline.view.XOffset(), c.inline.view.YOffset()
	m.form = "runtime-config"
	m.message = m.tr("profiles.runtime_loading")
	m.profileDialogs.runtimeConfig = runtimeConfigViewer{view: viewport.New(), expanded: zoom}
	m.profileDialogs.runtimeConfig.view.SetContent(m.message)
	ctx := m.newJob("profile.customization.document")
	request := m.id
	sourceConfig, effective, _, _ := m.workspaceDiffInputs()
	if title == "diff" && !c.fullDiff {
		c.viewerTitle = m.tr("customization.workspace.diff_local_title")
	}
	empty, ruleLimitNotice := m.tr("customization.no_diff"), m.tr("customization.rule_diff_limit")
	return func() tea.Msg {
		var view runtimeConfigViewer
		if title == "diff" {
			compact, replacements := compactCustomizationDiff(sourceConfig, effective, empty, ruleLimitNotice)
			if err := ctx.Err(); err != nil {
				return runtimeConfigLoadedMsg{request: request, err: err}
			}
			view = newCompactRuntimeDiffViewer(strings.TrimSuffix(cleanMultiline(compact), "\n"), replacements)
			raw := strings.TrimSuffix(cleanMultiline(customizationDiff(sourceConfig, effective, empty, ruleLimitNotice)), "\n")
			rawLines := strings.Split(raw, "\n")
			view.diff = &runtimeDiffModes{
				alternate: runtimeConfigDocument{lines: rawLines, styled: styleCustomizationDiff(rawLines)},
				focus:     runtimeCloseID,
			}
		} else {
			view = newRuntimeConfigViewer(strings.TrimSuffix(cleanMultiline(string(source)), "\n"))
		}
		if zoom {
			view.expanded = true
			view.view.SetXOffset(x)
			view.view.SetYOffset(y)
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
