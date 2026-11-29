// Package localproxy defines the loopback endpoint shared by local proxy clients.
package localproxy

const (
	Host   = "127.0.0.1"
	Bypass = "localhost," + Host + ",::1"
)
