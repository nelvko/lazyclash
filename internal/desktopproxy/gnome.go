package desktopproxy

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

//go:embed gnome.py
var gnomeHelper string

var (
	errUnavailable = errors.New("GNOME proxy settings are unavailable or read-only")
	errChanged     = errors.New("desktop proxy settings changed outside lazyclash")
)

type field struct {
	Value any  `json:"value"`
	User  bool `json:"user"`
}

type snapshot map[string]field

type change struct {
	Before snapshot `json:"before"`
	After  snapshot `json:"after"`
}

func runGnome(ctx context.Context, request *change) (snapshot, error) {
	if CurrentDesktop(ctx) != "gnome" {
		return nil, errUnavailable
	}
	// A non-default dconf profile can address a different database. Only
	// manage the session's ordinary, persistent dconf settings.
	if profile := os.Getenv("DCONF_PROFILE"); profile != "" && profile != "user" {
		return nil, errUnavailable
	}
	if backend := os.Getenv("GSETTINGS_BACKEND"); backend != "" && backend != "dconf" {
		return nil, errUnavailable
	}
	dir := os.Getenv("XDG_RUNTIME_DIR")
	env := []string{"HOME=" + os.Getenv("HOME"), "XDG_RUNTIME_DIR=" + dir,
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(dir, "bus")}
	env = append(env, "XDG_CONFIG_HOME="+filepath.Join(os.Getenv("HOME"), ".config"))
	return invokeGio(ctx, env, request)
}

func invokeGio(ctx context.Context, env []string, request *change) (snapshot, error) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/python3", "-I", "-c", gnomeHelper)
	cmd.Env = env
	cmd.Stdin = bytes.NewReader(body)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 3 {
			return nil, errChanged
		}
		if request == nil || errors.As(err, &exit) && exit.ExitCode() == 2 {
			return nil, errUnavailable
		}
		return nil, errors.New("could not apply the GNOME proxy transaction")
	}
	if request != nil {
		return nil, nil
	}
	var result snapshot
	if json.Unmarshal(out, &result) != nil || len(result) != 12 {
		return nil, errUnavailable
	}
	return result, nil
}
