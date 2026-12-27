package service

import (
	"context"
	"encoding/json"
	"errors"
	"sync"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/link"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
)

// Result is a finished call, in MCP's own shape.
type Result struct {
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"isError"`
}

func failure(text string) Result {
	content, _ := json.Marshal([]map[string]string{{"type": "text", "text": text}})
	return Result{Content: content, IsError: true}
}

// Call is a request for Firefox. Type is "call" for tools and "fill" for the
// command line, so that no MCP request can turn into a fill.
type Call struct {
	Type      string          `json:"type"`
	ID        uint64          `json:"id"`
	Tool      string          `json:"tool,omitempty"`
	Arguments json.RawMessage `json:"arguments"`
}

// FirefoxState is what Firefox last said about itself.
type FirefoxState struct {
	Connected bool   `json:"connected"`
	Version   string `json:"version"`
	Enabled   bool   `json:"enabled"`
	Error     string `json:"error,omitempty"`
}

// bridge passes calls to the connected Firefox and matches up the results.
type bridge struct {
	mu      sync.Mutex
	conn    *link.Conn
	state   FirefoxState
	lastID  uint64
	pending map[uint64]pending
}

type pending struct {
	done   chan Result
	cancel context.CancelCauseFunc
}

func newBridge() *bridge { return &bridge{pending: map[uint64]pending{}} }

const (
	accessChanged = "The access settings changed."
	unconfirmed   = " Unconfirmed: the action may have happened."
)

var (
	errRevoked  = errors.New(accessChanged + unconfirmed)
	errStopped  = errors.New("The service was stopped." + unconfirmed)
	errTimeout  = errors.New("Firefox did not answer in time." + unconfirmed)
	errLostLink = errors.New("The connection to Firefox was lost." + unconfirmed)
)

// call runs one request. admitted is checked after the call is registered, so
// a settings change can't slip between the check and cancelAll.
func (b *bridge) call(ctx context.Context, call Call, admitted func() bool) Result {
	ctx, stop := context.WithTimeoutCause(ctx, callTime, errTimeout)
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan Result, 1)

	b.mu.Lock()
	conn := b.conn
	if conn == nil {
		b.mu.Unlock()
		return failure("Firefox is not running or not connected. Start Firefox, or run: " + program.Command() + " status")
	}
	if version := b.state.Version; version != "" && version != app.Version {
		b.mu.Unlock()
		return failure("Firefox still runs version " + version + ". Ask the user to restart Firefox to finish the update.")
	}
	b.lastID++
	call.ID = b.lastID
	b.pending[call.ID] = pending{done, cancel}
	b.mu.Unlock()
	defer b.forget(call.ID)

	if !admitted() {
		return failure(accessChanged + " Nothing was done.")
	}
	if err := conn.Write(call, link.MaxToFirefox); errors.Is(err, link.ErrTooLarge) {
		return failure("The request is too large.")
	} else if err != nil {
		conn.Close()
		return failure(errLostLink.Error())
	}

	select {
	case result := <-done:
		return result
	case <-ctx.Done():
		conn.Write(map[string]any{"type": "cancel", "id": call.ID}, link.MaxToFirefox)
		return failure(context.Cause(ctx).Error())
	}
}

func (b *bridge) forget(id uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.pending, id)
}

// cancelAll ends every running call.
func (b *bridge) cancelAll(cause error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cancelPending(cause)
}

func (b *bridge) cancelPending(cause error) {
	for _, p := range b.pending {
		p.cancel(cause)
	}
}

// serve reads from Firefox until it disconnects. A new connection replaces an
// older one. It calls connected once messages can be sent.
func (b *bridge) serve(conn *link.Conn, connected func()) {
	b.mu.Lock()
	if b.conn != nil {
		b.conn.Close()
		b.cancelPending(errLostLink)
	}
	b.conn, b.state = conn, FirefoxState{Connected: true}
	b.mu.Unlock()
	connected()

	for {
		var message struct {
			Type string `json:"type"`
			ID   uint64 `json:"id"`
			Result
			FirefoxState
		}
		if err := conn.Read(&message, link.MaxFromFirefox); err != nil {
			break
		}
		b.mu.Lock()
		if b.conn != conn {
			b.mu.Unlock()
			break
		}
		switch message.Type {
		case "result":
			if p, ok := b.pending[message.ID]; ok {
				p.done <- message.Result
				delete(b.pending, message.ID)
			}
		case "state":
			b.state = message.FirefoxState
			b.state.Connected = true
		}
		b.mu.Unlock()
	}

	conn.Close()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.conn == conn {
		b.cancelPending(errLostLink)
		b.conn, b.state = nil, FirefoxState{}
	}
}

func (b *bridge) notify(message any) {
	b.mu.Lock()
	conn := b.conn
	b.mu.Unlock()
	if conn != nil {
		conn.Write(message, link.MaxToFirefox)
	}
}

func (b *bridge) firefox() FirefoxState {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state
}
