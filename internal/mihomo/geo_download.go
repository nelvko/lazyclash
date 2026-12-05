package mihomo

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/nelvko/lazyclash/internal/diagnostic"
	"github.com/nelvko/lazyclash/internal/downloadnet"
	"github.com/oschwald/maxminddb-golang"
	"golang.org/x/sys/unix"
	"google.golang.org/protobuf/encoding/protowire"
)

const maxDefaultGeoSize = 64 << 20

// DownloadDefaultGeo verifies an official asset in a private staging directory.
// Publishing these bytes in a service-writable runtime is the caller's transaction.
func DownloadDefaultGeo(ctx context.Context, kind, dest string, cfg downloadnet.Config, progress func(Progress)) error {
	asset, ok := defaultGeoAsset(kind)
	if !ok {
		return diagnostic.New("diagnostic.geo.seedKind", "unsupported default GEO asset")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	client, err := downloadnet.NewClient(cfg, 5*time.Minute)
	if err != nil {
		return err
	}
	defer client.CloseIdleConnections()
	official := geoRelease + asset.upstream
	label := asset.Filename
	report := func(p Progress) {
		if progress != nil {
			progress(p)
		}
	}
	report(Progress{Stage: "geodata", Detail: label})
	sumResponse, err := fetchGeo(ctx, client, cfg, official+".sha256sum")
	if err != nil {
		return err
	}
	const maxChecksum = 512
	sum, err := io.ReadAll(io.LimitReader(sumResponse.Body, maxChecksum+1))
	sumResponse.Body.Close()
	if err != nil {
		return downloadnet.Failure(ctx, "GEO data download", err)
	}
	fields := strings.Fields(string(sum))
	if len(sum) > maxChecksum || len(fields) != 2 || fields[1] != asset.upstream {
		return diagnostic.New("diagnostic.geo.seedChecksum", "invalid official GEO checksum file")
	}
	want, err := hex.DecodeString(fields[0])
	if err != nil || len(want) != sha256.Size {
		return diagnostic.New("diagnostic.geo.seedChecksum", "invalid official GEO checksum file")
	}

	resp, err := fetchGeo(ctx, client, cfg, official)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxDefaultGeoSize {
		return diagnostic.New("diagnostic.geo.seedSize", "default GEO file exceeds 64 MiB")
	}
	file, err := os.CreateTemp(filepath.Dir(dest), ".geo-download-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	defer file.Close()
	h := sha256.New()
	start := time.Now()
	total := max(resp.ContentLength, 0)
	writer := &downloadWriter{writer: io.MultiWriter(file, h), report: report, stage: "geodata", detail: label, total: total, started: start, last: start}
	n, err := io.Copy(writer, io.LimitReader(resp.Body, maxDefaultGeoSize+1))
	report(Progress{Stage: "geodata", Detail: label, Downloaded: n, Total: total, BytesPerSecond: float64(n) / time.Since(start).Seconds()})
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return downloadnet.Failure(ctx, "GEO data download", err)
	}
	if n > maxDefaultGeoSize {
		return diagnostic.New("diagnostic.geo.seedSize", "default GEO file exceeds 64 MiB")
	}
	if !bytes.Equal(want, h.Sum(nil)) {
		return diagnostic.New("diagnostic.geo.seedMismatch", "downloaded GEO data differs from the official checksum")
	}
	if err := file.Sync(); err != nil {
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	if err := ValidateDefaultGeo(ctx, kind, file.Name()); err != nil {
		return err
	}
	// No replace: a concurrent writer may have filled this destination.
	if err := os.Link(file.Name(), dest); err != nil {
		return err
	}
	return nil
}

func fetchGeo(ctx context.Context, client *http.Client, cfg downloadnet.Config, official string) (*http.Response, error) {
	source, err := cfg.URL(official)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, diagnostic.New("diagnostic.geo.seedRequest", "cannot construct GEO asset request")
	}
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		return nil, downloadnet.Failure(ctx, "GEO data download", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, downloadnet.HTTPError("GEO data download", resp.StatusCode)
	}
	return resp, nil
}

// ValidateDefaultGeo does not reach the network. Validate a bounded, stable
// copy of the file, not a memory mapping that the running core could truncate.
func ValidateDefaultGeo(ctx context.Context, kind, filename string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, ok := defaultGeoAsset(kind); !ok {
		return diagnostic.New("diagnostic.geo.seedKind", "unsupported default GEO asset")
	}
	f, err := os.OpenFile(filename, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || !info.Mode().IsRegular() || stat.Nlink != 1 {
		return diagnostic.New("diagnostic.geo.file", "GEO assets must be regular files without links")
	}
	if info.Size() > maxDefaultGeoSize {
		return diagnostic.New("diagnostic.geo.seedSize", "default GEO file exceeds 64 MiB")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxDefaultGeoSize+1))
	if err != nil {
		return err
	}
	if len(raw) > maxDefaultGeoSize {
		return diagnostic.New("diagnostic.geo.seedSize", "default GEO file exceeds 64 MiB")
	}
	switch kind {
	case "mmdb":
		if !ValidGeoMMDB(ctx, kind, raw) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return diagnostic.New("diagnostic.geo.seedCountry", "invalid default GEO country database")
		}
	case "asn":
		if !ValidGeoMMDB(ctx, kind, raw) {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return diagnostic.New("diagnostic.geo.seedASN", "invalid default ASN database")
		}
	case "geoip", "geosite":
		valid := validDefaultGeoDAT(ctx, kind, raw)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if !valid {
			if kind == "geoip" {
				return diagnostic.New("diagnostic.geo.seedIP", "invalid default GeoIP database or missing CN networks")
			}
			return diagnostic.New("diagnostic.geo.seedSite", "invalid default GeoSite database or missing CN domains")
		}
	}
	return ctx.Err()
}

