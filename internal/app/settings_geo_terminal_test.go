package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/nelvko/lazyclash/internal/testfixture"
)

func TestTerminalSettingsPublishPortPreferenceAndValidatedGeoTogether(t *testing.T) {
	for _, scenario := range []string{"commit", "interrupted-before-commit"} {
		t.Run(scenario, func(t *testing.T) {
			a, svc := installedApp(t)
			ctx := t.Context()
			if err := a.saveTerminalDefaultLocked(ctx, true); err != nil {
				t.Fatal(err)
			}
			m, old, err := a.load()
			if err != nil {
				t.Fatal(err)
			}
			_, _, live := a.paths()
			db := filepath.Join(live, "GeoSite.dat")
			original := testfixture.GeoSite()
			replacement := bytes.ReplaceAll(original, []byte("example.com"), []byte("example.net"))
			write(t, db, original)
			a.Validate = func(_ context.Context, _, _, dir string) error {
				return os.WriteFile(filepath.Join(dir, "GeoSite.dat"), replacement, 0600)
			}
			svc.active = true
			current := manifestSettings(m)
			next := current
			next.MixedPort = availableSettings(t).MixedPort
			serveConfigReadback(a, fmt.Sprintf(`{"mixed-port":%d}`, next.MixedPort))
			plan, err := a.PrepareRuntimeSettingsEdit(ctx, current, next)
			if err != nil || !plan.RestartRequired {
				t.Fatalf("missing GeoData restart in reviewed settings: restart=%v err=%v", plan.RestartRequired, err)
			}
			journal := filepath.Join(a.Home, "apply-pending.json")
			wantPort, wantDefault, wantDB := next.MixedPort, false, replacement
			if scenario == "commit" {
				result, err := a.ApplyTerminalSettings(ctx, plan, true, false)
				if err != nil || !result.Changed || !result.Restarted || result.Settings.MixedPort != next.MixedPort {
					t.Fatalf("combined terminal save: %+v, err=%v", result, err)
				}
			} else {
				// Capture a real journal after installing the new port and database.
				interrupted := errors.New("management process interrupted")
				svc.actionHook = func(_ context.Context, action string) error {
					if action == "restart" {
						panic(interrupted)
					}
					return nil
				}
				func() {
					defer func() {
						if recover() != interrupted {
							t.Fatal("did not reach the cold restart")
						}
					}()
					_, _ = a.ApplyTerminalSettings(ctx, plan, true, false)
				}()
				svc.actionHook = nil
				var p pending
				if err := json.Unmarshal(read(t, journal), &p); err != nil || p.Geo == nil || !p.Geo.Ready || p.Geo.Committed ||
					p.PreviousTerminalDefault == nil || !*p.PreviousTerminalDefault {
					t.Fatalf("missing GEO or terminal preference rollback record: %v", err)
				}
				m, generation, err := a.load()
				if err != nil || generation != p.New || m.Port != next.MixedPort || !bytes.Equal(read(t, db), replacement) {
					t.Fatalf("interruption did not preserve the candidate state: generation=%s err=%v", generation, err)
				}
				// Reproduce SIGKILL after the preference write but before the
				// transaction's commit marker. A shell must still see the old value.
				if err := a.saveTerminalDefaultLocked(ctx, false); err != nil {
					t.Fatal(err)
				}
				if a.TerminalDefaultNamespace(ctx) == "" {
					t.Fatal("a new terminal adopted the pending preference")
				}
				if _, err := a.Snapshot(ctx); err != nil {
					t.Fatal(err)
				}
				wantPort, wantDefault, wantDB = current.MixedPort, true, original
			}
			m, generation, err := a.load()
			if err != nil || m.Port != wantPort || (generation == old) != (scenario == "interrupted-before-commit") ||
				!svc.active || !bytes.Equal(read(t, db), wantDB) {
				t.Fatalf("port, GeoData, or service state diverged: port=%d generation=%q active=%v err=%v", m.Port, generation, svc.active, err)
			}
			prefs, err := a.ReadPreferences(ctx)
			if err != nil || prefs.TerminalDefault != wantDefault {
				t.Fatalf("new terminal default=%v, want %v, err=%v", prefs.TerminalDefault, wantDefault, err)
			}
			assertMissing(t, journal)
		})
	}
}
