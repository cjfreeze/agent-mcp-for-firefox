// Package config reads the settings the service needs. Firefox reads the rest
// of the file and makes every permission decision.
package config

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const (
	readAttempts = 10
	readInterval = 20 * time.Millisecond
)

type Endpoint struct {
	Address        netip.Addr
	Port           uint16
	LinkPort       uint16
	TokenRequired  bool
	Token          string
	AllowedOrigins []string
}

func (e Endpoint) AddrPort() netip.AddrPort { return netip.AddrPortFrom(e.Address, e.Port) }

func Load(dir state.Dir) (Endpoint, error) {
	e := Endpoint{
		Address:       netip.AddrFrom4([4]byte{127, 0, 0, 1}),
		Port:          28417,
		LinkPort:      28418,
		TokenRequired: true,
	}
	if err := e.readConfig(dir.Config()); err != nil {
		return e, err
	}
	if e.Port == e.LinkPort {
		return e, fmt.Errorf("%s: port and link_port must differ", dir.Config())
	}
	if e.TokenRequired {
		token, err := readToken(dir)
		if err != nil {
			return e, err
		}
		e.Token = token
	}
	return e, nil
}

// HasToken reports whether there is a usable token, even if none is required.
func HasToken(dir state.Dir) bool {
	_, err := readToken(dir)
	return err == nil
}

func readToken(dir state.Dir) (string, error) {
	text, err := read(dir.Token())
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(text))
	if len(token) < 32 {
		return "", fmt.Errorf("%s: the token is missing or too short", dir.Token())
	}
	return token, nil
}

// read tries again for a moment on Windows, which can refuse to open a file
// while Firefox replaces it.
func read(path string) ([]byte, error) {
	for attempt := 1; ; attempt++ {
		text, err := os.ReadFile(path)
		if err == nil || runtime.GOOS != "windows" || errors.Is(err, fs.ErrNotExist) || attempt == readAttempts {
			return text, err
		}
		time.Sleep(readInterval)
	}
}

func (e *Endpoint) readConfig(path string) error {
	text, err := read(path)
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	lines := bufio.NewScanner(bytes.NewReader(text))
	for number := 1; lines.Scan(); number++ {
		line := strings.TrimSpace(lines.Text())
		if strings.HasPrefix(line, "[") {
			break // site rules follow
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, _ := strings.Cut(line, "=")
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		if seen[key] {
			return fmt.Errorf("%s line %d: %s is set twice", path, number, key)
		}
		seen[key] = true
		if err := e.set(key, value); err != nil {
			return fmt.Errorf("%s line %d: %s %w", path, number, key, err)
		}
	}
	return lines.Err()
}

func (e *Endpoint) set(key, value string) (err error) {
	switch key {
	case "address":
		e.Address, err = netip.ParseAddr(value)
		if err != nil {
			return fmt.Errorf("must be an IP address")
		}
		e.Address = e.Address.Unmap()
	case "port":
		e.Port, err = parsePort(value)
	case "link_port":
		e.LinkPort, err = parsePort(value)
	case "token_required":
		switch value {
		case "on":
			e.TokenRequired = true
		case "off":
			e.TokenRequired = false
		default:
			return fmt.Errorf("must be on or off")
		}
	case "allowed_origins":
		e.AllowedOrigins = strings.Fields(value)
	}
	return err
}

func parsePort(value string) (uint16, error) {
	port, err := strconv.ParseUint(value, 10, 16)
	if err != nil || port == 0 {
		return 0, fmt.Errorf("must be a number from 1 to 65535")
	}
	return uint16(port), nil
}