// ValidGeoMMDB checks that a network yields data Mihomo can use for the
// requested role. Country/City databases may contain networks without a country.
func ValidGeoMMDB(ctx context.Context, kind string, raw []byte) bool {
	db, err := maxminddb.FromBytes(raw)
	if err != nil {
		return false
	}
	defer db.Close()
	// The official Meta-geoip0 can have empty description metadata, which
	// maxminddb.Verify rejects. Use the same record layouts as Mihomo's readers.
	typ := db.Metadata.DatabaseType
	asn := typ == "GeoLite2-ASN" || typ == "DBIP-ASN-Lite (compat=GeoLite2-ASN)" || typ == "ipinfo generic_asn_free.mmdb"
	if (kind != "mmdb" && kind != "asn") || (kind == "asn") != asn {
		return false
	}
	networks := db.Networks(maxminddb.SkipAliasedNetworks)
	for ctx.Err() == nil && networks.Next() {
		var record any
		if _, err := networks.Network(&record); err != nil {
			return false
		}
		if usableMMDBRecord(typ, record) {
			return true
		}
	}
	return false
}

func usableMMDBRecord(typ string, record any) bool {
	fields, _ := record.(map[string]any)
	switch typ {
	case "GeoLite2-ASN", "DBIP-ASN-Lite (compat=GeoLite2-ASN)":
		number, ok := fields["autonomous_system_number"].(uint64)
		return ok && number <= math.MaxUint32
	case "ipinfo generic_asn_free.mmdb":
		value, _ := fields["asn"].(string)
		id, ok := strings.CutPrefix(value, "AS")
		_, err := strconv.ParseUint(id, 10, 32)
		return ok && err == nil
	case "sing-geoip":
		code, _ := record.(string)
		return code != ""
	case "Meta-geoip0":
		switch value := record.(type) {
		case string:
			return value != ""
		case []any:
			for _, code := range value {
				if str, ok := code.(string); !ok || str == "" {
					return false
				}
			}
			return len(value) > 0
		}
		return false
	default: // Mihomo reads every other database as a MaxMind country record.
		country, _ := fields["country"].(map[string]any)
		code, _ := country["iso_code"].(string)
		return code != ""
	}
}

// The two list types have the same entry and country-code fields. Distinguish
// them by the nested records: GeoSite stores domains and GeoIP stores CIDRs.
func validDefaultGeoDAT(ctx context.Context, kind string, raw []byte) bool {
	return validGeoDAT(ctx, kind, raw, true)
}

