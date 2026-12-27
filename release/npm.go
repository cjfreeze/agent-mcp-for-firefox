package main

import (
	"bytes"
	_ "embed"
	"encoding/json"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

//go:embed npm.js
var npmScript []byte

// npmMain is the package that users name. npm installs the program for their
// system along with it, and npm.js starts that.
func npmMain(readme []byte, licenses []file) []byte {
	programs := map[string]string{}
	for _, t := range targets {
		programs[t.name()] = app.Version
	}
	return npmPackage(map[string]any{
		"name":                 app.Name,
		"description":          description,
		"keywords":             []string{"mcp", "firefox", "agent", "browser"},
		"bin":                  map[string]string{app.Name: "npm.js"},
		"engines":              map[string]string{"node": ">=18"},
		"optionalDependencies": programs,
	}, append([]file{{name: "npm.js", contents: npmScript, isProgram: true}, {name: "README.md", contents: readme}}, licenses...))
}

func npmProgram(t target, program file, licenses []file) []byte {
	return npmPackage(map[string]any{
		"name":        t.name(),
		"description": "The program in " + app.Name + " for " + t.node[0] + "-" + t.node[1] + ". Install that package instead.",
		"os":          []string{t.node[0]},
		"cpu":         []string{t.node[1]},
	}, append([]file{program}, licenses...))
}

func npmPackage(description map[string]any, files []file) []byte {
	description["version"] = app.Version
	description["license"] = license
	description["homepage"] = repository
	description["repository"] = map[string]string{"type": "git", "url": "git+" + repository + ".git"}
	var text bytes.Buffer
	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	must(encoder.Encode(description))
	return tarball("package", append([]file{{name: "package.json", contents: text.Bytes()}}, files...))
}
