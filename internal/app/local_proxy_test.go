package app

import (
	"fmt"
	"testing"
)

func TestRunningLoopbackPortUsesLiveBindingAndFilters(t *testing.T) {
	const local = `,"allow-lan":false,"bind-address":"192.0.2.10"`
	const external = `,"allow-lan":true,"bind-address":"192.0.2.10"`
	const permit = `,"lan-allowed-ips":["127.0.0.0/8"],"lan-disallowed-ips":null`
	const port = 18789
	for _, tc := range []struct {
		name, fields      string
		terminal, desktop int
	}{
		{"older response", "", port, -1},
		{"source filters missing", local, port, -1},
		{"deny filter missing", local + `,"lan-allowed-ips":["127.0.0.0/8"]`, port, -1},
		{"allow-lan false ignores external bind address", local + permit, port, port},
		{"live external binding", external + permit, 0, 0},
		{"live allow excludes loopback", local + `,"lan-allowed-ips":["192.0.2.0/24"],"lan-disallowed-ips":[]`, 0, 0},
		{"live deny overrides allow", local + `,"lan-allowed-ips":["127.0.0.0/8"],"lan-disallowed-ips":["127.0.0.1/32"]`, 0, 0},
		{"null allow excludes loopback", local + `,"lan-allowed-ips":null,"lan-disallowed-ips":null`, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, svc := installedApp(t)
			svc.active = true
			serveConfigReadback(a, fmt.Sprintf(`{"mode":"rule","tun":{"enable":false},"mixed-port":%d%s}`, port, tc.fields))
			m, _, err := a.load()
			if err != nil {
				t.Fatal(err)
			}
			cfg, err := a.client(m, 0).Configuration(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			if shell, desktop := manifestSettings(m).observedLoopbackPorts(cfg); shell != tc.terminal || desktop != tc.desktop {
				t.Fatalf("observed shell=%d desktop=%d, want %d and %d", shell, desktop, tc.terminal, tc.desktop)
			}
			for _, check := range []struct {
				requireLive bool
				want        int
			}{{false, tc.terminal}, {true, max(0, tc.desktop)}} {
				got, err := a.runningLoopbackPortLocked(t.Context(), check.requireLive)
				if got != check.want || (err != nil) != (check.want == 0) {
					t.Fatalf("live policy required=%t: port=%d error=%v", check.requireLive, got, err)
				}
			}
		})
	}
}
