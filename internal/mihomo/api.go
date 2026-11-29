package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

type Client struct {
	BaseURL string
	Secret  string
	HTTP    *http.Client
	// StreamReady runs once after a WebSocket handshake succeeds, including
	// quiet log streams. The callback must return promptly and is separate
	// from data delivery; connecting never invents a metric or log event.
	StreamReady func()
}

type Group struct {
	Name string   `json:"name"`
	Type string   `json:"type"`
	Now  string   `json:"now"`
	All  []string `json:"all"`
}

// open keeps buffered requests and streaming samples on the same authenticated,
// local-only transport. The returned body owns the private transport cleanup.
func (c Client) open(ctx context.Context, method, path string, body []byte) (io.ReadCloser, error) {
	base, err := url.Parse(c.BaseURL)
	if err != nil || (base.Scheme != "http" && base.Scheme != "https") || base.User != nil || base.RawQuery != "" || base.Fragment != "" || (base.Path != "" && base.Path != "/") {
		return nil, diagnostic.New("diagnostic.api.controllerURL", "invalid local controller URL")
	}
	base.Host, err = ControllerTarget(base.Host)
	if err != nil {
		return nil, err
	}
	cl := &http.Client{Timeout: 5 * time.Second}
	if c.HTTP != nil {
		*cl = *c.HTTP
	}
	if cl.Timeout <= 0 {
		cl.Timeout = 5 * time.Second
	}
	transport := cl.Transport
	if transport == nil {
		transport = http.DefaultTransport
	}
	closeIdle := func() {}
	if tr, ok := transport.(*http.Transport); ok {
		tr = tr.Clone()
		tr.Proxy = nil
		transport = tr
		closeIdle = tr.CloseIdleConnections
	}
	cl.Transport = transport
	// Never follow redirects: the bearer token belongs to this local listener.
	cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(base.String(), "/")+path, bytes.NewReader(body))
	if err != nil {
		closeIdle()
		return nil, diagnostic.New("diagnostic.api.request", "cannot construct local controller request")
	}
	req.Header.Set("Authorization", "Bearer "+c.Secret)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := cl.Do(req)
	if err != nil {
		closeIdle()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, diagnostic.New("diagnostic.api.unreachable", "cannot reach local Mihomo API; check the service and controller port")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_ = resp.Body.Close()
		closeIdle()
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			return nil, &apiHTTPError{status: resp.StatusCode, err: diagnostic.New("diagnostic.api.httpCredentials", "Mihomo API returned HTTP %d; verify the managed listener and credentials", resp.StatusCode)}
		}
		return nil, &apiHTTPError{status: resp.StatusCode, err: diagnostic.New("diagnostic.api.http", "Mihomo API returned HTTP %d", resp.StatusCode)}
	}
	return apiBody{ReadCloser: resp.Body, closeIdle: closeIdle}, nil
}

// apiHTTPError preserves the response status without exposing its untrusted body.
type apiHTTPError struct {
	status int
	err    error
}

func (e *apiHTTPError) Error() string     { return e.err.Error() }
func (e *apiHTTPError) Unwrap() error     { return e.err }
func (e *apiHTTPError) Diagnostic() error { return e.err }

type apiBody struct {
	io.ReadCloser
	closeIdle func()
}

func (b apiBody) Close() error {
	err := b.ReadCloser.Close()
	b.closeIdle()
	return err
}

