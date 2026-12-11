//go:build !linux

package procfs

import "os"

func Listeners(int, map[int]bool) ([]Listener, error) {
	return nil, os.ErrNotExist
}

func SharesNetworkNamespace(pid int) bool { return false }
