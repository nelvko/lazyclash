package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/service"
)

type profileBackend struct {
	*fakeBackend
	applied int
}

func (b *profileBackend) Apply(context.Context, string) error {
	b.applied++
	return nil
}

func profileJobMessage(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("missing profile command")
	}
	msg := cmd()
	// Update may batch an operation together with runtime or notification
	// subscriptions. Run the operation through those wrappers before updating
	// the model; a BatchMsg itself does not execute any backend work.
	for {
		nested, ok := msg.(tea.BatchMsg)
		if !ok {
			break
		}
		if len(nested) == 0 {
			t.Fatal("empty nested operation batch")
		}
		msg = nested[0]()
	}
	return msg
}

func profileJobResult(t *testing.T, cmd tea.Cmd) resultMsg {
	t.Helper()
	msg := profileJobMessage(t, cmd)
	result, ok := msg.(resultMsg)
	if !ok {
		t.Fatalf("profile operation produced %T instead of a result", msg)
	}
	return result
}

func finishProfileJob(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	m, _ = update(m, profileJobResult(t, cmd))
	return m
}

func TestProfileSourceInputScrollsLongPathOnOneLine(t *testing.T) {
	for _, width := range []int{160, 80, 60, 40} {
		m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}})
		m.width, m.height = width, 24
		m.page = "profiles"
		m.activate("add")
		m.input.SetValue("/tmp/" + strings.Repeat("long-directory/", 20) + "config-visible.yaml")
		m.layout()
		view := ansi.Strip(m.View().Content)
		if !strings.Contains(view, "config-visible.yaml") {
			t.Fatalf("width %d wrapped or hid the path tail:\n%s", width, view)
		}
		assertCanvas(t, m.View().Content, width, 24)
	}
}

func TestProfileCreateFormSubmitsRemoteMetadataAndClosesOnSuccess(t *testing.T) {
	var got app.ProfileDraft
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(_ context.Context, draft app.ProfileDraft) error {
		got = draft
		return nil
	}}
	m := ready(b)
	m.page = "profiles"
	m.activate("profiles.create")
	if m.form != "profile-create" {
		t.Fatal("new profile action did not open the dedicated form")
	}
	for _, size := range [][2]int{{120, 30}, {80, 24}, {60, 20}, {40, 16}} {
		m.width, m.height = size[0], size[1]
		m.layout()
		assertCanvas(t, m.View().Content, size[0], size[1])
	}
	m.profileCreate.name.SetValue("Travel")
	m.profileCreate.description.SetValue("personal route")
	m.profileCreate.source.SetValue("https://example.com/profile.yaml")
	m.profileCreate.field = profileCreateSource
	m.profileCreate.source.Focus()
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if got.Name != "Travel" || got.Description != "personal route" || got.Address != "https://example.com/profile.yaml" {
		t.Fatalf("unexpected profile draft: %+v", got)
	}
	if m.form != "" {
		t.Fatal("successful profile creation left the form open")
	}
}

func TestProfileToolbarKeepsSourceForRetryAndClearsItAfterSuccess(t *testing.T) {
	const source = "/tmp/example.yaml"
	var drafts []app.ProfileDraft
	m := profileInteractionsModel(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(_ context.Context, draft app.ProfileDraft) error {
		drafts = append(drafts, draft)
		if len(drafts) == 1 {
			return errors.New("read failed")
		}
		return nil
	}}, 80, 24)
	m.activate("profiles.url")
	m, _ = update(m, tea.PasteMsg{Content: source})
	for attempt := 1; attempt <= 2; attempt++ {
		var cmd tea.Cmd
		m, cmd = click(m, findTarget(t, m, "profiles.add"))
		m = finishProfileJob(t, m, cmd)
		if attempt == 1 && m.profilesUI.url.Value() != source {
			t.Fatal("failed import lost the source")
		}
	}
	if m.profilesUI.url.Value() != "" {
		t.Fatal("successful import left a stale source")
	}
	if len(drafts) != 2 || drafts[0].Address != source || drafts[0] != drafts[1] {
		t.Fatalf("unexpected submitted drafts: %+v", drafts)
	}
}

