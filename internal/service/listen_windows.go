package service

import (
	"context"
	"net"
	"net/netip"
	"syscall"

	"golang.org/x/sys/windows"
)

const exclusiveAddressUse = ^windows.SO_REUSEADDR // SO_EXCLUSIVEADDRUSE

// Listen opens an address. For all addresses, it asks Windows to fail if another
// program has the port on one of them, where it would get what agents send.
func Listen(address netip.AddrPort) (net.Listener, error) {
	var config net.ListenConfig
	if address.Addr().IsUnspecified() {
		config.Control = func(_, _ string, socket syscall.RawConn) error {
			var err error
			if controlErr := socket.Control(func(handle uintptr) {
				err = windows.SetsockoptInt(windows.Handle(handle), windows.SOL_SOCKET, exclusiveAddressUse, 1)
			}); controlErr != nil {
				return controlErr
			}
			return err
		}
	}
	return config.Listen(context.Background(), "tcp", address.String())
}
