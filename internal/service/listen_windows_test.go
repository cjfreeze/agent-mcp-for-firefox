package service

import (
	"fmt"
	"net"
	"strings"
	"testing"
)

func TestTakenOnOneAddress(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	f := start(t, "address=0.0.0.0", fmt.Sprintf("port=%d", taken.Addr().(*net.TCPAddr).Port))
	if len(f.stopped) == 0 {
		t.Fatal("the service started")
	}
	if err := <-f.stopped; !strings.Contains(err.Error(), "already in use") {
		t.Error(err)
	}
}

// The connections of agents stay known to Windows for a while after they end.
func TestAllAddressesAfterUse(t *testing.T) {
	f := start(t)
	for _, address := range []string{"0.0.0.0", "127.0.0.1", "0.0.0.0"} {
		if got := f.post(list, nil); got.status != 200 {
			t.Fatalf("got %d: %s", got.status, got.text)
		}
		f.configure("address=" + address)
		f.eventually(address, func() bool { return strings.HasPrefix(f.service.state().Listening, address+":") })
		if problem := f.service.state().Error; problem != "" {
			t.Error(problem)
		}
	}
}