func TestFirstImportShowsSavedCardBeforeActivation(t *testing.T) {
	for _, form := range []bool{false, true} {
		saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "Work", Description: "Example"}, AutoActivate: true}
		b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "default"}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
			return saved, nil
		}}
		calls := 0
		b.activateFirst = func(_ context.Context, got app.ProfileSaveResult) error {
			calls++
			if got != saved {
				t.Fatal("activation lost the saved profile receipt")
			}
			b.snapshot.Applied, b.snapshot.Profiles = saved.ID, []string{saved.ID}
			b.snapshot.ProfileDetails = []app.ProfileInfo{saved.ProfileInfo}
			b.snapshot.Service = service.Status{State: "inactive"}
			return nil
		}
		m := ready(b)
		m.page = "profiles"
		var cmd tea.Cmd
		if form {
			m.openProfileCreate()
			m.profileCreate.source.SetValue("/tmp/work.yaml")
			cmd = m.submitProfileCreate()
		} else {
			m.profilesUI.url.SetValue("/tmp/work.yaml")
			cmd = m.beginProfileURLImport()
		}
		result := profileJobResult(t, cmd)
		oldGeneration := m.statusGeneration
		m, cmd = update(m, result)
		if calls != 0 || !m.busy || m.form != "" || m.profilesUI.url.Value() != "" ||
			len(m.snapshot.ProfileDetails) != 1 || m.snapshot.ProfileDetails[0] != saved.ProfileInfo || m.snapshot.Applied != "default" {
			t.Fatalf("form=%t: saved card missing or activation shown prematurely", form)
		}
		items := m.notification.items
		if len(items) != 2 || items[0].Kind != "done" || items[0].Message != m.tr("feedback.profile_created", saved.Name) ||
			items[1].Kind != "working" || items[1].Message != m.tr("profiles.activating", saved.Name) || items[0].Operation == items[1].Operation {
			t.Fatalf("form=%t: missing independent save/activation feedback: %+v", form, items)
		}
		// Late arrivals from the save or an earlier full read cannot remove the card or restart activation.
		m, _ = update(m, result)
		m, _ = update(m, coreStatusMsg{generation: oldGeneration, snapshot: b.snapshot})
		if len(m.snapshot.ProfileDetails) != 1 || m.snapshot.Profiles[0] != saved.ID {
			t.Fatal("late result changed the saved card")
		}
		m = finishProfileJob(t, m, cmd)
		want := m.tr("feedback.selected", saved.Name) + "\n" + m.tr("feedback.next_start")
		if calls != 1 || m.busy || len(m.notification.items) != 2 || m.notification.items[1].Kind != "done" || m.message != want {
			t.Fatalf("form=%t: first activation feedback = %q, notifications = %+v", form, m.message, m.notification.items)
		}
	}
}

func TestCommittedImportDoesNotStartCanceledOrUnrequestedActivation(t *testing.T) {
	for _, canceled := range []bool{false, true} {
		saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "saved", Name: "Work"}, AutoActivate: canceled}
		b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
			return saved, nil
		}}
		m := ready(b)
		m.profilesUI.url.SetValue("/tmp/work.yaml")
		cmd := m.beginProfileURLImport()
		result := profileJobResult(t, cmd)
		if canceled {
			m.cancelTask(false) // The write has committed but its message has not yet arrived.
		}
		m, _ = update(m, result)
		m, _ = update(m, result)
		want := m.tr("feedback.profile_created", saved.Name)
		if canceled {
			want += "\n" + m.tr("profiles.activation_canceled")
		}
		if m.busy || len(m.snapshot.Profiles) != 1 || m.snapshot.Profiles[0] != saved.ID || m.profilesUI.url.Value() != "" ||
			len(m.notification.items) != 1 || m.notification.items[0].Message != want {
			t.Fatalf("canceled=%t: lost saved outcome or started activation", canceled)
		}
	}
}

