package mihomo

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"gopkg.in/yaml.v3"
)

// ConfigUpdate applies the published configuration to the running core. The
// reply flag tells transaction recovery whether the request might still run.
type ConfigUpdate func(Client, context.Context) (bool, error)

// ConfigUpdateForSetting patches a supported field from the generated YAML.
// Other fields require a full configuration reload.
func ConfigUpdateForSetting(key string, raw []byte) (ConfigUpdate, error) {
	switch key {
	case "log-level", "tcp-concurrent", "find-process-mode":
	default:
		return Client.Reload, nil
	}
	var cfg struct {
		LogLevel        string `yaml:"log-level"`
		TCPConcurrent   bool   `yaml:"tcp-concurrent"`
		FindProcessMode string `yaml:"find-process-mode"`
	}
	cfg.LogLevel, cfg.FindProcessMode = "info", "strict"
	if err := yaml.Unmarshal(raw, &cfg); err != nil {
		return nil, invalidGeneralSetting()
	}
	value := map[string]any{
		"log-level":         strings.ToLower(cfg.LogLevel),
		"tcp-concurrent":    cfg.TCPConcurrent,
		"find-process-mode": strings.ToLower(cfg.FindProcessMode),
	}[key]
	return func(c Client, ctx context.Context) (bool, error) {
		return c.patchCoreSetting(ctx, key, value)
	}, nil
}

func (c Client) patchCoreSetting(ctx context.Context, key string, value any) (bool, error) {
	payload, err := json.Marshal(map[string]any{key: value})
	if err != nil {
		return true, err
	}
	replied, err := c.applyConfigRequest(ctx, http.MethodPatch, "/configs", payload)
	var status *apiHTTPError
	if errors.As(err, &status) && (status.status == http.StatusMethodNotAllowed || status.status == http.StatusNotImplemented) {
		replied, err = c.Reload(ctx)
	}
	if err != nil {
		return replied, err
	}
	data, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return true, err
	}
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil {
		return true, diagnostic.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	if fields[key] != value {
		return true, diagnostic.New("diagnostic.settings.coreUnconfirmed", "Mihomo did not confirm setting %s", key)
	}
	return true, nil
}
