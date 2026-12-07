//go:build !linux

package tun

import "errors"

func canManage() bool { return false }

func networkNamespace() (string, error) {
	return "", errors.New("TUN lifecycle requires root on Linux")
}
