package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"

	"github.com/nelvko/lazyclash/internal/app"
	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/nelvko/lazyclash/internal/mihomo"
)

// upgradeLocal uses the real update and rollback paths with only the release
// network operations replaced, so the E2E candidate can fail during startup.
func upgradeLocal(ctx context.Context, a *app.App, candidate string) error {
	if os.Geteuid() == 0 || !filepath.IsAbs(candidate) {
		return errors.New("upgrade-local requires an ordinary test user and an absolute candidate path")
	}
	version, err := mihomo.BinaryVersion(ctx, candidate)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(candidate)
	if err != nil {
		return err
	}
	a.QueryLatest = func(ctx context.Context, _ mihomo.Channel, _ downloadnet.Config) (string, error) {
		return version, ctx.Err()
	}
	a.Resolve = func(ctx context.Context, requested string, _ downloadnet.Config) (mihomo.Release, error) {
		if requested != version {
			return mihomo.Release{}, errors.New("unexpected local candidate version")
		}
		return mihomo.Release{Version: version, Asset: filepath.Base(candidate), Size: int64(len(data))}, ctx.Err()
	}
	a.DownloadRelease = func(ctx context.Context, destination string, _ mihomo.Release, _ downloadnet.Config, _ func(mihomo.Progress)) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		return os.WriteFile(destination, data, 0755)
	}
	cfg := downloadnet.Config{}
	check, err := a.CheckUpdate(ctx, mihomo.ChannelStable, cfg)
	if err != nil {
		return err
	}
	_, err = a.UpgradeCore(ctx, check, cfg, nil)
	return err
}
