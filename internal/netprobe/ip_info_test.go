package netprobe

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestFetchIPInfoValidatesResponse(t *testing.T) {
	for _, tc := range []struct {
		name string
		code int
		body string
		want IPInfo
	}{
		{"full", 200, `{"success":true,"ip":"203.0.113.7","country":"Japan","city":"Tokyo","region":"Tokyo","connection":{"asn":64500,"isp":"Example ISP","org":"Example"},"timezone":{"id":"Asia/Tokyo"}}`,
			IPInfo{IP: "203.0.113.7", Country: "Japan", City: "Tokyo", Region: "Tokyo", ISP: "Example ISP", ASN: "AS64500"}},
		{"partial IPv6", 200, `{"success":true,"ip":"2001:db8::1","region":"\u001b[2Jprivate"}`, IPInfo{IP: "2001:db8::1"}},
		{"rate limited", 429, "private", IPInfo{}},
		{"provider error", 200, `{"success":false,"ip":"203.0.113.7","message":"private"}`, IPInfo{}},
		{"invalid IP", 200, `{"success":true,"ip":"private"}`, IPInfo{}},
		{"broken JSON", 200, `{"success":true`, IPInfo{}},
		{"oversized", 200, `{"success":true,"ip":"203.0.113.7"}` + strings.Repeat(" ", 16<<10), IPInfo{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.code, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}
			info, err := LookupIPInfo(t.Context(), client)
			if info != tc.want || (err == nil) != (tc.want.IP != "") || err != nil && strings.Contains(err.Error(), "private") {
				t.Fatalf("got %+v, err %v", info, err)
			}
		})
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
