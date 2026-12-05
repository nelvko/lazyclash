package app

import (
	"context"
	"encoding/json"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/service"
)

// KeepAliveRestartConfirmation binds a particular edit to the reviewed
// installation, applied generation, running process, and validated GEO files.
type KeepAliveRestartConfirmation struct {
	key, value string
	guard      string
}

type keepAliveReview struct {
	proposal KeepAliveRestartConfirmation
	required *KeepAliveRestartConfirmation
}

// SetKeepAliveSetting saves immediately when the running core need not restart.
// A returned confirmation means the proposed change has not been published.
func (a *App) SetKeepAliveSetting(ctx context.Context, key, value string) (*KeepAliveRestartConfirmation, error) {
	if !keepAliveKey(key) {
		return nil, diagnostic.New("diagnostic.settings.coreOption", "invalid Mihomo general setting or value")
	}
	review := keepAliveReview{proposal: KeepAliveRestartConfirmation{key: key, value: value}}
	err := a.setCoreSetting(ctx, key, value, &review)
	return review.required, err
}

// ConfirmKeepAliveSetting revalidates and applies exactly the reviewed edit.
func (a *App) ConfirmKeepAliveSetting(ctx context.Context, confirmation KeepAliveRestartConfirmation) error {
	if confirmation.guard == "" || !keepAliveKey(confirmation.key) {
		return staleKeepAliveReview()
	}
	return a.setCoreSetting(ctx, confirmation.key, confirmation.value, &keepAliveReview{proposal: confirmation})
}

func keepAliveKey(key string) bool {
	return key == "disable-keep-alive" || key == "keep-alive-idle" || key == "keep-alive-interval"
}

func staleKeepAliveReview() error {
	return diagnostic.New("diagnostic.settings.keepAliveReviewChanged", "The reviewed keepalive change is out of date. Review it again.")
}

func (r *keepAliveReview) withoutRestart() error {
	if r != nil && r.proposal.guard != "" {
		return staleKeepAliveReview()
	}
	return nil
}

func (r *keepAliveReview) authorize(a *App, target string, cfg []byte, status service.Status, candidate *geoCandidate) (bool, error) {
	// The generation guard includes the manifest (with the installation ID),
	// effective configuration, and all pinned recipe inputs.
	generation, err := a.generationGuard(target)
	if err != nil {
		return false, err
	}
	identity, _ := json.Marshal([]any{
		a.Home, a.Name, target, generation, status.State, profileProcess(status),
		r.proposal.key, r.proposal.value, digest(cfg), candidate.Before, candidate.After, candidate.Sources,
	})
	guard := digest(identity)
	if r.proposal.guard == "" {
		proposal := r.proposal
		proposal.guard = guard
		r.required = &proposal
		return false, nil
	}
	if r.proposal.guard != guard {
		return false, staleKeepAliveReview()
	}
	return true, nil
}