func TestSavedProfileRefreshFailureKeepsReceiptAndIndependentFeedback(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "work", Name: "New name", Origin: "new.example"}}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Profiles: []string{saved.ID}, ProfileDetails: profileFixtures(saved.ID)},
		saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) { return saved, nil }}
	m := ready(b)
	m.page = "profiles"
	m.openProfileCreate()
	m.profileCreate.source.SetValue("/tmp/work.yaml")
	cmd := m.submitProfileCreate()
	b.snapshotErr = errors.New("snapshot read interrupted")
	m, cmd = update(m, profileJobResult(t, cmd))
	if m.busy || m.form != "" || len(m.snapshot.Profiles) != 1 || len(m.snapshot.ProfileDetails) != 1 ||
		m.snapshot.ProfileDetails[0] != saved.ProfileInfo || len(m.snapshot.UnvalidatedProfiles) != 1 || m.snapshot.UnvalidatedProfiles[0] != saved.ID {
		t.Fatal("the saved receipt did not immediately replace the obsolete card")
	}
	failedRead := profileJobMessage(t, cmd)
	m, _ = update(m, failedRead)
	if !m.snapshotStale || len(m.notification.items) != 2 || m.notification.items[0].Kind != "done" || m.notification.items[0].Message != m.tr("feedback.profile_created", saved.Name) ||
		m.notification.items[1].Kind != "error" || !m.notification.items[1].Critical || !strings.Contains(m.notification.items[1].Details, b.snapshotErr.Error()) {
		t.Fatalf("save and subsequent observation failure = %+v; stale = %v", m.notification.items, m.snapshotStale)
	}
	b.snapshotErr = nil
	b.snapshot.ProfileDetails[0] = saved.ProfileInfo
	cmd = m.refreshCoreStatus()
	m, _ = update(m, profileJobMessage(t, cmd))
	m, _ = update(m, failedRead)
	if m.snapshotStale || len(m.notification.items) != 1 || m.notification.items[0].Kind != "done" || m.snapshot.ProfileDetails[0] != saved.ProfileInfo {
		t.Fatal("recovered observation did not clear its own error or was overwritten by its stale predecessor")
	}
}

func TestFailedFirstActivationKeepsSavedProfileAvailable(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "Work"}, AutoActivate: true}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true, Applied: "default"}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
		return saved, nil
	}}
	b.activateFirst = func(ctx context.Context, _ app.ProfileSaveResult) error {
		b.snapshot.Profiles = []string{saved.ID}
		b.snapshot.ProfileDetails = []app.ProfileInfo{saved.ProfileInfo}
		return diagnostic.New("diagnostic.profile.firstImportNotApplied", "subscription %s was saved, but automatic selection could not be confirmed. If it is not selected, choose Use to retry: %w", saved.Name, ctx.Err())
	}
	m := ready(b)
	m.page = "profiles"
	m.profilesUI.url.SetValue("/tmp/work.yaml")
	cmd := m.beginProfileURLImport()
	m, cmd = update(m, profileJobResult(t, cmd))
	m.cancelTask(false)
	m = finishProfileJob(t, m, cmd)
	if m.busy || m.snapshot.Applied != "default" || len(m.profiles()) != 1 || m.profiles()[0] != saved.ID ||
		!m.notification.critical || !strings.Contains(m.failure, "choose Use to retry") || m.notification.items[0].Kind != "done" {
		t.Fatalf("saved import or actionable activation failure was hidden: %q, %+v", m.failure, m.notification.items)
	}
	failedID := m.notification.items[1].ID
	b.snapshot.Applied = saved.ID
	b.snapshot.Service.State = "inactive"
	cmd = m.applyProfile(saved.ID)
	m = finishProfileJob(t, m, cmd)
	if len(m.notification.items) != 2 || m.notification.items[1].ID != failedID || m.notification.items[1].Kind != "done" ||
		m.message != m.tr("feedback.selected", saved.Name) || m.failure != "" {
		t.Fatalf("manual Use did not replace the activation failure: %+v", m.notification.items)
	}
}

