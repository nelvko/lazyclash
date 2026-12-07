//go:build linux

package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"github.com/nelvko/lazyclash/internal/store"
)

func installBuiltinFixture(t *testing.T) *Builtin {
	t.Helper()
	b := NewBuiltin(t.TempDir(), "lazyclash-builtin-test")
	base := filepath.Join(b.Home, "installation")
	if err := os.Mkdir(base, 0700); err != nil {
		t.Fatal(err)
	}
	id, _ := json.Marshal(InstanceRecord{ID: strings.Repeat("a", 24), Backend: BuiltinBackend})
	if err := os.WriteFile(filepath.Join(base, InstanceFile), id, 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.Install(t.Context(), b.bin(), b.config(), b.data()); err != nil {
		t.Fatal(err)
	}
	return b
}

func TestBuiltinRefusesForeignRegistrationAndPreservesRuntimeTree(t *testing.T) {
	b := installBuiltinFixture(t)
	if err := b.Verify(t.Context(), b.bin(), b.config(), b.data()); err != nil {
		t.Fatal(err)
	}
	if err := b.Verify(t.Context(), b.bin(), b.config(), b.Home); err == nil {
		t.Fatal("accepted unrelated runtime")
	}
	if err := b.Available(t.Context()); err == nil {
		t.Fatal("existing registration reported available")
	}
	reg, old, err := b.registration(false)
	if err != nil {
		t.Fatal(err)
	}
	reg.Instance = strings.Repeat("b", 24)
	foreign, _ := json.Marshal(reg)
	if err := store.Replace(b.registrationPath(), foreign, old, 0600); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveOwned(t.Context(), b.bin(), b.config(), b.data()); err == nil {
		t.Fatal("removed foreign registration")
	}
	if got, err := b.read(b.registrationPath()); err != nil || string(got) != string(foreign) {
		t.Fatalf("foreign definition changed: %v", err)
	}
}

func TestBuiltinRejectsPIDReuseAndUnownedSupervisor(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	id, err := procIdentity(cmd.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	recycled := id
	recycled.Start++
	fd, err := openIdentity(recycled)
	if fd >= 0 {
		unix.Close(fd)
		t.Fatal("accepted reused PID")
	}
	if err != nil {
		t.Fatal(err)
	}
	if fd, err = supervisorFD(builtinState{Supervisor: id, Token: newToken()}); fd >= 0 || err == nil {
		if fd >= 0 {
			unix.Close(fd)
		}
		t.Fatal("accepted unrelated process as owned supervisor")
	}
	expired, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := stopOrphan(expired, builtinState{Core: id, Invocation: newToken()}); err == nil {
		t.Fatal("accepted foreign process as orphan")
	}
	if err := cmd.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("foreign process died: %v", err)
	}
}

func TestBuiltinNeverLaunchesWithoutCommittedIdentity(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ran")
	cmd := exec.Command("/bin/sh", "-c", `dd bs=1 count=1 <&3 2>/dev/null | cmp -s - "$1" && touch "$2"`, "sh", path+".gate", path)
	if err := os.WriteFile(path+".gate", []byte{1}, 0600); err != nil {
		t.Fatal(err)
	}
	denied := errors.New("runtime record could not be saved")
	if err := launchGated(cmd, func(processIdentity) error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("launch failure = %v", err)
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("child ran before commitment")
	}
}

func TestBuiltinCleanRecoveryAfterSupervisorDisappears(t *testing.T) {
	b := installBuiltinFixture(t)
	reg, _, err := b.registration(false)
	if err != nil {
		t.Fatal(err)
	}
	boot, pidns, netns, err := namespaceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	dead := builtinState{Instance: reg.Instance, Boot: boot, PIDNamespace: pidns, NetNamespace: netns, Token: newToken(), Supervisor: processIdentity{PID: 2147483647, Start: 1, Session: 2147483647}, State: "activating"}
	var old []byte
	if err := b.writeState(dead, &old); err != nil {
		t.Fatal(err)
	}
	if err := b.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, err := b.Inspect(t.Context())
	if err != nil || st.State != "failed" || st.Result != "supervisor-exited" || st.PID != 0 || st.SupervisorPID != 0 {
		t.Fatalf("unexpected recovered state %+v: %v", st, err)
	}
	if err := b.RemoveOwned(t.Context(), b.bin(), b.config(), b.data()); err != nil {
		t.Fatal(err)
	}
	if err := b.RemoveOwned(t.Context(), b.bin(), b.config(), b.data()); err != nil {
		t.Fatalf("retried removal: %v", err)
	}
}

func TestBuiltinPreservesRunInOtherNetworkNamespace(t *testing.T) {
	b := installBuiltinFixture(t)
	reg, _, err := b.registration(false)
	if err != nil {
		t.Fatal(err)
	}
	boot, pidns, _, err := namespaceIdentity()
	if err != nil {
		t.Fatal(err)
	}
	state := builtinState{Instance: reg.Instance, Token: newToken(), Boot: boot, PIDNamespace: pidns, NetNamespace: "net:[0]", State: "activating"}
	var original []byte
	if err := b.writeState(state, &original); err != nil {
		t.Fatal(err)
	}
	if err := b.Recover(t.Context()); err == nil {
		t.Fatal("discarded another namespace's journal")
	}
	raw, err := b.read(b.statePath())
	if err != nil || string(raw) != string(original) {
		t.Fatalf("changed foreign state: %v", err)
	}
}
