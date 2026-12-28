package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"unicode/utf8"

	"golang.org/x/term"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/config"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/link"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/service"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const fillUsage = `Usage: %s fill --tab TAB --field REF

Fills a secret into a field of a page, without showing it to the agent. TAB is
a tab id, and REF an element from the latest snapshot, such as e12.

The value is read from a pipe, without its final line break. Without a pipe it
is asked for, and doesn't show while you type.
`

// fill never repeats its arguments, since one might be the secret itself.
func fill(args []string) error {
	flags := flag.NewFlagSet("", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	tab := flags.String("tab", "", "")
	field := flags.String("field", "", "")
	err := flags.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fmt.Printf(fillUsage, program.Command())
		return nil
	}
	if err != nil || flags.NArg() > 0 || *tab == "" || *field == "" {
		return errors.New("fill needs --tab and --field, and nothing else. The value can't be an argument: pipe it in, or type it when asked")
	}

	record, err := state.Load()
	if err != nil {
		return err
	}
	settings, err := config.Load(record.Dir())
	if err != nil {
		return err
	}
	key, err := link.ReadKey(record.Dir().LinkKey())
	if err != nil {
		return err
	}
	value, err := readSecret()
	if err != nil {
		return err
	}

	conn, err := link.Dial(link.RoleCommand, settings.LinkPort, key)
	if err != nil {
		return fmt.Errorf("can't reach the service: %w", err)
	}
	defer conn.Close()
	request := map[string]any{
		"type":      "fill",
		"arguments": map[string]string{"tab": *tab, "field": *field, "value": value},
	}
	if err := conn.Write(request, link.MaxToFirefox); err != nil {
		return err
	}
	var result service.Result
	var content []struct{ Text string }
	if err := conn.Read(&result, link.MaxFromFirefox); err != nil {
		return fmt.Errorf("lost the connection to the service. The field may have been filled: %w", err)
	}
	if err := json.Unmarshal(result.Content, &content); err != nil || len(content) == 0 {
		return errors.New("the service sent an answer that makes no sense")
	}
	if result.IsError {
		return errors.New(content[0].Text)
	}
	fmt.Println(content[0].Text)
	return nil
}

func readSecret() (string, error) {
	input := int(os.Stdin.Fd())
	var value []byte
	var err error
	if term.IsTerminal(input) {
		value, err = askSecret(input)
	} else if isUnknownTerminal() {
		return "", errors.New("this terminal can't hide what you type. Use PowerShell or the Command Prompt, or pipe the value in")
	} else {
		value, err = io.ReadAll(io.LimitReader(os.Stdin, link.MaxToFirefox))
	}
	if err != nil {
		return "", err
	}
	if !utf8.Valid(value) {
		return "", errors.New("the value is not valid UTF-8 text")
	}
	text := strings.TrimSuffix(strings.TrimSuffix(string(value), "\n"), "\r")
	if text == "" {
		return "", errors.New("the value is empty")
	}
	return text, nil
}

func askSecret(terminal int) ([]byte, error) {
	before, err := term.GetState(terminal)
	if err != nil {
		return nil, err
	}
	interrupted := make(chan os.Signal, 1)
	signal.Notify(interrupted, os.Interrupt)
	defer signal.Stop(interrupted)
	go func() {
		<-interrupted
		term.Restore(terminal, before)
		fmt.Fprintln(os.Stderr)
		os.Exit(1)
	}()
	fmt.Fprint(os.Stderr, "Value (hidden): ")
	defer fmt.Fprintln(os.Stderr)
	return term.ReadPassword(terminal)
}
