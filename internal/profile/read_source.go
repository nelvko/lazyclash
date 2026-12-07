package profile

import (
	"context"
	"io"
	"net/http"
	"path/filepath"
	"time"

	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/store"
)

type Source struct {
	Raw     []byte
	Headers http.Header
}

// ReadSource reads a local file or fetches a subscription without using ambient proxy settings.
func ReadSource(ctx context.Context, source, userAgent string, httpClient *http.Client) (Source, error) {
	if IsRemoteSource(source) {
		req, err := http.NewRequestWithContext(ctx, "GET", source, nil)
		if err != nil {
			return Source{}, diagnostic.New("diagnostic.source.invalidURL", "invalid subscription URL")
		}
		if userAgent == "" {
			userAgent = "lazyclash/" + buildinfo.Version + " (clash.meta)"
		}
		req.Header.Set("User-Agent", userAgent)
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil
		defer tr.CloseIdleConnections()
		client := &http.Client{Timeout: 45 * time.Second, Transport: tr}
		if httpClient != nil {
			copied := *httpClient
			client = &copied
		}
		client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
			next.Header.Del("Referer")
			if len(via) >= 10 {
				return diagnostic.New("diagnostic.source.redirectLimit", "too many subscription redirects")
			}
			if via[0].URL.Scheme == "https" && next.URL.Scheme != "https" {
				return diagnostic.New("diagnostic.source.httpsDowngrade", "subscription redirect would downgrade HTTPS")
			}
			return nil
		}
		resp, err := client.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return Source{}, ctx.Err()
			}
			return Source{}, diagnostic.New("diagnostic.source.download", "subscription download failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return Source{}, diagnostic.New("diagnostic.source.http", "subscription download failed (HTTP %d)", resp.StatusCode)
		}
		raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxDocumentSize+1))
		if err != nil {
			if ctx.Err() != nil {
				return Source{}, ctx.Err()
			}
			return Source{}, diagnostic.New("diagnostic.source.readResponse", "subscription download failed while reading the response")
		}
		if len(raw) > MaxDocumentSize {
			return Source{}, diagnostic.New("diagnostic.source.size", "subscription download failed: response exceeds 8 MiB")
		}
		return Source{Raw: raw, Headers: resp.Header.Clone()}, nil
	}
	if !filepath.IsAbs(source) {
		return Source{}, diagnostic.New("diagnostic.source.address", "subscription source must be an HTTP(S) URL or absolute file path")
	}
	raw, err := store.Read(source)
	if err != nil {
		return Source{}, diagnostic.New("diagnostic.source.readFile", "cannot read subscription file")
	}
	return Source{Raw: raw}, nil
}
