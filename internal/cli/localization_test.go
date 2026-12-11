package cli

import (
	"bytes"
	"context"
	"errors"
	"github.com/nelvko/lazyclash/internal/app"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nelvko/lazyclash/internal/buildinfo"
	"github.com/nelvko/lazyclash/internal/i18n"
)

func localizedCLI(t *testing.T, args ...string) (string, string, error) {
	t.Helper()
	return localizedInstanceCLI(t, "", args...)
}

func localizedInstanceCLI(t *testing.T, home string, args ...string) (string, string, error) {
	t.Helper()
	root := newCommand(home, "", args)
	var out, stderr bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&stderr)
	err := root.ExecuteContext(context.Background())
	if err != nil {
		printCommandError(root, err)
	}
	return out.String(), stderr.String(), err
}

func TestCLIHelpUsesSelectedLanguageBeforeBackendInitialization(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	for _, test := range []struct{ language, usage, description string }{
		{"en", "USAGE", "Manage Mihomo from a terminal UI"},
		{"zh-Hans", "USAGE", "通过终端界面管理 Mihomo"},
	} {
		t.Run(test.language, func(t *testing.T) {
			home := filepath.Join(t.TempDir(), "not-created")
			out, stderr, err := localizedInstanceCLI(t, home, "--lang", test.language, "--help")
			if err != nil || stderr != "" || !strings.Contains(out, test.usage) || !strings.Contains(out, test.description) || !strings.Contains(out, "--lang") {
				t.Fatalf("out=%s stderr=%s err=%v", out, stderr, err)
			}
			if _, err := os.Stat(home); !os.IsNotExist(err) {
				t.Fatal("help created a data directory")
			}
		})
	}
}

func TestCLIHelpRestoresSavedLanguageAndSupportsExplicitOverride(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "settings.json"), []byte(`{"Language":"zh-Hans"}`), 0600); err != nil {
		t.Fatal(err)
	}
	out, _, err := localizedInstanceCLI(t, home, "help", "install")
	if err != nil || !strings.Contains(out, "USAGE") || !strings.Contains(out, "下载方式") {
		t.Fatalf("out=%s err=%v", out, err)
	}
	out, _, err = localizedInstanceCLI(t, home, "upgrade", "--help")
	if err != nil || !strings.Contains(out, "下载方式") || !strings.Contains(out, "加速模式") {
		t.Fatalf("upgrade help lost shared network translations: out=%s err=%v", out, err)
	}
	out, _, err = localizedInstanceCLI(t, home, "--lang", "en", "install", "--help")
	if err != nil || !strings.Contains(out, "USAGE") || strings.Contains(out, "下载方式") {
		t.Fatalf("out=%s err=%v", out, err)
	}
}

func TestCLIParseFailuresAreLocalizedAndDoNotWriteStdout(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--bad-option", "--lang", "zh-Hans"}, "未知选项"},
		{[]string{"--lang", "zh-Hans", "install", "--bin"}, "需要参数值"},
		{[]string{"--lang", "zh-Hans", "status", "--json=bad-bool"}, "值无效"},
		{[]string{"--lang", "zh-Hans", "__service", "prepare", "extra"}, "需要 1 个参数"},
		{[]string{"--lang", "zh-Hans", "missing-command"}, "未知命令"},
	} {
		out, stderr, err := localizedCLI(t, test.args...)
		if err == nil || out != "" || !strings.Contains(stderr, test.want) {
			t.Fatalf("args=%q out=%q stderr=%q err=%v", test.args, out, stderr, err)
		}
	}
}

