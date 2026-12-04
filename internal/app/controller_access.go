package app

import (
	"context"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// GetControllerAddress returns a client URL for the selected saved listener.
// Wildcard listeners use the matching IPv4 or IPv6 loopback address.
func (a *App) GetControllerAddress(ctx context.Context, original RuntimeSettings, https bool) (string, error) {
	m, err := a.savedController(ctx, original)
	if err != nil {
		return "", err
	}
	scheme, address := "http", m.Controller
	if https {
		scheme, address = "https", m.Listeners.HTTPSAddress
	}
	target, err := mihomo.ControllerTarget(address)
	if err != nil {
		return "", err
	}
	return scheme + "://" + target, nil
}

// GetControllerSecret reads the persisted API key only for an explicit copy.
func (a *App) GetControllerSecret(ctx context.Context, original RuntimeSettings) (string, error) {
	m, err := a.savedController(ctx, original)
	if err != nil {
		return "", err
	}
	return m.Secret, nil
}

func (a *App) savedController(ctx context.Context, original RuntimeSettings) (manifest, error) {
	var saved manifest
	err := a.locked(ctx, func() error {
		m, _, err := a.load()
		if err != nil {
			return err
		}
		if original != manifestSettings(m) {
			return diagnostic.New("diagnostic.settings.editChanged", "listener settings changed while editing; reopen the editor")
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		saved = m
		return nil
	})
	return saved, err
}
