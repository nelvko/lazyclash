package mihomo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/nelvko/lazyclash/internal/testfixture"
)

func TestDownloadDefaultGeoVerifiesBeforePublishing(t *testing.T) {
	for _, fixture := range []struct {
		kind, asset, local string
		data               []byte
	}{
		{"mmdb", "geoip.metadb", "geoip.metadb", testfixture.CountryMMDB()},
		{"geosite", "geosite.dat", "GeoSite.dat", testfixture.GeoSite()},
		{"geoip", "geoip.dat", "GeoIP.dat", testfixture.GeoIP()},
		{"asn", "GeoLite2-ASN.mmdb", "ASN.mmdb", testfixture.ASNMMDB()},
	} {
		t.Run(fixture.kind, func(t *testing.T) {
			var requests []string
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				requests = append(requests, r.URL.Path)
				if strings.HasSuffix(r.URL.Path, ".sha256sum") {
					fmt.Fprintf(w, "%x  %s\n", sha256.Sum256(fixture.data), fixture.asset)
				} else {
					w.Write(fixture.data)
				}
			}))
			defer server.Close()
			dest := filepath.Join(t.TempDir(), fixture.local)
			cfg := downloadnet.Config{Method: downloadnet.MethodAccelerated, Prefix: server.URL}
			var last Progress
			if err := DownloadDefaultGeo(t.Context(), fixture.kind, dest, cfg, func(p Progress) {
				if p.Stage != "geodata" || p.Detail != fixture.local {
					t.Fatalf("unexpected progress: %+v", p)
				}
				last = p
			}); err != nil {
				t.Fatal(err)
			}
			if last.Downloaded != int64(len(fixture.data)) || last.Total != last.Downloaded {
				t.Fatalf("incorrect progress: %+v", last)
			}
			path := "/" + geoRelease + fixture.asset
			if !slices.Equal(requests, []string{path + ".sha256sum", path}) {
				t.Fatalf("wrong accelerator routing: %q", requests)
			}
			data, err := os.ReadFile(dest)
			if err != nil || !bytes.Equal(data, fixture.data) {
				t.Fatalf("published bytes: %v", err)
			}
			if err := ValidateDefaultGeo(t.Context(), fixture.kind, dest); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestDownloadDefaultGeoFailureKeepsDestination(t *testing.T) {
	valid := testfixture.GeoSite()
	for _, tc := range []struct {
		name   string
		sum    string
		data   []byte
		cancel bool
	}{
		{"wrong asset name", fmt.Sprintf("%x  geoip.dat\n", sha256.Sum256(valid)), valid, false},
		{"hash mismatch", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256([]byte("other"))), valid, false},
		{"invalid protobuf", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256([]byte("INVALID"))), []byte("INVALID"), false},
		{"truncated transfer", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256(valid)), valid, false},
		{"canceled transfer", fmt.Sprintf("%x  geosite.dat\n", sha256.Sum256(valid)), valid, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, ".sha256sum") {
					fmt.Fprint(w, tc.sum)
				} else if tc.name == "truncated transfer" {
					w.Header().Set("Content-Length", fmt.Sprint(len(valid)))
					w.Write(valid[:1])
				} else if tc.cancel {
					w.Write(tc.data[:1])
					w.(http.Flusher).Flush()
					cancel()
					<-r.Context().Done()
				} else {
					w.Write(tc.data)
				}
			}))
			defer server.Close()
			dir := t.TempDir()
			dest := filepath.Join(dir, "GeoSite.dat")
			if err := os.WriteFile(dest, []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
			var last Progress
			err := DownloadDefaultGeo(ctx, "geosite", dest, downloadnet.Config{Method: downloadnet.MethodAccelerated, Prefix: server.URL}, func(p Progress) { last = p })
			if tc.name == "truncated transfer" && (last.Downloaded != 1 || last.Total != int64(len(valid))) {
				t.Fatalf("lost final interrupted byte count: %+v", last)
			}
			if err == nil || tc.cancel && !errors.Is(err, context.Canceled) {
				t.Fatalf("expected failure, got %v", err)
			}
			left, err := os.ReadDir(dir)
			if err != nil || len(left) != 1 {
				t.Fatalf("staging files leaked: %v %v", left, err)
			}
			raw, err := os.ReadFile(dest)
			if err != nil || string(raw) != "previous" {
				t.Fatal("changed the previous file")
			}
		})
	}
}

func TestValidateDefaultGeoRejectsWrongFamilyAndCorruption(t *testing.T) {
	for _, tc := range []struct {
		kind string
		raw  []byte
	}{
		{"geosite", testfixture.GeoIP()},
		{"geosite", append(testfixture.GeoSite(), 0x0a, 0x80)},
		{"geosite", bytes.ReplaceAll(testfixture.GeoSite(), []byte("CN"), []byte("US"))},
		{"geoip", testfixture.GeoSite()},
		{"geoip", append(testfixture.GeoIP(), 0x0a, 0x80)},
		{"geoip", bytes.ReplaceAll(testfixture.GeoIP(), []byte("CN"), []byte("US"))},
		{"geoip", bytes.ReplaceAll(testfixture.GeoIP(), []byte{0x10, 8}, []byte{0x10, 33})},
		{"asn", testfixture.CountryMMDB()},
		{"asn", testfixture.GeoIP()},
		{"mmdb", testfixture.ASNMMDB()},
	} {
		path := filepath.Join(t.TempDir(), "db")
		if err := os.WriteFile(path, tc.raw, 0600); err != nil {
			t.Fatal(err)
		}
		if err := ValidateDefaultGeo(t.Context(), tc.kind, path); err == nil {
			t.Fatalf("%s accepted wrong, truncated, or unusable database", tc.kind)
		}
	}
}
