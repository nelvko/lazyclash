package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func TestFangHelpUsesRealCommandMetadataWithoutRunningHandlers(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CLICOLOR_FORCE", "1") // Even forcing color must not decorate a pipe.
	t.Setenv("NO_COLOR", "")
	for _, args := range [][]string{{"-h"}, {"--help"}, {"help"}, {"inspect", "-h"}, {"help", "check"}} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "not-created")
			root := newCommand(home, "", args)
			root.Version = "application-owned-version"
			root.AddGroup(&cobra.Group{ID: "fixture", Title: "Fixture section"})
			root.PersistentFlags().String("fixture-root", "", "Shared fixture flag")
			ran := false
			target := &cobra.Command{
				Use: "inspect", Short: "Fixture description", Aliases: []string{"check"}, GroupID: "fixture",
				PreRun: func(*cobra.Command, []string) { ran = true },
				Run:    func(*cobra.Command, []string) { ran = true },
			}
			target.Flags().String("fixture-leaf", "", "Leaf fixture flag")
			root.AddCommand(target)
			count := len(root.Commands())
			var out, stderr bytes.Buffer
			root.SetOut(&out)
			root.SetErr(&stderr)
			if err := root.ExecuteContext(context.Background()); err != nil {
				t.Fatal(err)
			}
			text := out.String()
			if ran || stderr.Len() != 0 || strings.Contains(text, "\x1b") ||
				!strings.Contains(text, "USAGE") || !strings.Contains(text, "--fixture-root") ||
				!strings.Contains(text, "Fixture description") || !strings.Contains(text, "--lang") {
				t.Fatalf("invalid help from real command tree: stdout=%q stderr=%q executed=%v", text, stderr.String(), ran)
			}
			switch args[len(args)-1] {
			case "check":
				if !strings.Contains(text, "lazyclash inspect") || !strings.Contains(text, "--fixture-leaf") {
					t.Fatalf("alias did not resolve to the actual leaf: %q", text)
				}
			default:
				if len(args) == 1 && !strings.Contains(text, "FIXTURE SECTION") {
					t.Fatalf("registered command group was not rendered: %q", text)
				}
			}
			if len(root.Commands()) != count || root.Version != "application-owned-version" {
				t.Fatal("Fang modified the application's command tree or version")
			}
			if _, err := os.Stat(home); !os.IsNotExist(err) {
				t.Fatal("help initialized the instance", err)
			}
		})
	}
}

func TestFangKeepsMachineOutputAndErrorsOutsideHelp(t *testing.T) {
	t.Setenv("CLICOLOR_FORCE", "1")
	t.Setenv("TERM", "xterm-256color")
	for _, language := range []string{"en", "zh-Hans"} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
		t.Setenv("XDG_DATA_HOME", filepath.Join(home, "data"))
		out, stderr, err := localizedInstanceCLI(t, home, "--lang", language, "status", "--json")
		if err != nil || stderr != "" || !json.Valid([]byte(out)) || strings.Contains(out, "\x1b") {
			t.Fatalf("status JSON changed: stdout=%q stderr=%q err=%v", out, stderr, err)
		}
		out, stderr, err = localizedInstanceCLI(t, home, "--lang", language, "status", "--json=not-bool")
		if code := ExitCode(err); code != 2 || out != "" || stderr == "" ||
			strings.Contains(stderr, "\x1b") || strings.Contains(stderr, "USAGE") {
			t.Fatalf("wrong status error contract: code=%d stdout=%q stderr=%q", code, out, stderr)
		}
		out, stderr, err = localizedInstanceCLI(t, home, "--lang", language, "completion", "bash")
		if err != nil || stderr != "" || !strings.Contains(out, "__start_lazyclash") ||
			strings.Contains(out, "\x1b") || strings.Contains(out, "FIXTURE SECTION") {
			t.Fatalf("completion output changed: stderr=%q err=%v", stderr, err)
		}
	}
}
