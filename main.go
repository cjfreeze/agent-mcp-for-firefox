// Command agent-mcp-for-firefox lets an AI agent use the user's own Firefox.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/service"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/setup"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

const usage = `%s

Usage: %s <command>

  setup      choose a Firefox and install into it
  status     show what works and how to fix what doesn't
  uninstall  remove everything setup added
  serve      run the MCP server (setup starts it for you)
  fill       type a secret into a page without showing it to the agent

Run a command with -h for its options.
`

var commands = map[string]func(args []string) error{
	"setup":        setup.Setup,
	"status":       setup.Status,
	"uninstall":    setup.Uninstall,
	"serve":        serve,
	"fill":         fill,
	"system-files": setup.SystemFiles, // Used by setup and uninstall.
}

func main() {
	if len(os.Args) < 2 || commands[os.Args[1]] == nil {
		fmt.Fprintf(os.Stderr, usage, app.DisplayName, app.Name)
		os.Exit(2)
	}
	if os.Args[1] != "setup" && os.Args[1] != "system-files" {
		program.HandOver()
	}
	if err := commands[os.Args[1]](os.Args[2:]); err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", app.Name, err)
		os.Exit(1)
	}
}

func serve([]string) error {
	leaveConsole()
	record, err := state.Load()
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return service.New(record.Dir()).Run(ctx)
}
