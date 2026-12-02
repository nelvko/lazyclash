//go:build !linux

package service

import (
	"errors"
	"os/exec"
)

func ConfigureCoreLauncher(*exec.Cmd, Scope) error {
	return errors.New("builtin core launching requires Linux")
}

func ExecSupervisedCore(Scope, int, int, bool, string, string, string) error {
	return errors.New("builtin core launching requires Linux")
}