// ValidGeoDAT checks a possibly interrupted update of a custom database.
// Its lists need not include the official sources' CN list.
func ValidGeoDAT(ctx context.Context, kind string, raw []byte) bool {
	return validGeoDAT(ctx, kind, raw, false)
}

func validGeoDAT(ctx context.Context, kind string, raw []byte, requireCN bool) bool {
	found := false
	valid := walkGeoBytes(raw, func(tag protowire.Number, entry []byte) bool {
		if ctx.Err() != nil {
			return false
		}
		if tag != 1 {
			return true
		}
		var cn, hasRecord bool
		valid := walkGeoBytes(entry, func(tag protowire.Number, value []byte) bool {
			switch tag {
			case 1:
				cn = bytes.EqualFold(value, []byte("cn"))
			case 2:
				if kind == "geoip" {
					if !validGeoCIDR(value) {
						return false
					}
					hasRecord = true
					return true
				}
				if requireCN {
					if !validGeoDomain(value) {
						return false
					}
					hasRecord = true
					return true
				}
				return walkGeoBytes(value, func(tag protowire.Number, domain []byte) bool {
					if tag == 2 && len(domain) != 0 && utf8.Valid(domain) {
						hasRecord = true
					}
					return true
				})
			}
			return true
		})
		found = found || (cn || !requireCN) && hasRecord
		return valid
	})
	return valid && found
}

// GeoSite Domain stores a matcher type and its UTF-8 pattern. The default
// protobuf enum is Plain; Mihomo compiles Regex with Go's regexp package.
func validGeoDomain(raw []byte) bool {
	var matcher uint64
	var pattern []byte
	for len(raw) > 0 {
		tag, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return false
		}
		raw = raw[n:]
		switch tag {
		case 1:
			if typ != protowire.VarintType {
				return false
			}
			matcher, n = protowire.ConsumeVarint(raw)
		case 2:
			if typ != protowire.BytesType {
				return false
			}
			pattern, n = protowire.ConsumeBytes(raw)
		default:
			n = protowire.ConsumeFieldValue(tag, typ, raw)
		}
		if n < 0 {
			return false
		}
		raw = raw[n:]
	}
	if len(pattern) == 0 || !utf8.Valid(pattern) {
		return false
	}
	switch matcher {
	case 0, 2, 3:
		return true
	case 1:
		_, err := regexp.Compile(string(pattern))
		return err == nil
	default:
		return false
	}
}

// CIDR.ip is 4 or 16 bytes; CIDR.prefix is a uint32, defaulting to zero.
func validGeoCIDR(raw []byte) bool {
	var size int
	var prefix uint64
	for len(raw) > 0 {
		tag, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return false
		}
		raw = raw[n:]
		switch tag {
		case 1:
			if typ != protowire.BytesType {
				return false
			}
			var ip []byte
			ip, n = protowire.ConsumeBytes(raw)
			size = len(ip)
		case 2:
			if typ != protowire.VarintType {
				return false
			}
			prefix, n = protowire.ConsumeVarint(raw)
		default:
			n = protowire.ConsumeFieldValue(tag, typ, raw)
		}
		if n < 0 {
			return false
		}
		raw = raw[n:]
	}
	return (size == net.IPv4len || size == net.IPv6len) && prefix <= uint64(size*8)
}

// Visit length-delimited fields and verify every protobuf field boundary.
func walkGeoBytes(raw []byte, visit func(protowire.Number, []byte) bool) bool {
	for len(raw) > 0 {
		tag, typ, n := protowire.ConsumeTag(raw)
		if n < 0 {
			return false
		}
		raw = raw[n:]
		if typ == protowire.BytesType {
			var value []byte
			value, n = protowire.ConsumeBytes(raw)
			if n < 0 || !visit(tag, value) {
				return false
			}
		} else {
			n = protowire.ConsumeFieldValue(tag, typ, raw)
			if n < 0 {
				return false
			}
		}
		raw = raw[n:]
	}
	return true
}
