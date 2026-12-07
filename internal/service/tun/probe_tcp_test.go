package tun

import (
	"errors"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/diagnostic"
)

func TestUFWBlockMustMatchTheLocalTUNTCPListener(t *testing.T) {
	line := "[UFW BLOCK] IN=lc-test OUT= SRC=198.18.0.2 DST=198.18.0.1 LEN=60 PROTO=TCP SPT=10000 DPT=40000 SYN"
	ports := map[string]bool{"40000": true}
	check := func(log string) bool {
		return hasUFWBlock(log, "lc-test", "198.18.0.2", "198.18.0.1", ports)
	}
	if !check("another kernel message\n" + line) {
		t.Fatal("matching TUN block was ignored")
	}
	for _, tc := range []struct{ from, to string }{
		{"[UFW BLOCK]", "[UFW AUDIT]"},
		{"IN=lc-test", "IN=lc-test-other"},
		{"OUT=", "OUT=eth0"},
		{"SRC=198.18.0.2", "SRC=198.18.0.20"},
		{"DST=198.18.0.1", "DST=198.18.0.10"},
		{"PROTO=TCP", "PROTO=UDP"},
		{"DPT=40000", "DPT=40001"},
		{"SYN", "ACK"},
	} {
		t.Run(tc.to, func(t *testing.T) {
			if check(strings.Replace(line, tc.from, tc.to, 1)) {
				t.Fatalf("unrelated log matched after replacing %q with %q", tc.from, tc.to)
			}
		})
	}
}

func TestTUNTCPWarningBelongsToTheRunningClaim(t *testing.T) {
	l, n, r := tunFixture(t)
	ctx := t.Context()
	if err := l.Prepare(ctx); err != nil {
		t.Fatal(err)
	}
	populateTUN(n, r)
	if err := l.Ready(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.TCPWarning(); err != nil {
		t.Fatalf("unexpected warning before probing: %v", err)
	}
	for _, tc := range []struct {
		result tcpProbeResult
		code   string
	}{
		{tcpProbeUFW, "diagnostic.tun.ufwBlocked"},
		{tcpProbeFailed, "diagnostic.tun.tcpProbeFailed"},
	} {
		claim, old, err := l.claim()
		if err != nil {
			t.Fatal(err)
		}
		claim.TCPProbe = tc.result
		if err := l.save(claim, old); err != nil {
			t.Fatal(err)
		}
		var detail *diagnostic.Error
		if !errors.As(l.TCPWarning(), &detail) || detail.Code != tc.code || !strings.Contains(detail.Error(), r.Device) {
			t.Fatalf("wrong warning for %q: %v", tc.result, detail)
		}
	}
	other := l
	other.InstanceID = strings.Repeat("e", 24)
	if err := other.TCPWarning(); err != nil {
		t.Fatalf("another instance observed the warning: %v", err)
	}
	if err := l.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if err := l.TCPWarning(); err != nil {
		t.Fatalf("warning survived cleanup: %v", err)
	}
}
