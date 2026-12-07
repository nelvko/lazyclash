package tun

import (
	"os"

	"github.com/nelvko/lazyclash/internal/procfs"
)

func canManage() bool { return os.Geteuid() == 0 }

func networkNamespace() (string, error) {
	return procfs.NamespaceID(0, procfs.NetworkNamespace)
}
