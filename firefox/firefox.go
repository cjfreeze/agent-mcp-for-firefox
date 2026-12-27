// Package firefox holds the files that setup installs into Firefox.
package firefox

import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

//go:embed tools.json
var Tools []byte

//go:embed autoconfig.cfg autoconfig.js script
var files embed.FS

var names = strings.NewReplacer("%NAME%", app.Name, "%DISPLAY_NAME%", app.DisplayName, "%VERSION%", app.Version)

// Files returns what to install, by path inside Firefox's configuration folder.
func Files() map[string][]byte {
	installed := map[string][]byte{}
	fs.WalkDir(files, ".", func(file string, entry fs.DirEntry, _ error) error {
		if entry.IsDir() {
			return nil
		}
		contents, err := files.ReadFile(file)
		if err != nil {
			panic(err)
		}
		installed[installedPath(file)] = []byte(names.Replace(string(contents)))
		return nil
	})
	return installed
}

func installedPath(file string) string {
	switch file {
	case "autoconfig.cfg":
		return app.Name + ".cfg"
	case "autoconfig.js":
		return path.Join("defaults/pref", app.Name+".js")
	default:
		return path.Join(app.Name, strings.TrimPrefix(file, "script/"))
	}
}
