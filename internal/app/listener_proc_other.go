//go:build !linux

package app

import "os"

func processListeners(int, map[int]bool) ([]processListener, error) {
	return nil, os.ErrNotExist
}