func TestCLIErrorOutputStripsTerminalFormattingAndPreservesLines(t *testing.T) {
	const label = "\x1b[32mexample\x1b[0m"
	for _, lang := range []string{"en", "zh-Hans"} {
		for _, args := range [][]string{{"help", label}, {"--" + label}} {
			out, stderr, err := localizedCLI(t, append([]string{"--lang", lang}, args...)...)
			if ExitCode(err) != 2 || out != "" || !strings.Contains(stderr, "example") || strings.Contains(stderr, "\x1b") || strings.Contains(stderr, "[32m") {
				t.Fatalf("language=%s args=%q stdout=%q stderr=%q err=%v", lang, args, out, stderr, err)
			}
		}
		cmd := New("--lang", lang)
		var stderr bytes.Buffer
		cmd.SetErr(&stderr)
		printCommandError(cmd, errors.Join(errors.New(label), errors.New("second\r line")))
		if got := stderr.String(); got != "example\nsecond line\n" {
			t.Fatalf("language=%s diagnostics=%q", lang, got)
		}
	}
}

func TestCLIBootstrapHonorsTerminatorAndValues(t *testing.T) {
	root := New()
	for _, test := range []struct {
		args []string
		want string
	}{
		{[]string{"--lang=zh-CN"}, "zh-CN"},
		{[]string{"install", "--", "--lang", "zh-Hans"}, ""},
		{[]string{"upgrade", "--acceleration-prefix", "--lang", "en"}, ""},
		{[]string{"status", "--lang", "en"}, "en"},
	} {
		if got := bootstrapLanguage(root, test.args); got != test.want {
			t.Fatalf("args=%q lang=%q", test.args, got)
		}
	}
}

func TestCLIVersionCompletionAndManEntryRemainAvailable(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	out, _, err := localizedCLI(t, "--version")
	if err != nil || strings.TrimSpace(out) != buildinfo.Version {
		t.Fatalf("version=%q err=%v", out, err)
	}
	out, _, err = localizedCLI(t, "completion", "bash")
	if err != nil || !strings.Contains(out, "__start_lazyclash") {
		t.Fatalf("completion missing: err=%v", err)
	}
	root := newCommand(t.TempDir(), "", nil)
	man, _, err := root.Find([]string{"man"})
	if err != nil || man.Name() != "man" || !man.Hidden {
		t.Fatal("hidden man command lost")
	}
	if commandLocale(root).Language() != i18n.English {
		t.Fatal("system locale lost")
	}
}

func TestUserSettingsSharedByBackendAndCLIHelp(t *testing.T) {
	if runtime.GOOS == "linux" && os.Geteuid() == 0 {
		t.Skip("production system instances do not use account XDG paths")
	}
	home := t.TempDir()
	data := filepath.Join(home, "data")
	config := filepath.Join(home, "config")
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("LC_ALL", "C")
	a, err := app.New("", "lazyclash-settings-test")
	if err != nil {
		t.Fatal(err)
	}
	if got := preferredLanguage("", "lazyclash-settings-test"); got != "" {
		t.Fatal(got)
	}
	for _, p := range []string{data, config} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("read-only path created: %s", p)
		}
	}
	// A stray old data file is left untouched and does not select a language.
	if err := os.MkdirAll(a.Home, 0700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(a.Home, "preferences.json")
	original := []byte(`{"Language":"zh-Hans"}`)
	if err := os.WriteFile(old, original, 0600); err != nil {
		t.Fatal(err)
	}
	if got := preferredLanguage("", "lazyclash-settings-test"); got != "" {
		t.Fatalf("legacy setting consumed: %s", got)
	}
	if err := a.SaveLanguagePreference(t.Context(), "zh-Hans"); err != nil {
		t.Fatal(err)
	}
	out, _, err := localizedCLI(t, "--help")
	if err != nil || !strings.Contains(out, "通过终端界面管理 Mihomo") {
		t.Fatal("CLI missed saved language", err)
	}
	info, err := os.Stat(filepath.Join(config, "lazyclash", "settings.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	if body, err := os.ReadFile(old); err != nil || !bytes.Equal(original, body) {
		t.Fatal("legacy file touched", err)
	}
	if _, err := os.Stat(filepath.Join(a.Home, "settings.json")); !os.IsNotExist(err) {
		t.Fatal("settings written under data directory", err)
	}
}
