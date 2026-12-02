//go:build linux

package service

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestCoreLauncherDoesNotInheritControllerOverrides(t *testing.T) {
	t.Setenv("CLASH_OVERRIDE_EXTERNAL_CONTROLLER_UNIX", "/unexpected.sock")
	t.Setenv("LD_PRELOAD", "unexpected")
	cmd := exec.Command("/bin/true")
	if err := ConfigureCoreLauncher(cmd, User); err != nil {
		t.Fatal(err)
	}
	for _, v := range cmd.Env {
		if strings.HasPrefix(v, "CLASH_") || strings.HasPrefix(v, "LD_") {
			t.Fatalf("untrusted launch variable %q", v)
		}
	}
	if cmd.SysProcAttr.Pdeathsig != unix.SIGKILL {
		t.Fatal("launcher can outlive its supervisor during startup")
	}
}

func TestSystemCoreSandbox(t *testing.T) {
	if os.Getenv("LAZYCLASH_TEST_BUILTIN_SANDBOX") != "1" {
		t.Skip("run explicitly as root on a dedicated Linux VM")
	}
	if os.Geteuid() != 0 {
		t.Fatal("sandbox test requires root")
	}
	if err := builtinPlatformCheck(); err != nil {
		t.Fatal(err)
	}
	u, err := user.Lookup("nobody")
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	base, err := os.MkdirTemp("/var/lib", "lazyclash-core-sandbox-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	if err := os.Chmod(base, 0755); err != nil {
		t.Fatal(err)
	}
	sentinel, err := os.CreateTemp("/tmp", "lazyclash-sandbox-")
	if err != nil {
		t.Fatal(err)
	}
	sentinel.Close()
	defer os.Remove(sentinel.Name())
	runtimeDir := filepath.Join(base, "runtime")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{runtimeDir, outside} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(dir, uid, gid); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(base, "core")
	script := fmt.Sprintf("#!/bin/sh\nset -eu\ntest ! -e '%s'\ntest \"$(stat -c %%a /root)\" = 0\nif (: >'%s/forbidden') 2>/dev/null; then exit 3; fi\nwhile IFS= read -r line; do echo \"$line\"; done </proc/self/status >'%s/status'\n", sentinel.Name(), outside, runtimeDir)
	if err := os.WriteFile(bin, []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	for _, tun := range []bool{false, true} {
		t.Run(fmt.Sprintf("TUN=%v", tun), func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestSystemCoreSandboxChild$")
			cmd.Env = append(os.Environ(), "LAZYCLASH_TEST_SANDBOX_DIR="+base, fmt.Sprintf("LAZYCLASH_TEST_SANDBOX_TUN=%t", tun), fmt.Sprintf("LAZYCLASH_SUPERVISOR_PID=%d", os.Getpid()), "LAZYCLASH_RUN_ID="+strings.Repeat("a", 32))
			runtime.LockOSThread()
			out, err := cmd.CombinedOutput()
			runtime.UnlockOSThread()
			if err != nil {
				t.Fatalf("launch failed: %v\n%s", err, out)
			}
			raw, err := os.ReadFile(filepath.Join(runtimeDir, "status"))
			if err != nil {
				t.Fatal(err)
			}
			status := make(map[string]string)
			for line := range strings.SplitSeq(string(raw), "\n") {
				key, value, ok := strings.Cut(line, ":")
				if ok {
					status[key] = strings.Join(strings.Fields(value), " ")
				}
			}
			if status["Uid"] != strings.TrimSpace(strings.Repeat(u.Uid+" ", 4)) || status["Gid"] != strings.TrimSpace(strings.Repeat(u.Gid+" ", 4)) || status["Groups"] != "" || status["NoNewPrivs"] != "1" {
				t.Fatalf("incorrect process credentials: %v", status)
			}
			mask := uint64(0)
			if tun {
				mask = 1<<unix.CAP_NET_ADMIN | 1<<unix.CAP_NET_RAW
			}
			for _, key := range []string{"CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"} {
				if status[key] != fmt.Sprintf("%016x", mask) {
					t.Fatalf("%s=%s want %016x", key, status[key], mask)
				}
			}
		})
	}
}

func TestSystemCoreSandboxChild(t *testing.T) {
	base := os.Getenv("LAZYCLASH_TEST_SANDBOX_DIR")
	if base == "" {
		t.Skip("sandbox subprocess only")
	}
	u, err := user.Lookup("nobody")
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := strconv.Atoi(u.Uid)
	gid, _ := strconv.Atoi(u.Gid)
	tun := os.Getenv("LAZYCLASH_TEST_SANDBOX_TUN") == "true"
	t.Fatal(ExecSupervisedCore(System, uid, gid, tun, filepath.Join(base, "core"), "/unused-config", filepath.Join(base, "runtime")))
}
