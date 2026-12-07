package app

import (
	"context"
	"errors"
	"io/fs"
	"strings"

	"github.com/nelvko/lazyclash/internal/configuration"
	"github.com/nelvko/lazyclash/internal/diagnostic"
)

// ValidateSavedProfile retries the stored revision with the current instance
// settings. It neither fetches the source nor publishes a runtime generation.
func (a *App) ValidateSavedProfile(ctx context.Context, id string) error {
	return a.locked(ctx, func() error {
		m, _, err := a.profileImportTarget()
		if err != nil {
			return err
		}
		lib, old, err := a.library().Load()
		if err != nil {
			return err
		}
		if _, ok := lib.Profiles[id]; !ok {
			return diagnostic.New("diagnostic.profile.missing", "profile does not exist")
		}
		return a.checkSavedProfile(ctx, lib, old, id, m)
	})
}

func (a *App) checkSavedProfile(ctx context.Context, lib configuration.Library, old []byte, id string, m manifest) error {
	_, _, err := a.buildProfile(ctx, lib, id, m, true)
	return a.recordProfileValidation(ctx, lib, old, id, err)
}

// Called under the management lock, only for the exact snapshot that was
// checked. A subsequent deployment error is separate from this result.
func (a *App) recordProfileValidation(ctx context.Context, lib configuration.Library, old []byte, id string, checkErr error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if id == "default" || errors.Is(checkErr, context.Canceled) {
		return checkErr
	}
	if checkErr != nil {
		// A missing or tampered source never reached the builder or core.
		// Preserve the index for recovery, including its last actual check.
		var d *diagnostic.Error
		if !errors.As(checkErr, &d) || (d.Code != "diagnostic.profile.build" && d.Code != "diagnostic.profile.validate") {
			return checkErr
		}
	}
	entry := lib.Profiles[id]
	failure := validationFailure(checkErr)
	if entry.Validated == (checkErr == nil) && entry.ValidationFailure == failure {
		return checkErr
	}
	entry.Validated, entry.ValidationFailure = checkErr == nil, failure
	lib.Profiles[id] = entry
	if err := a.library().Save(lib, old); err != nil {
		return errors.Join(checkErr, err)
	}
	return checkErr
}

// Extract a localizable diagnostic without copying user-supplied strings or
// engine output into the library. Only fixed configuration fields may persist.
func validationFailure(err error) configuration.ValidationFailure {
	if err == nil {
		return configuration.ValidationFailure{}
	}
causes:
	for cause := err; cause != nil; cause = errors.Unwrap(cause) {
		d, ok := cause.(*diagnostic.Error)
		if !ok || (len(d.Args) > 0 && !strings.HasPrefix(d.Code, "diagnostic.config.")) {
			continue
		}
		failure := configuration.ValidationFailure{Code: d.Code}
		for _, arg := range d.Args {
			switch v := arg.(type) {
			case string:
				switch v {
				case "rules", "proxies", "proxy-groups", "proxy-providers", "rule-providers", "prepend-rules", "append-rules":
					failure.Field = v
				default:
					continue causes
				}
			case int:
				failure.Entry = v
			default:
				continue causes
			}
		}
		return failure
	}
	code := "diagnostic.config.validation"
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		code = "diagnostic.config.validationTimeout"
	case errors.Is(err, fs.ErrNotExist):
		code = "diagnostic.config.validationMissingFile"
	case errors.Is(err, fs.ErrPermission):
		code = "diagnostic.config.validationPermission"
	}
	return configuration.ValidationFailure{Code: code}
}
