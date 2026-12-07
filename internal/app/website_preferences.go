package app

import (
	"context"
	"errors"
	"slices"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/preferences"
)

func (a *App) AddWebsite(ctx context.Context, site preferences.Website) ([]preferences.Website, error) {
	site, err := site.Normalized()
	if err != nil {
		return nil, err
	}
	var updated []preferences.Website
	err = preferences.Edit(ctx, a.Home, func(p *preferences.Values) error {
		sites := p.Sites()
		if err := preferences.CheckUniqueWebsite(sites, site); err != nil {
			return err
		}
		updated = append(sites, site)
		p.Websites = updated
		return nil
	})
	if err != nil {
		return nil, err
	}
	return updated, nil
}

func (a *App) UpdateWebsite(ctx context.Context, original, replacement preferences.Website) ([]preferences.Website, error) {
	return a.editWebsiteAt(ctx, original, func(sites []preferences.Website, i int) ([]preferences.Website, error) {
		site, err := replacement.Normalized()
		if err != nil {
			return nil, err
		}
		others := slices.Delete(sites, i, i+1)
		if err := preferences.CheckUniqueWebsite(others, site); err != nil {
			return nil, err
		}
		return slices.Insert(others, i, site), nil
	})
}

func (a *App) RemoveWebsite(ctx context.Context, site preferences.Website) ([]preferences.Website, error) {
	return a.editWebsiteAt(ctx, site, func(sites []preferences.Website, i int) ([]preferences.Website, error) {
		return slices.Delete(sites, i, i+1), nil
	})
}

// MoveWebsite swaps the site with its current neighbor in the locked list.
func (a *App) MoveWebsite(ctx context.Context, original preferences.Website, direction int) ([]preferences.Website, error) {
	if direction != -1 && direction != 1 {
		return nil, errors.New("website move direction must be -1 or 1")
	}
	return a.editWebsiteAt(ctx, original, func(sites []preferences.Website, i int) ([]preferences.Website, error) {
		j := i + direction
		if j >= 0 && j < len(sites) {
			sites[i], sites[j] = sites[j], sites[i]
		}
		return sites, nil
	})
}

// RelocateWebsite resolves both ends of a drag against the same saved list.
func (a *App) RelocateWebsite(ctx context.Context, site, neighbor preferences.Website, after bool) ([]preferences.Website, error) {
	return a.editWebsiteAt(ctx, site, func(sites []preferences.Website, from int) ([]preferences.Website, error) {
		to := slices.Index(sites, neighbor)
		if to < 0 {
			return nil, errWebsiteMissing
		}
		if to == from {
			return sites, nil
		}
		others := slices.Delete(sites, from, from+1)
		if from < to {
			to--
		}
		if after {
			to++
		}
		return slices.Insert(others, to, site), nil
	})
}

var errWebsiteMissing = diagnostic.New("diagnostic.website.missing", "This website has changed or was removed")

func (a *App) editWebsiteAt(ctx context.Context, original preferences.Website, edit func([]preferences.Website, int) ([]preferences.Website, error)) ([]preferences.Website, error) {
	var current, updated []preferences.Website
	err := preferences.Edit(ctx, a.Home, func(p *preferences.Values) error {
		current = p.Sites()
		i := slices.Index(current, original)
		if i < 0 {
			return errWebsiteMissing
		}
		var err error
		updated, err = edit(current, i)
		if err != nil {
			return err
		}
		p.Websites = updated
		return nil
	})
	if err == errWebsiteMissing {
		return current, err
	}
	if err != nil {
		return nil, err
	}
	return updated, nil
}