func (c Client) request(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	response, err := c.open(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	defer response.Close()
	data, err := io.ReadAll(io.LimitReader(response, MaxConfigSize+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, diagnostic.New("diagnostic.api.readResponse", "cannot read Mihomo API response")
	}
	if len(data) > MaxConfigSize {
		return nil, diagnostic.New("diagnostic.api.responseSize", "Mihomo API response exceeds 8 MiB")
	}
	return data, nil
}

func (c Client) Ping(ctx context.Context) error {
	_, err := c.Version(ctx)
	return err
}

func (c Client) Version(ctx context.Context) (string, error) {
	raw, err := c.request(ctx, http.MethodGet, "/version", nil)
	if err != nil {
		return "", err
	}
	var v struct {
		Version string `json:"version"`
	}
	if json.Unmarshal(raw, &v) != nil || v.Version == "" {
		return "", diagnostic.New("diagnostic.api.version", "local listener did not return a Mihomo version")
	}
	return v.Version, nil
}

func (c Client) Groups(ctx context.Context) ([]Group, error) {
	proxies, err := c.Proxies(ctx)
	if err != nil {
		return nil, err
	}
	return ProxyGroups(proxies), nil
}

func (c Client) Select(ctx context.Context, group, node string) error {
	groups, err := c.Groups(ctx)
	if err != nil {
		return err
	}
	found := false
	for _, g := range groups {
		if g.Name != group {
			continue
		}
		if g.Type != "Selector" {
			return diagnostic.New("diagnostic.api.automaticGroup", "this group is selected automatically by Mihomo")
		}
		for _, n := range g.All {
			if n == node {
				found = true
				break
			}
		}
	}
	if !found {
		return diagnostic.New("diagnostic.api.nodeUnavailable", "the group or node is no longer available")
	}
	payload, _ := json.Marshal(map[string]string{"name": node})
	_, err = c.request(ctx, http.MethodPut, "/proxies/"+url.PathEscape(group), payload)
	if err != nil {
		return err
	}
	groups, err = c.Groups(ctx)
	if err != nil {
		return diagnostic.New("diagnostic.api.selectConfirm", "node selection was accepted but could not be confirmed: %w", err)
	}
	for _, g := range groups {
		if g.Name == group && g.Now == node {
			return nil
		}
	}
	return diagnostic.New("diagnostic.api.selectUnapplied", "Mihomo did not apply the requested node selection")
}

type Configuration struct {
	Mode             string
	TUN              bool
	MixedPort        *int
	AllowLAN         *bool
	BindAddress      *string
	LANAllowedIPs    []string
	LANDisallowedIPs []string
}

// Mihomo serializes an empty source filter as either null or []. Keep both
// distinct from a missing key, which cannot confirm the live access policy.
type reportedPrefixes []string

func (p *reportedPrefixes) UnmarshalJSON(raw []byte) error {
	var values []string
	if err := json.Unmarshal(raw, &values); err != nil {
		return err
	}
	for _, value := range values {
		if _, err := netip.ParsePrefix(value); err != nil {
			return err
		}
	}
	if values == nil {
		values = []string{}
	}
	*p = values
	return nil
}

// ConfirmProxyPorts reads the core's bound listener ports. A disabled port
// must be reported explicitly as zero; a missing field cannot confirm it.
func (c Client) ConfirmProxyPorts(ctx context.Context, changes map[string]int) error {
	if len(changes) == 0 {
		return nil
	}
	raw, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return diagnostic.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	for key, want := range changes {
		var got *int
		if json.Unmarshal(fields[key], &got) != nil || got == nil || *got != want {
			return diagnostic.New("diagnostic.settings.portUnconfirmed", "Mihomo did not confirm %s = %d", key, want)
		}
	}
	return nil
}

// Configuration returns observed engine settings, never an optimistic copy of
// the most recent PATCH request.
func (c Client) Configuration(ctx context.Context) (Configuration, error) {
	raw, err := c.request(ctx, http.MethodGet, "/configs", nil)
	if err != nil {
		return Configuration{}, err
	}
	var cfg struct {
		Mode             string           `json:"mode"`
		MixedPort        *int             `json:"mixed-port"`
		AllowLAN         *bool            `json:"allow-lan"`
		BindAddress      *string          `json:"bind-address"`
		LANAllowedIPs    reportedPrefixes `json:"lan-allowed-ips"`
		LANDisallowedIPs reportedPrefixes `json:"lan-disallowed-ips"`
		TUN              *struct {
			Enable *bool `json:"enable"`
		} `json:"tun"`
	}
	if json.Unmarshal(raw, &cfg) != nil || !ValidMode(cfg.Mode) || cfg.TUN == nil || cfg.TUN.Enable == nil {
		return Configuration{}, diagnostic.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	if cfg.MixedPort != nil && (*cfg.MixedPort < 0 || *cfg.MixedPort > 65535) {
		return Configuration{}, diagnostic.New("diagnostic.api.configResponse", "invalid Mihomo runtime configuration response")
	}
	return Configuration{
		Mode: cfg.Mode, TUN: *cfg.TUN.Enable, MixedPort: cfg.MixedPort,
		AllowLAN: cfg.AllowLAN, BindAddress: cfg.BindAddress,
		LANAllowedIPs: cfg.LANAllowedIPs, LANDisallowedIPs: cfg.LANDisallowedIPs,
	}, nil
}

// Reload re-reads the -f path that the managed service was launched with.
// Updating current before this call keeps live and next-start inputs identical.
func (c Client) Reload(ctx context.Context) (replied bool, err error) {
	if err := ctx.Err(); err != nil {
		return true, err // No request was sent.
	}
	// Core-side parsing and provider loading continue after the caller goes
	// away. Wait for an answer even if the TUI cancels, then let the transaction
	// observe cancellation. A lost answer needs a process fence on rollback.
	const limit = 30 * time.Second
	cl := http.Client{}
	if c.HTTP != nil {
		cl = *c.HTTP
	}
	if cl.Timeout <= 0 {
		cl.Timeout = limit
	}
	c.HTTP = &cl
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), limit)
	defer cancel()
	response, err := c.open(ctx, http.MethodPut, "/configs?force=true", []byte("{}"))
	if err != nil {
		var status *apiHTTPError
		return errors.As(err, &status), err
	}
	_ = response.Close()
	return true, nil
}

func (c Client) SetMode(ctx context.Context, mode string) error {
	if !ValidMode(mode) {
		return diagnostic.New("diagnostic.api.mode", "Mihomo mode must be rule, global or direct")
	}
	payload, _ := json.Marshal(map[string]string{"mode": mode})
	if _, err := c.request(ctx, http.MethodPatch, "/configs", payload); err != nil {
		return err
	}
	cfg, err := c.Configuration(ctx)
	if err != nil {
		return diagnostic.New("diagnostic.api.modeConfirm", "mode update was accepted but could not be confirmed: %w", err)
	}
	if cfg.Mode != mode {
		return diagnostic.New("diagnostic.api.modeUnapplied", "Mihomo did not apply the requested mode")
	}
	return nil
}
