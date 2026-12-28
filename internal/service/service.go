// Package service serves MCP over HTTP and passes tool calls to Firefox.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"reflect"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/config"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/link"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const (
	reloadTime       = time.Second
	drainTime        = time.Second
	maxAgents        = 64
	maxHTTPNewcomers = 1024
	maxLinkNewcomers = 64
	newcomerTime     = 100 * time.Millisecond // They have at least this long, even if there are too many.
)

// access is what clients are checked against. While the settings or the token
// can't be read, it holds the last ones and everything is refused.
type access struct {
	config.Endpoint
	unreadable bool
}

func unreadable() string {
	return "The settings or the token can't be read, so everything is refused. Run: " + program.Command() + " status"
}

// EndpointState tells the user where the service listens and what is wrong.
type EndpointState struct {
	Listening string `json:"listening,omitempty"`
	Warning   string `json:"warning,omitempty"`
	Error     string `json:"error,omitempty"`
}

type Service struct {
	dir      state.Dir
	key      []byte
	settings atomic.Pointer[access]
	bridge   *bridge
	slots    chan struct{}

	// Only Run uses these.
	bindError error
	linkPort  uint16
	reported  EndpointState

	telling  sync.Mutex
	mu       sync.Mutex
	server   *http.Server
	links    net.Listener
	endpoint EndpointState

	refusalLogged time.Time
}

func New(dir state.Dir) *Service {
	return &Service{dir: dir, bridge: newBridge(), slots: make(chan struct{}, maxCalls)}
}

// Run serves until ctx ends. It fails if the first address can't be opened;
// later changes are applied while running.
func (s *Service) Run(ctx context.Context) error {
	settings, err := config.Load(s.dir)
	if err != nil {
		return err
	}
	s.settings.Store(&access{Endpoint: settings})
	if s.key, err = link.ReadKey(s.dir.LinkKey()); err != nil {
		return err
	}
	if err := s.listenForLinks(settings.LinkPort); err != nil {
		return err
	}
	defer s.close()
	if err := s.listen(settings.AddrPort()); err != nil {
		return err
	}
	s.report(nil)

	tick := time.NewTicker(reloadTime)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-tick.C:
			s.reload()
		}
	}
}

func (s *Service) reload() {
	old := *s.settings.Load()
	endpoint, err := config.Load(s.dir)
	if err != nil {
		if !old.unreadable {
			s.settings.Store(&access{old.Endpoint, true})
			s.bridge.cancelAll(errRevoked)
		}
		s.report(err)
		return
	}
	settings := access{Endpoint: endpoint}
	if !reflect.DeepEqual(old, settings) {
		s.settings.Store(&settings)
		s.bridge.cancelAll(errRevoked)
		s.bindError = nil
		if s.listening() != settings.AddrPort() {
			s.bindError = s.move(settings.AddrPort())
		}
	} else if listening := s.listening(); listening != settings.AddrPort() {
		if err := s.listen(settings.AddrPort()); err == nil || !listening.IsValid() {
			s.bindError = err
		}
	}
	s.report(errors.Join(s.bindError, s.listenForLinks(settings.LinkPort)))
}

// move closes the old listener before opening the new one, because the two can
// overlap. If the new one fails, the old one comes back only if it is no more
// exposed than what was asked for.
func (s *Service) move(wanted netip.AddrPort) error {
	old := s.listening()
	s.stopHTTP()
	err := s.listen(wanted)
	if err != nil && (old.Addr().IsLoopback() || old.Addr() == wanted.Addr()) && s.listen(old) == nil {
		if old.Port() == wanted.Port() { // The old one is in the way of trying again.
			return fmt.Errorf("%w Still using %s. Once the port is free, run: %s setup", err, old, program.Command())
		}
		return fmt.Errorf("%w Still using %s.", err, old)
	}
	return err
}

func (s *Service) listening() netip.AddrPort {
	s.mu.Lock()
	defer s.mu.Unlock()
	address, _ := netip.ParseAddrPort(s.endpoint.Listening)
	return address
}

// listen opens an address, and closes the one from before if there is one.
func (s *Service) listen(address netip.AddrPort) error {
	listener, err := net.Listen("tcp", address.String())
	if err != nil {
		return DescribeListenError(err, address, "port")
	}
	s.stopHTTP()
	server := s.newHTTPServer()
	s.mu.Lock()
	s.server, s.endpoint.Listening = server, address.String()
	s.mu.Unlock()
	go server.Serve(newHTTPListener(listener))
	return nil
}

// stopHTTP closes the listener at once. Calls that were just cancelled get a
// moment to send their answer.
func (s *Service) stopHTTP() {
	s.mu.Lock()
	server := s.server
	s.server, s.endpoint.Listening = nil, ""
	s.mu.Unlock()
	if server == nil {
		return
	}
	ctx, stop := context.WithTimeout(context.Background(), drainTime)
	defer stop()
	if server.Shutdown(ctx) != nil {
		server.Close()
	}
}

const windowsInUse = syscall.Errno(10048) // WSAEADDRINUSE

// DescribeListenError explains why an address can't be opened.
func DescribeListenError(err error, address netip.AddrPort, setting string) error {
	if errors.Is(err, syscall.EADDRINUSE) || errors.Is(err, windowsInUse) {
		return fmt.Errorf("port %d is already in use by another program. Stop it, or change %q in the settings.", address.Port(), setting)
	}
	return fmt.Errorf("can't open %s (%w). Check \"address\" and %q in the settings.", address, err, setting)
}

