package connections

import (
	"net"

	"github.com/nelvko/lazyclash/internal/mihomo/controller"
	"github.com/nelvko/lazyclash/internal/tui/layout"
)

func Destination(c controller.Connection) string {
	host := c.Metadata.Host
	if host == "" {
		host = c.Metadata.DestinationIP
	}
	return Address(host, c.Metadata.DestinationPort)
}
func Address(host, port string) string {
	if host == "" {
		return "--"
	}
	if port == "" || port == "0" {
		return layout.Clean(host)
	}
	return layout.Clean(net.JoinHostPort(host, port))
}
