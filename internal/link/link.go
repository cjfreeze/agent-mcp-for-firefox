// Package link is the private loopback connection between the service, the
// script in Firefox and the command line.
//
// Messages are JSON, one per line. Before anything else is accepted, both
// sides prove they know the link key by answering the other's random nonce.
package link

import (
	"bufio"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	RoleFirefox = "firefox"
	RoleCommand = "command"
	roleService = "service"

	handshakeLimit = 1 << 10
	handshakeTime  = 5 * time.Second
	writeTime      = 30 * time.Second

	// MaxToFirefox bounds what Firefox has to parse. MaxFromFirefox leaves
	// room for screenshots.
	MaxToFirefox   = 4 << 20
	MaxFromFirefox = 32 << 20
)

var (
	ErrTooLarge = errors.New("message is too large")
	errProof    = errors.New("the other side does not know the link key")
)

type Conn struct {
	Role   string
	net    net.Conn
	reader *bufio.Reader
	write  sync.Mutex
}

type hello struct {
	Role  string `json:"role,omitempty"`
	Nonce string `json:"nonce,omitempty"`
	Proof string `json:"proof,omitempty"`
}

// ReadKey reads the shared key written by setup.
func ReadKey(path string) ([]byte, error) {
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(text)))
	if err != nil || len(key) != sha256.Size {
		return nil, fmt.Errorf("%s is damaged", path)
	}
	return key, nil
}

// Accept authenticates an incoming connection. It closes the connection on error.
func Accept(conn net.Conn, key []byte) (*Conn, error) {
	return handshake(conn, func(c *Conn) error {
		var first, last hello
		if err := c.Read(&first, handshakeLimit); err != nil {
			return err
		}
		if first.Role != RoleFirefox && first.Role != RoleCommand {
			return errors.New("unknown role")
		}
		if len(first.Nonce) != 2*sha256.Size {
			return errors.New("bad nonce")
		}
		c.Role = first.Role
		nonce := newNonce()
		port := conn.LocalAddr().(*net.TCPAddr).Port
		transcript := transcript(first.Role, port, first.Nonce, nonce)
		if err := c.Write(hello{Nonce: nonce, Proof: prove(key, roleService, transcript)}, handshakeLimit); err != nil {
			return err
		}
		if err := c.Read(&last, handshakeLimit); err != nil {
			return err
		}
		return verify(key, first.Role, transcript, last.Proof)
	})
}

// Dial connects to the service in the given role.
func Dial(role string, port uint16, key []byte) (*Conn, error) {
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), handshakeTime)
	if err != nil {
		return nil, err
	}
	return handshake(conn, func(c *Conn) error {
		c.Role = role
		nonce := newNonce()
		if err := c.Write(hello{Role: role, Nonce: nonce}, handshakeLimit); err != nil {
			return err
		}
		var reply hello
		if err := c.Read(&reply, handshakeLimit); err != nil {
			return err
		}
		transcript := transcript(role, int(port), nonce, reply.Nonce)
		if err := verify(key, roleService, transcript, reply.Proof); err != nil {
			return err
		}
		return c.Write(hello{Proof: prove(key, role, transcript)}, handshakeLimit)
	})
}

func handshake(conn net.Conn, exchange func(*Conn) error) (*Conn, error) {
	c := &Conn{net: conn, reader: bufio.NewReader(conn)}
	conn.SetDeadline(time.Now().Add(handshakeTime))
	if err := exchange(c); err != nil {
		conn.Close()
		return nil, err
	}
	conn.SetDeadline(time.Time{})
	return c, nil
}

// The role and port are part of the proof, so it can't be reflected back or
// relayed from another port.
func transcript(role string, port int, dialer, listener string) string {
	return fmt.Sprintf("%s\n%d\n%s\n%s", role, port, dialer, listener)
}

func prove(key []byte, prover, transcript string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(prover + "\n" + transcript))
	return hex.EncodeToString(mac.Sum(nil))
}

func verify(key []byte, prover, transcript, proof string) error {
	if !hmac.Equal([]byte(proof), []byte(prove(key, prover, transcript))) {
		return errProof
	}
	return nil
}

func newNonce() string {
	nonce := make([]byte, sha256.Size)
	rand.Read(nonce)
	return hex.EncodeToString(nonce)
}

// Read decodes the next message, which may be at most limit bytes long.
func (c *Conn) Read(message any, limit int) error {
	var line []byte
	for {
		part, err := c.reader.ReadSlice('\n')
		if len(line)+len(part) > limit {
			return ErrTooLarge
		}
		line = append(line, part...)
		if err == nil {
			return json.Unmarshal(line, message)
		}
		if err != bufio.ErrBufferFull {
			return err
		}
	}
}

// Write sends one message, or nothing if it would be longer than limit.
func (c *Conn) Write(message any, limit int) error {
	line, err := json.Marshal(message)
	if err != nil {
		return err
	}
	if len(line)+1 > limit {
		return ErrTooLarge
	}
	c.write.Lock()
	defer c.write.Unlock()
	c.net.SetWriteDeadline(time.Now().Add(writeTime))
	_, err = c.net.Write(append(line, '\n'))
	return err
}

func (c *Conn) SetReadDeadline(t time.Time) { c.net.SetReadDeadline(t) }

func (c *Conn) Close() error { return c.net.Close() }