// listenForLinks opens the private port. Until that works, the old one stays.
func (s *Service) listenForLinks(port uint16) error {
	if port == s.linkPort {
		return nil
	}
	address := netip.AddrPortFrom(netip.AddrFrom4([4]byte{127, 0, 0, 1}), port)
	listener, err := net.Listen("tcp", address.String())
	if err != nil {
		return DescribeListenError(err, address, "link_port")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.links != nil {
		s.links.Close()
	}
	s.linkPort, s.links = port, listener
	go s.acceptLinks(s.links)
	return nil
}

// acceptLinks lets each connection prove that it knows the key.
func (s *Service) acceptLinks(listener net.Listener) {
	unproven := make(newcomers, maxLinkNewcomers)
	for {
		raw, err := listener.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		over := unproven.add(raw)
		go func() {
			conn, err := link.Accept(raw, s.key)
			close(over)
			if err != nil {
				s.logRefusal(err)
				return
			}
			if conn.Role == link.RoleFirefox {
				s.bridge.serve(conn, s.tellFirefox)
			} else {
				s.serveCommand(conn)
			}
		}()
	}
}

// logRefusal writes at most one line a minute, so that nobody can fill the log.
func (s *Service) logRefusal(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.refusalLogged) > time.Minute {
		s.refusalLogged = time.Now()
		log.Printf("Refused a private connection: %v", err)
	}
}

// serveCommand answers the one request a command may send.
func (s *Service) serveCommand(conn *link.Conn) {
	defer conn.Close()
	var message struct {
		Type      string          `json:"type"`
		Arguments json.RawMessage `json:"arguments"`
	}
	conn.SetReadDeadline(time.Now().Add(respondTime))
	if err := conn.Read(&message, link.MaxToFirefox); err != nil {
		return
	}
	switch message.Type {
	case "status":
		conn.Write(Status{Process: os.Getpid(), Version: app.Version, Endpoint: s.state(), Firefox: s.bridge.firefox()}, link.MaxToFirefox)
	case "fill":
		settings := s.settings.Load()
		if settings.unreadable {
			conn.Write(failure(unreadable()), link.MaxFromFirefox)
			return
		}
		admitted := func() bool { return s.settings.Load() == settings }
		result := s.bridge.call(context.Background(), Call{Type: "fill", Arguments: message.Arguments}, admitted)
		conn.Write(result, link.MaxFromFirefox)
	}
}

// Ask asks the running service for its status.
func Ask(dir state.Dir) (Status, error) {
	var status Status
	settings, _ := config.Load(dir) // The service reports what is wrong with them.
	key, err := link.ReadKey(dir.LinkKey())
	if err != nil {
		return status, err
	}
	conn, err := link.Dial(link.RoleCommand, settings.LinkPort, key)
	if err != nil {
		return status, err
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(respondTime))
	if err := conn.Write(map[string]string{"type": "status"}, link.MaxToFirefox); err != nil {
		return status, err
	}
	return status, conn.Read(&status, link.MaxFromFirefox)
}

// Status is the service's part of the status command.
type Status struct {
	Process  int           `json:"process"`
	Version  string        `json:"version"`
	Endpoint EndpointState `json:"endpoint"`
	Firefox  FirefoxState  `json:"firefox"`
}

func (s *Service) state() EndpointState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.endpoint
}

// report records the endpoint's state, and passes on what changed.
func (s *Service) report(problem error) {
	s.mu.Lock()
	s.endpoint.Error = ""
	if problem != nil {
		s.endpoint.Error = problem.Error()
	}
	s.endpoint.Warning = warning(s.endpoint.Listening, s.settings.Load().TokenRequired)
	now := s.endpoint
	s.mu.Unlock()

	before := s.reported
	s.reported = now
	if now == before {
		return
	}
	if now.Listening != before.Listening && now.Listening != "" {
		log.Printf("Listening on http://%s/mcp", now.Listening)
	}
	if now.Warning != before.Warning && now.Warning != "" {
		log.Print("Warning: ", now.Warning)
	}
	if now.Error != before.Error && now.Error != "" {
		log.Print("Error: ", now.Error)
	}
	s.tellFirefox()
}

func (s *Service) tellFirefox() {
	s.telling.Lock() // An older state must not arrive after a newer one.
	defer s.telling.Unlock()
	s.bridge.notify(struct {
		Type string `json:"type"`
		EndpointState
	}{"endpoint", s.state()})
}

func warning(listening string, tokenRequired bool) string {
	address, err := netip.ParseAddrPort(listening)
	switch {
	case err != nil:
		return ""
	case address.Addr().IsLoopback() && tokenRequired:
		return ""
	case address.Addr().IsLoopback():
		return "The token is off. Any program on this computer can control the browser."
	case tokenRequired:
		return "Reachable from other computers. Traffic is unencrypted, so use a private network or a TLS proxy."
	default:
		return "Reachable from other computers, and the token is off. Anyone who can reach the port controls the browser. " +
			"Traffic is unencrypted, so use a private network or a TLS proxy."
	}
}

func (s *Service) close() {
	s.bridge.cancelAll(errStopped)
	s.stopHTTP()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.links != nil {
		s.links.Close()
	}
}