func TestFirstImportFeedbackObservesAConcurrentSelection(t *testing.T) {
	saved := app.ProfileSaveResult{ProfileInfo: app.ProfileInfo{ID: "first", Name: "Work"}, AutoActivate: true}
	b := &fakeBackend{snapshot: app.Snapshot{Installed: true}, saveProfile: func(context.Context, app.ProfileDraft) (app.ProfileSaveResult, error) {
		return saved, nil
	}}
	b.activateFirst = func(context.Context, app.ProfileSaveResult) error {
		b.snapshot.Applied = "other"
		b.snapshot.ProfileDetails = []app.ProfileInfo{{ID: "other", Name: "Other"}}
		return nil
	}
	m := ready(b)
	m.page = "profiles"
	m.profilesUI.url.SetValue("/tmp/work.yaml")
	cmd := m.beginProfileURLImport()
	m, cmd = update(m, profileJobResult(t, cmd))
	m = finishProfileJob(t, m, cmd)
	if want := m.tr("feedback.selection_changed", m.tr("feedback.current", "Other")); m.failure != want || m.profilesUI.url.Value() != "" {
		t.Fatalf("concurrent selection: failure = %q, source = %q", m.failure, m.profilesUI.url.Value())
	}
}

func TestProfileCreateFormRetainsDraftAfterFailure(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(context.Context, app.ProfileDraft) error {
		return errors.New("create failed")
	}})
	m.page = "profiles"
	m.activate("profiles.create")
	m.profileCreate.name.SetValue("Travel")
	m.profileCreate.source.SetValue("https://example.com/profile.yaml")
	m.profileCreate.field = profileCreateSource
	m.profileCreate.source.Focus()
	m, cmd := update(m, special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if m.form != "profile-create" || m.profileCreate.name.Value() != "Travel" || m.profileCreate.source.Value() == "" {
		t.Fatal("failed creation discarded the editable draft")
	}
}

func TestProfileCreateFormButtonsUseModalHitTargets(t *testing.T) {
	called := false
	m := ready(&fakeBackend{snapshot: app.Snapshot{Installed: true}, createProfile: func(context.Context, app.ProfileDraft) error {
		called = true
		return nil
	}})
	m.page = "profiles"
	m.width, m.height = 120, 30
	m.activate("profiles.create")
	m.profileCreate.source.SetValue("https://example.com/profile.yaml")
	m.layout()
	m, cmd := click(m, findTarget(t, m, "profile-create.save"))
	m = finishProfileJob(t, m, cmd)
	if !called || m.form != "" {
		t.Fatal("modal Save target did not submit and close the form")
	}
}

