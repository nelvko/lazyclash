//go:build !linux

package procnet

import "os"

func Listeners(int, map[int]bool) ([]Listener, error) {
	return nil, os.ErrNotExist
}
