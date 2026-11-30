package cli

import (
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/spf13/cobra"
)

func addDownloadFlags(cmd *cobra.Command) *downloadnet.Config {
	overrides := &downloadnet.Config{}
	cmd.Flags().StringVar(&overrides.Method, "download-method", "", "Download method: direct, accelerated, proxy, or environment")
	cmd.Flags().StringVar(&overrides.Prefix, "acceleration-prefix", "", "HTTP(S) prefix prepended to every complete GitHub URL in accelerated mode")
	cmd.Flags().StringVar(&overrides.ProxyURL, "download-proxy", "", "HTTP(S) or SOCKS5(H) proxy address for proxy mode")
	return overrides
}

func configuredDownload(cmd *cobra.Command, cfg, overrides downloadnet.Config) (downloadnet.Config, error) {
	if cmd.Flags().Changed("download-method") {
		cfg = cfg.WithMethod(overrides.Method)
	}
	if cmd.Flags().Changed("acceleration-prefix") {
		cfg.Prefix = overrides.Prefix
		if cfg.Method != downloadnet.MethodAccelerated {
			return downloadnet.Config{}, usageError{diagnostic.New("diagnostic.cli.accelerationMethod", "--acceleration-prefix requires --download-method accelerated or saved accelerated settings")}
		}
	}
	if cmd.Flags().Changed("download-proxy") {
		if cfg.Method != downloadnet.MethodProxy {
			return downloadnet.Config{}, usageError{diagnostic.New("diagnostic.cli.downloadProxyMethod", "--download-proxy requires --download-method proxy or saved proxy settings")}
		}
		cfg.ProxyURL = overrides.ProxyURL
	}
	cfg = (downloadnet.Config{}).WithRoute(cfg)
	if err := cfg.Validate(); err != nil {
		return downloadnet.Config{}, usageError{err}
	}
	return cfg, nil
}
