package service

import (
	"net"
	"sync"
	"time"
)

// newcomers holds connections that have yet to show who they are. If there are
// too many, the oldest makes room, so that silent ones can't lock others out.
type newcomers chan newcomer

type newcomer struct {
	conn net.Conn
	over <-chan struct{}
	due  time.Time
}

// add returns a channel to close once the connection is accepted or gone.
func (n newcomers) add(conn net.Conn) chan struct{} {
	if len(n) == cap(n) {
		(<-n).finish()
	}
	over := make(chan struct{})
	n <- newcomer{conn, over, time.Now().Add(newcomerTime)}
	return over
}

// finish waits until the newcomer's time is over, and closes it if it is still one.
func (n newcomer) finish() {
	select {
	case <-n.over:
	case <-time.After(time.Until(n.due)):
	}
	select {
	case <-n.over: // It may be in use now.
	default:
		n.conn.Close()
	}
}

// httpListener lets agents in separately from connections that haven't sent an
// accepted request yet.
type httpListener struct {
	net.Listener
	newcomers newcomers
	agents    chan struct{}
}

func newHTTPListener(listener net.Listener) *httpListener {
	return &httpListener{listener, make(newcomers, maxHTTPNewcomers), make(chan struct{}, maxAgents)}
}

func (l *httpListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &httpConn{Conn: conn, over: l.newcomers.add(conn), agents: l.agents}, nil
}

type httpConn struct {
	net.Conn
	over   chan struct{}
	agents chan struct{}

	mu              sync.Mutex
	isAgent, isGone bool
}

// admit counts the connection as an agent's. It fails if there are too many.
func (c *httpConn) admit() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.isAgent || c.isGone {
		return c.isAgent
	}
	select {
	case c.agents <- struct{}{}:
		c.isAgent = true
		close(c.over)
		return true
	default:
		return false
	}
}

func (c *httpConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.isGone {
		c.isGone = true
		if c.isAgent {
			<-c.agents
		} else {
			close(c.over)
		}
	}
	return c.Conn.Close()
}
