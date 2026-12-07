//go:build !linux

package tun

import (
	"context"
	"errors"
)

func canManage() bool { return false }

func networkNamespace() (string, error) {
	return "", errors.New("TUN lifecycle requires root on Linux")
}

func probeTCP(context.Context, string, int, int) tcpProbeResult { return "" }
