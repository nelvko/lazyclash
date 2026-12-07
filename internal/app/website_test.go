package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"testing"

	"github.com/nelvko/lazyclash/internal/netprobe"
	"github.com/nelvko/lazyclash/internal/preferences"
)

func TestWebsiteTargetsUseConfiguredProxy(t *testing.T) {
	a, svc := installedApp(t)
	settings := availableSettings(t)
	plan, err := a.PrepareRuntimeSettings(t.Context(), settings)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyRuntimeSettings(t.Context(), plan); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", settings.MixedPort))
	if err != nil {
		t.Fatal(err)
	}
	requests := make(chan string, 4)
	proxy := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Method + " " + r.Host
		w.WriteHeader(http.StatusProxyAuthRequired)
	})}
	go proxy.Serve(listener)
	t.Cleanup(func() { proxy.Close() })
	t.Setenv("NO_PROXY", "*")
	svc.active = true
	serveConfigReadback(a, fmt.Sprintf(`{"mixed-port":%d}`, settings.MixedPort))
	sites := append(preferences.DefaultWebsites(), preferences.Website{URL: "example.net:8443/health"}, preferences.Website{URL: "http://example.net/health"})
	wantRequests := []string{"CONNECT github.com:443", "CONNECT www.google.com:443", "CONNECT www.cloudflare.com:443", "CONNECT example.net:8443", "GET example.net"}
	for i, site := range sites {
		if result, err := a.TestWebsite(t.Context(), site); err == nil || errors.Is(err, context.DeadlineExceeded) || result != (netprobe.WebsiteResult{}) {
			t.Fatalf("proxy rejection should fail the website test: result=%+v err=%v", result, err)
		}
		select {
		case request := <-requests:
			if request != wantRequests[i] {
				t.Fatal(request)
			}
		default:
			t.Fatalf("no proxy request for %s", site.Name)
		}
	}
	if _, err := a.TestWebsite(t.Context(), preferences.Website{URL: "file:///private"}); err == nil || len(requests) != 0 {
		t.Fatal("expected invalid target to be rejected before sending requests")
	}
}
