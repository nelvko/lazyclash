package tun

import "os"

func canManage() bool { return os.Geteuid() == 0 }

func networkNamespace() (string, error) {
	return os.Readlink("/proc/self/ns/net")
}
