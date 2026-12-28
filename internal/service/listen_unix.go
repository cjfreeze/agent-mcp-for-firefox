//go:build !windows

package service

import (
	"net"
	"net/netip"
)

// Listen opens an address.
func Listen(address netip.AddrPort) (net.Listener, error) {
	return net.Listen("tcp", address.String())
}
