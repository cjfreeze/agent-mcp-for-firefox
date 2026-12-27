package test

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"
)

// marionette is Firefox's own remote control. The tests use it to do what the
// user would do, and to look at the result independently of our tools.
type marionette struct {
	conn   net.Conn
	reader *bufio.Reader
	lastID int
}

func connectMarionette(port string) (*marionette, error) {
	conn, err := net.Dial("tcp", "127.0.0.1:"+port)
	if err != nil {
		return nil, err
	}
	m := &marionette{conn: conn, reader: bufio.NewReader(conn)}
	if _, err := m.receive(); err != nil {
		return nil, err
	}
	if err := m.command("WebDriver:NewSession", map[string]any{"unhandledPromptBehavior": "ignore"}, nil); err != nil {
		return nil, err
	}
	return m, m.command("Marionette:SetContext", map[string]any{"value": "chrome"}, nil)
}

func (m *marionette) receive() ([]byte, error) {
	m.conn.SetReadDeadline(time.Now().Add(time.Minute))
	length, err := m.reader.ReadString(':')
	if err != nil {
		return nil, err
	}
	size, err := strconv.Atoi(strings.TrimSuffix(length, ":"))
	if err != nil {
		return nil, err
	}
	message := make([]byte, size)
	_, err = io.ReadFull(m.reader, message)
	return message, err
}

func (m *marionette) command(name string, params any, result any) error {
	m.lastID++
	message, err := json.Marshal([]any{0, m.lastID, name, params})
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(m.conn, "%d:%s", len(message), message); err != nil {
		return err
	}
	answer, err := m.receive()
	if err != nil {
		return err
	}
	var parts [4]json.RawMessage
	if err := json.Unmarshal(answer, &parts); err != nil {
		return err
	}
	if string(parts[2]) != "null" {
		return fmt.Errorf("%s: %s", name, parts[2])
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(parts[3], &struct{ Value any }{result})
}

// run evaluates the body of an async function in Firefox's own window.
func (m *marionette) run(body string, result any, args ...any) error {
	if args == nil {
		args = []any{}
	}
	return m.command("WebDriver:ExecuteAsyncScript", map[string]any{
		"script": "const args = [...arguments]; const done = args.pop(); (async () => {" + body +
			"})().then((value) => done({ value }), (error) => done({ error: `${error}\n${error.stack}` }))",
		"args":       args,
		"newSandbox": true,
	}, &outcome{result})
}

// inTab runs a script as part of a tab's page, or of its first frame.
func (m *marionette) inTab(handle string, frame bool, script string, result any) error {
	steps := []func() error{
		func() error {
			return m.command("WebDriver:SwitchToWindow", args{"handle": handle, "focus": false}, nil)
		},
		func() error { return m.command("Marionette:SetContext", args{"value": "content"}, nil) },
		func() error { return m.command("WebDriver:SwitchToFrame", args{"id": 0}, nil) },
	}
	if !frame {
		steps = steps[:2]
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	err := m.command("WebDriver:ExecuteScript", args{"script": script, "args": []any{}, "sandbox": nil}, result)
	return errors.Join(err, m.command("Marionette:SetContext", args{"value": "chrome"}, nil))
}

func (m *marionette) inContent(action func() error) error {
	return errors.Join(
		m.command("Marionette:SetContext", args{"value": "content"}, nil),
		action(),
		m.command("Marionette:SetContext", args{"value": "chrome"}, nil),
	)
}

type outcome struct{ value any }

func (o *outcome) UnmarshalJSON(data []byte) error {
	var answer struct {
		Value json.RawMessage
		Error string
	}
	if err := json.Unmarshal(data, &answer); err != nil {
		return err
	}
	if answer.Error != "" {
		return fmt.Errorf("script failed: %s", answer.Error)
	}
	if o.value == nil || answer.Value == nil {
		return nil
	}
	return json.Unmarshal(answer.Value, o.value)
}
