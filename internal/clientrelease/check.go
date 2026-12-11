// Package clientrelease reads public release metadata for the LazyClash
// client. It does not select package assets or install anything.
package clientrelease

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
)

const (
	endpoint       = "https://api.github.com/repos/nelvko/lazyclash/releases/latest"
	releasePage    = "https://github.com/nelvko/lazyclash/releases/tag/"
	checkTimeout   = 8 * time.Second
	maxResponse    = 1 << 20
	maxNoteLines   = 8
	maxNoteRunes   = 560
	maxVersionSize = 80
)

type Status uint8

const (
	Unavailable Status = iota
	NoStableRelease
	RateLimited
	Malformed
	NotComparable
	Current
	Ahead
	Newer
)

type Result struct {
	Status Status
	Latest string
	Notes  string
	URL    string
}

// Check queries the official, public GitHub repository without credentials. Use
// the existing environment-proxy transport, never Mihomo's selected network
// settings. Do not follow redirects to another endpoint.
func Check(ctx context.Context, current string) Result {
	if stableParts(current) == nil {
		return Result{Status: NotComparable}
	}
	client, err := download.NewClient(download.Config{Method: download.MethodEnvironment}, checkTimeout)
	if err != nil {
		return Result{Status: Unavailable}
	}
	defer client.CloseIdleConnections()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return check(ctx, current, client)
}

func check(ctx context.Context, current string, client *http.Client) Result {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return Result{Status: Unavailable}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "lazyclash")
	resp, err := client.Do(req)
	if err != nil {
		return Result{Status: Unavailable}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		return Result{Status: NoStableRelease}
	case http.StatusTooManyRequests:
		return Result{Status: RateLimited}
	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" {
			return Result{Status: RateLimited}
		}
		return Result{Status: Unavailable}
	case http.StatusOK:
	default:
		return Result{Status: Unavailable}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return Result{Status: Unavailable}
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if len(body) > maxResponse || json.Unmarshal(body, &release) != nil || release.Draft || release.Prerelease {
		return Result{Status: Malformed}
	}
	switch compareStable(current, release.Tag) {
	case NotComparable:
		return Result{Status: Malformed}
	case Newer:
		return Result{Status: Newer, Latest: release.Tag, Notes: shortNotes(release.Body),
			URL: releasePage + url.PathEscape(release.Tag)}
	case Ahead:
		return Result{Status: Ahead}
	default:
		return Result{Status: Current}
	}
}

// The stable subset of SemVer: the three mandatory numeric components and
// optional build metadata (ignored for precedence). Reject prereleases,
// shortened versions, and numeric leading zeroes. An optional v is a tag
// convention, not part of the version.
var stableVersion = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?$`)

func stableParts(version string) []string {
	if len(version) > maxVersionSize {
		return nil
	}
	return stableVersion.FindStringSubmatch(version)
}

func compareStable(current, latest string) Status {
	local, remote := stableParts(current), stableParts(latest)
	if local == nil || remote == nil {
		return NotComparable
	}
	for i := 1; i <= 3; i++ {
		a, b := local[i], remote[i]
		order := cmp.Compare(len(a), len(b))
		if order == 0 {
			order = cmp.Compare(a, b)
		}
		switch order {
		case -1:
			return Newer
		case 1:
			return Ahead
		}
	}
	return Current
}

// Do not interpret Markdown or allow release metadata to emit terminal
// escapes, control characters, bidi overrides, or invisible format controls.
func shortNotes(body string) string {
	body = ansi.Strip(strings.ReplaceAll(body, "\r\n", "\n"))
	body = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r == '\n':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		}
		return r
	}, body)
	lines := make([]string, 0, maxNoteLines)
	count := 0
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(lines) == maxNoteLines {
			return strings.Join(lines, "\n") + "…"
		}
		for i := range line {
			if count == maxNoteRunes {
				lines = append(lines, strings.TrimRightFunc(line[:i], unicode.IsSpace)+"…")
				return strings.Join(lines, "\n")
			}
			count++
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
