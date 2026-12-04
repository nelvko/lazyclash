package tui

import (
	"context"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/configuration"
)

const savedProfileObservationKey = "profile.save-observation"

func (m *Model) reportSavedProfileObservationError(name string, err error) {
	m.markOperationStateUnknown()
	n := &m.notification
	n.nextOperation++
	n.publish(notificationItem{
		Operation: n.nextOperation, Key: savedProfileObservationKey, Page: "profiles", Kind: "error", Critical: true,
		Message: m.tr("feedback.refresh_failed", m.tr("feedback.profile_created", name)), Details: m.localizeError(err),
	}, n.itemIndex(0, savedProfileObservationKey))
}

func (m *Model) profileFeedbackName(id string) string {
	return configuration.DisplayName(snapshotProfileName(m.snapshot, id, m.locale), id)
}

func (m *Model) beginProfileImport(draft app.ProfileDraft, operation, label string) tea.Cmd {
	locale, backend := m.locale, m.backend
	title := m.tr("profiles.import_title")
	if operation == "profile.create" {
		title = m.tr("profiles.create_title")
	}
	return m.beginAction(label, func(ctx context.Context) resultMsg {
		saved, err := backend.SaveProfile(ctx, draft)
		if err != nil {
			return resultMsg{err: err}
		}
		return resultMsg{savedProfile: &saved, success: locale.T("feedback.profile_created", saved.Name)}
	}, notificationOperation{Key: notificationKey(operation, draft.Address), Context: title})
}

// Show the committed card while the first selection is still being validated.
// A later full snapshot reconciles library order and changes from other sessions.
func (m *Model) finishProfileSave(saved app.ProfileSaveResult, canceled bool) tea.Cmd {
	if !slices.Contains(m.snapshot.Profiles, saved.ID) {
		m.snapshot.Profiles = append(m.snapshot.Profiles, saved.ID)
	}
	index := slices.IndexFunc(m.snapshot.ProfileDetails, func(info app.ProfileInfo) bool { return info.ID == saved.ID })
	if index < 0 {
		m.snapshot.ProfileDetails = append(m.snapshot.ProfileDetails, saved.ProfileInfo)
	} else {
		m.snapshot.ProfileDetails = slices.Clone(m.snapshot.ProfileDetails)
		m.snapshot.ProfileDetails[index] = saved.ProfileInfo
	}
	unvalidated := m.snapshot.UnvalidatedProfiles
	index, found := slices.BinarySearch(unvalidated, saved.ID)
	if saved.Validated && found {
		m.snapshot.UnvalidatedProfiles = slices.Delete(slices.Clone(unvalidated), index, index+1)
	} else if !saved.Validated && !found {
		m.snapshot.UnvalidatedProfiles = slices.Insert(slices.Clone(unvalidated), index, saved.ID)
	}
	if m.quitting {
		return nil
	}
	if saved.AutoActivate && canceled {
		m.message += "\n" + m.tr("profiles.activation_canceled")
	}
	if !saved.AutoActivate || canceled {
		return m.readBackgroundSnapshot(saved.Name)
	}
	m.syncNotification()
	backend := m.backend
	success := m.tr("feedback.selected", saved.Name)
	return m.beginAction(m.tr("profiles.activating", saved.Name), func(ctx context.Context) resultMsg {
		if err := backend.ActivateFirstProfile(ctx, saved); err != nil {
			return resultMsg{firstActivation: true, err: err}
		}
		return resultMsg{firstActivation: true, success: success}
	}, m.profileNotification("apply", m.tr("profiles.use"), saved.ID))
}

// The saved selection and a running core are distinct observations. A
// successful commit alone cannot establish which profile is now in use.
func (m *Model) finishProfileSelection(result resultMsg) {
	key := m.notification.operation.Key
	switching := strings.HasPrefix(key, "profile.apply:")
	deactivating := strings.HasPrefix(key, "profile.deactivate:")
	if (!switching && !deactivating) || !result.hasSnapshot || m.notification.critical || m.messageInformational {
		return
	}
	s := result.snapshot
	noProfile := s.Applied == "" || s.Applied == "default"
	targetConfirmed := key == notificationKey("profile.apply", s.Applied) || deactivating && noProfile
	name := configuration.DisplayName(snapshotProfileName(s, s.Applied, m.locale), s.Applied)
	current := m.tr("feedback.current", name)
	if noProfile {
		current = m.tr("profiles.none_selected")
	}
	running := s.Service.Active && s.Service.State == "active"
	stopped := !s.Service.Active && s.Service.State == "inactive"
	runtimeKnown := s.Installed && s.ServiceError == "" && (stopped || running && s.APIError == "")
	if result.err != nil {
		if !targetConfirmed && s.Applied == result.previousProfile && runtimeKnown {
			// Preserve the concrete failure in Details when its text does not fit a card.
			withReason := current + "\n" + m.failure
			if ansi.StringWidth(withReason) <= 200 {
				m.failure = withReason
			} else {
				m.failure = m.tr("feedback.switch_failed", current)
			}
		}
		return
	}
	if !result.actionSucceeded {
		return
	}
	if !targetConfirmed {
		m.failure = m.tr("feedback.selection_changed", current)
		return
	}
	if !runtimeKnown {
		m.failure = m.tr("feedback.runtime_unconfirmed", result.success)
		switch {
		case s.ServiceError != "":
			m.notification.details = m.locale.Diagnostic(s.ServiceError, s.ServiceDiagnostic)
		case s.Service.Active && s.APIError != "":
			m.notification.details = m.locale.Diagnostic(s.APIError, s.APIDiagnostic)
		}
		return
	}
	if switching {
		m.message = m.tr("feedback.selected", name)
		if result.firstActivation && stopped {
			m.message += "\n" + m.tr("feedback.next_start")
		}
		return
	}
	if running {
		m.message += "\n" + m.tr("feedback.core_running")
	} else {
		m.message += "\n" + m.tr("feedback.next_start")
	}
}