func TestProfileOverridesSaveAndRecipeDeletionRequiresConfirmation(t *testing.T) {
	raw := []byte("prepend-rules: ['DOMAIN,local.example,DIRECT']\n")
	path := filepath.Join(t.TempDir(), "overrides.yaml")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	var savedName, deletedName string
	var saved []byte
	b := &fakeBackend{
		snapshot: app.Snapshot{Profiles: []string{"work"}, ProfileDetails: profileFixtures("default", "work")},
		setOverrides: func(_ context.Context, name string, data []byte) error {
			savedName, saved = name, data
			return nil
		},
		deleteProfile: func(_ context.Context, name string) error { deletedName = name; return nil },
	}
	backend := &profileBackend{fakeBackend: b}
	m := ready(b)
	m.backend = backend
	m.page = "profiles"
	m.activate("profile.overrides.0")
	m.input.SetValue(path)
	cmd := m.formKey(special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if savedName != "work" || string(saved) != string(raw) || backend.applied != 0 || m.message != m.tr("profiles.overrides_saved") {
		t.Fatal("override import applied or changed its content")
	}
	m.activate("profile.delete.0")
	if m.form != "profile-delete" || m.busy || deletedName != "" {
		t.Fatal("recipe deletion skipped confirmation")
	}
	m.profileDeleteSetFocus("profile-delete.confirm")
	cmd = m.formKey(special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if deletedName != "work" || backend.applied != 0 {
		t.Fatal("recipe deletion did not call the shared use case")
	}
}

func TestProfileOverridesRejectSymlinkAndOversizedFiles(t *testing.T) {
	if _, err := readProfileOverrides("relative.yaml"); err == nil {
		t.Fatal("accepted relative override path")
	}
	path := filepath.Join(t.TempDir(), "overrides.yaml")
	if err := os.WriteFile(path, []byte("set: {}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "overrides-link.yaml")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := readProfileOverrides(link); err == nil {
		t.Fatal("accepted symlink override path")
	}
	if err := os.WriteFile(path, make([]byte, (8<<20)+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := readProfileOverrides(path); err == nil {
		t.Fatal("accepted oversized override input")
	}
	calls := 0
	b := &fakeBackend{
		snapshot:     app.Snapshot{Profiles: []string{"work"}, ProfileDetails: profileFixtures("default", "work")},
		setOverrides: func(context.Context, string, []byte) error { calls++; return nil },
	}
	m := ready(b)
	m.activate("profile.overrides.0")
	m.input.SetValue(link)
	cmd := m.formKey(special(tea.KeyEnter))
	m = finishProfileJob(t, m, cmd)
	if calls != 0 || !strings.Contains(m.failure, "cannot read overrides") {
		t.Fatal("invalid file reached the application", m.failure)
	}
}

func TestProfilePageShowsFailedUpdateAndAccurateActionRows(t *testing.T) {
	m := ready(&fakeBackend{snapshot: app.Snapshot{
		Installed: true, Profiles: []string{"work"}, Applied: "work", ProfilePending: true,
		ProfileDetails: []app.ProfileInfo{{ID: "default", Name: "default", Validated: true}, {ID: "work", Name: "work", Validated: true, Pending: true}},
	}})
	m.page = "profiles"
	body, _ := m.pageBody(150)
	plain := ansi.Strip(body)
	for _, text := range []string{m.tr("profiles.url_placeholder"), "⎘", m.tr("profiles.add"), m.tr("profiles.create"), m.tr("profiles.refresh_failed")} {
		if !strings.Contains(plain, text) {
			t.Fatalf("missing %q in profiles page", text)
		}
	}
	for _, width := range []int{18, 25, 40} {
		body, hits := m.pageBody(width)
		rows := strings.Split(body, "\n")
		for _, hit := range hits {
			if hit.Y < 0 || hit.H < 1 || hit.Y+hit.H > len(rows) || hit.X < 0 || hit.X+hit.W > width || ansi.StringWidth(rows[hit.Y]) > width {
				t.Fatalf("invalid action row at width %d: %+v", width, hit)
			}
		}
	}
}

func TestDeletingLastSavedProfileShowsEmptyLibrary(t *testing.T) {
	m, b := profileClickModel(t, true, true, false, false)
	b.deleteProfile = func(_ context.Context, id string) error {
		if id != "p-stable-profile-id" {
			t.Fatalf("deleted unexpected profile %q", id)
		}
		b.snapshot.Profiles = []string{"default"}
		b.snapshot.ProfileDetails = b.snapshot.ProfileDetails[:1]
		return nil
	}
	m = profileMenuRightClick(t, m, "profile.0")
	m, _ = chooseProfileMenuItem(t, m, "delete")
	m, cmd := click(m, findTarget(t, m, "profile-delete.confirm"))
	m = finishProfileJob(t, m, cmd)
	if !strings.Contains(ansi.Strip(m.View().Content), m.tr("empty.profiles.none")) || hasAction(m.targets, "profile.0") ||
		m.snapshot.Applied != "default" || !m.snapshot.Service.Active || len(b.calls) != 0 {
		t.Fatal("deleting the last saved profile should leave an empty library and preserve the running default")
	}
}
