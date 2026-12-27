package link

import (
	"bytes"
	"encoding/json"
	"net"
	"strings"
	"testing"
)

var key = bytes.Repeat([]byte{7}, 32)

func listen(t *testing.T) (uint16, chan *Conn) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { listener.Close() })
	accepted := make(chan *Conn, 1)
	go func() {
		raw, err := listener.Accept()
		if err != nil {
			return
		}
		conn, _ := Accept(raw, key)
		accepted <- conn
	}()
	return uint16(listener.Addr().(*net.TCPAddr).Port), accepted
}

func TestBothSidesWithTheKey(t *testing.T) {
	port, accepted := listen(t)
	dialed, err := Dial(RoleCommand, port, key)
	if err != nil {
		t.Fatal(err)
	}
	server := <-accepted
	if server == nil || server.Role != RoleCommand {
		t.Fatalf("accepted %+v", server)
	}

	sent := strings.Repeat("é日本語🦊\t\x01\n", 5000)
	go dialed.Write(sent, MaxToFirefox)
	var received string
	if err := server.Read(&received, MaxToFirefox); err != nil || received != sent {
		t.Fatalf("text changed on the way: %v", err)
	}
	if err := dialed.Write(sent, 100); err != ErrTooLarge {
		t.Fatalf("oversized write: %v", err)
	}
	go dialed.Write(sent, MaxToFirefox)
	if err := server.Read(&received, 100); err != ErrTooLarge {
		t.Fatalf("oversized read: %v", err)
	}
}

func TestDialerWithoutTheKeyIsRefused(t *testing.T) {
	port, accepted := listen(t)
	if _, err := Dial(RoleFirefox, port, bytes.Repeat([]byte{8}, 32)); err != errProof {
		t.Fatalf("the dialer accepted a service with another key: %v", err)
	}
	if conn := <-accepted; conn != nil {
		t.Fatal("accepted a dialer without the key")
	}
}

func TestReflectedProofIsRefused(t *testing.T) {
	port, accepted := listen(t)
	raw, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	decoder, encoder := json.NewDecoder(raw), json.NewEncoder(raw)
	encoder.Encode(hello{Role: RoleFirefox, Nonce: newNonce()})
	var reply hello
	decoder.Decode(&reply)
	encoder.Encode(hello{Proof: reply.Proof})
	if conn := <-accepted; conn != nil {
		t.Fatal("accepted the service's own proof")
	}
}

func TestNothingIsAcceptedBeforeTheProof(t *testing.T) {
	for _, first := range []string{
		`{"type":"status"}`,
		`{"role":"service","nonce":"` + newNonce() + `"}`,
		`{"role":"firefox","nonce":"short"}`,
		"not json",
		strings.Repeat("x", 2*handshakeLimit),
	} {
		port, accepted := listen(t)
		raw, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", itoa(port)))
		if err != nil {
			t.Fatal(err)
		}
		raw.Write([]byte(first + "\n"))
		if conn := <-accepted; conn != nil {
			t.Fatalf("accepted %.40q", first)
		}
		raw.Close()
	}
}

func itoa(port uint16) string { text, _ := json.Marshal(port); return string(text) }
