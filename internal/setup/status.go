package setup

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"text/tabwriter"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/config"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/program"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/service"
	"github.com/cjfreeze/agent-mcp-for-firefox/internal/state"
)

// piece is one line of the status. Fix is a command, or what the user must do.
type piece struct {
	Name    string `json:"name"`
	Working bool   `json:"working"`
	Detail  string `json:"detail,omitempty"`
	Fix     string `json:"fix,omitempty"`
}

const restartFirefox = "start Firefox, or restart it if it is open"

// runSetup names the copy only if the copy works, because then it is the one
// that runs this.
func runSetup() string {
	if command := program.Command(); command != app.Name {
		return "run: " + command + " setup"
	}
	return "run setup the way you did the first time"
}

func Status(args []string) error {
	flags := flag.NewFlagSet(app.Name+" status", flag.ExitOnError)
	asJSON := flags.Bool("json", false, "print JSON")
	flags.Parse(args)
	if flags.NArg() > 0 {
		return fmt.Errorf("status doesn't know what %q means. See: %s status -h", flags.Arg(0), app.Name)
	}

	pieces, err := inspect()
	if err != nil {
		return err
	}
	working := true
	for _, piece := range pieces {
		working = working && piece.Working
	}
	if *asJSON {
		encoder := json.NewEncoder(os.Stdout)
		encoder.SetIndent("", "  ")
		encoder.Encode(map[string]any{"working": working, "pieces": pieces})
	} else {
		printPieces(pieces)
	}
	if !working {
		return errors.New("not everything works yet")
	}
	return nil
}

func printPieces(pieces []piece) {
	table := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for _, piece := range pieces {
		state := "working"
		if !piece.Working {
			state = "NOT WORKING"
		}
		fmt.Fprintf(table, "%s\t%s\t%s\n", piece.Name, state, piece.Detail)
		if piece.Fix != "" {
			fmt.Fprintf(table, "\t\tTo fix: %s\n", piece.Fix)
		}
	}
	table.Flush()
}

func inspect() ([]piece, error) {
	record, err := state.Load()
	if err != nil {
		p := piece{Name: "Setup", Detail: "not done", Fix: "run this program again, with setup instead of status"}
		if !errors.Is(err, state.ErrNotSetUp) {
			p = broken(p, err.Error(), "delete that file, then "+runSetup())
		}
		return []piece{p}, nil
	}

	dir := record.Dir()
	status, serviceErr := service.Ask(dir)
	settings, configErr := config.Load(dir)
	return []piece{
		programPiece(record.Program),
		configPiece(dir, configErr, status.Firefox.Error),
		tokenPiece(dir, settings, configErr),
		filesPiece(configFolder(record.Firefox)),
		autostartPiece(record.Program, serviceErr == nil),
		servicePiece(dir, status, serviceErr, configErr),
		connectionPiece(status.Firefox),
		versionPiece(status.Firefox),
		accessPiece(status.Firefox),
	}, nil
}

func programPiece(copied state.Program) piece {
	p := piece{Name: "Program", Working: true, Detail: copied.Version + ", " + copied.Path}
	if err := program.Check(copied); err != nil {
		return broken(p, err.Error(), runSetup())
	}
	return p
}

func configPiece(dir state.Dir, err error, firefoxError string) piece {
	p := piece{Name: "Config", Working: true, Detail: dir.Config()}
	if _, missing := os.Stat(dir.Config()); missing != nil {
		return broken(p, missing.Error(), runSetup())
	}
	if err != nil && config.HasToken(dir) {
		return broken(p, err.Error(), "correct the file")
	}
	if firefoxError != "" {
		return broken(p, firefoxError, "correct the file")
	}
	return p
}

func tokenPiece(dir state.Dir, settings config.Endpoint, configErr error) piece {
	p := piece{Name: "Token", Working: true, Detail: dir.Token()}
	switch {
	case !config.HasToken(dir):
		return broken(p, dir.Token()+" is missing or too short", runSetup())
	case !isPrivate(dir.Token()) || !isPrivate(dir.LinkKey()):
		return broken(p, "other users of this computer can read the token or the private key", runSetup())
	case configErr == nil && !settings.TokenRequired:
		p.Detail = "not required, because token_required is off"
	}
	return p
}

func filesPiece(folder string) piece {
	p := piece{Name: "Firefox files", Working: true, Detail: folder}
	const most = 3
	problems := problemsIn(folder)
	if extra := len(problems) - most; extra > 0 {
		problems = append(problems[:most], fmt.Sprintf("and %d more", extra))
	}
	if len(problems) > 0 {
		return broken(p, strings.Join(problems, "; "), runSetup())
	}
	return p
}

func autostartPiece(copied state.Program, isRunning bool) piece {
	p := piece{Name: "Autostart", Working: true}
	if !hasAutostart() {
		p.Detail = "not available without systemd"
		if !isRunning {
			if program.Check(copied) != nil {
				return broken(p, p.Detail, runSetup())
			}
			return broken(p, p.Detail, "run: "+program.Invoke(copied.Path)+" serve")
		}
		return p
	}
	path, err := autostartPath()
	if err != nil {
		return broken(p, err.Error(), "")
	}
	p.Detail = path
	contents, err := findAutostart(path)
	if err != nil {
		return broken(p, err.Error(), "")
	}
	if contents == nil {
		return broken(p, path+" is missing", runSetup())
	}
	if string(contents) != string(autostartEntry(copied.Path)) {
		return broken(p, path+" was changed, or starts another copy of the program", runSetup())
	}
	if !isAutostartOn() {
		return broken(p, path+" is turned off, so the service won't start when you log in", runSetup())
	}
	return p
}

func servicePiece(dir state.Dir, status service.Status, err, configErr error) piece {
	p := piece{Name: "Port", Working: true, Detail: status.Endpoint.Listening}
	switch {
	case err != nil:
		return broken(p, "the service is not running: "+whyNotRunning(dir, err).Error(), runSetup())
	case configErr != nil:
		return broken(p, "every request is refused until the problem above is fixed", "")
	case status.Endpoint.Error != "":
		return broken(p, status.Endpoint.Error, "correct the settings")
	case status.Version != app.Version:
		return broken(p, "the service still runs version "+status.Version, runSetup())
	case status.Endpoint.Warning != "":
		p.Detail += ". " + status.Endpoint.Warning
	}
	return p
}

func connectionPiece(firefox service.FirefoxState) piece {
	p := piece{Name: "Connection", Working: true, Detail: "Firefox is connected"}
	if !firefox.Connected {
		return broken(p, "Firefox is not connected", restartFirefox)
	}
	return p
}

func versionPiece(firefox service.FirefoxState) piece {
	p := piece{Name: "Firefox restarted", Working: true, Detail: "it runs version " + firefox.Version}
	if !firefox.Connected {
		return broken(p, "unknown until Firefox connects", restartFirefox)
	}
	if firefox.Version != app.Version {
		return broken(p, "it still runs version "+firefox.Version, "restart Firefox")
	}
	return p
}

func accessPiece(firefox service.FirefoxState) piece {
	p := piece{Name: "Access", Working: true, Detail: "on"}
	switch {
	case !firefox.Connected:
		return broken(p, "unknown until Firefox connects", restartFirefox)
	case !firefox.Enabled:
		return broken(p, "off", "only the user can turn it on, with the toolbar button in Firefox")
	}
	return p
}

func broken(p piece, detail, fix string) piece {
	p.Working, p.Detail, p.Fix = false, detail, fix
	return p
}
