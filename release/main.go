// Command release builds the packages of a version into the dist folder.
// The same source and Go version always give the same files, except for the
// signatures on the programs for macOS.
package main

import (
	"bytes"
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

const (
	repository  = "https://github.com/cjfreeze/agent-mcp-for-firefox"
	description = "Lets an AI agent use the Firefox you already have, with your permission"
	license     = "Apache-2.0"
)

// target is a system that gets a finished program.
type target struct {
	goos, goarch string
	// label names the archive.
	label string
	// node is what Node.js calls the system and the processor.
	node [2]string
	// wheel lists the platform tags for Python. The program is static, so it
	// works with both of Linux's C libraries.
	wheel []string
}

var targets = []target{
	{"linux", "amd64", "linux-x64", [2]string{"linux", "x64"}, []string{"manylinux2014_x86_64", "manylinux_2_17_x86_64", "musllinux_1_1_x86_64"}},
	{"linux", "arm64", "linux-arm64", [2]string{"linux", "arm64"}, []string{"manylinux2014_aarch64", "manylinux_2_17_aarch64", "musllinux_1_1_aarch64"}},
	{"darwin", "arm64", "macos-arm64", [2]string{"darwin", "arm64"}, []string{"macosx_13_0_arm64"}},
	{"darwin", "amd64", "macos-x64", [2]string{"darwin", "x64"}, []string{"macosx_13_0_x86_64"}},
	{"windows", "amd64", "windows-x64", [2]string{"win32", "x64"}, []string{"win_amd64"}},
}

func (t target) name() string { return app.Name + "-" + t.node[0] + "-" + t.node[1] }

//go:embed LICENSE-go
var goLicense []byte

func main() {
	signer := flag.String("sign-macos", "", "`certificate` that signs the programs for macOS. Needs a Mac")
	flag.Parse()
	if err := release("dist", *signer); err != nil {
		fmt.Fprintln(os.Stderr, "release:", err)
		os.Exit(1)
	}
}

func release(folder, signer string) error {
	if info, err := os.Lstat(folder); err == nil && !info.IsDir() {
		return fmt.Errorf("%s is not a folder of its own. Move it away first", folder)
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		return err
	}
	readme = absoluteLinks(readme)
	licenses := []file{{name: "LICENSE-go", contents: goLicense}}
	for _, name := range []string{"LICENSE", "NOTICE"} {
		contents, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		licenses = append(licenses, file{name: name, contents: contents})
	}

	output := map[string][]byte{"npm/" + app.Name + "-" + app.Version + ".tgz": npmMain(readme, licenses)}
	var sums strings.Builder
	for _, t := range targets {
		program, err := build(t, signer)
		if err != nil {
			return err
		}
		output["npm/"+t.name()+"-"+app.Version+".tgz"] = npmProgram(t, program, licenses)
		output["pypi/"+wheelName(t)] = wheel(t, program, readme, licenses)

		name := app.Name + "-" + app.Version + "-" + t.label
		files := append([]file{program, {name: "README.md", contents: readme}}, licenses...)
		archive, contents := name+".tar.gz", tarball(name, files)
		if t.goos == "windows" {
			archive, contents = name+".zip", zipped(name, files)
		}
		output["github/"+archive] = contents
		fmt.Fprintf(&sums, "%s  %s\n", sum(contents), archive)
	}
	output["github/SHA256SUMS"] = []byte(sums.String())

	for _, name := range []string{"npm", "pypi", "github"} {
		if err := os.RemoveAll(filepath.Join(folder, name)); err != nil {
			return err
		}
	}
	for name, contents := range output {
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, contents, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func build(t target, signer string) (file, error) {
	folder, err := os.MkdirTemp("", "")
	if err != nil {
		return file{}, err
	}
	defer os.RemoveAll(folder)
	name := app.Name
	if t.goos == "windows" {
		name += ".exe"
	}
	path := filepath.Join(folder, name)
	command := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", path, strings.TrimPrefix(repository, "https://"))
	command.Env = append(os.Environ(), "GOOS="+t.goos, "GOARCH="+t.goarch, "CGO_ENABLED=0", "GOFLAGS=", "GOAMD64=v1", "GOARM64=v8.0")
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return file{}, fmt.Errorf("building for %s/%s: %w", t.goos, t.goarch, err)
	}
	if t.goos == "darwin" && signer != "" {
		if err := sign(path, signer); err != nil {
			return file{}, err
		}
	}
	contents, err := os.ReadFile(path)
	return file{name: name, contents: contents, isProgram: true}, err
}

// sign adds a signature that Apple's notary service accepts. macOS recognizes
// a later version by the identifier and the certificate.
func sign(path, signer string) error {
	command := exec.Command("codesign", "--sign", signer, "--identifier", "io.github.cjfreeze."+app.Name, "--options", "runtime", "--timestamp", "--force", path)
	command.Stderr = os.Stderr
	if err := command.Run(); err != nil {
		return fmt.Errorf("signing %s: %w", path, err)
	}
	return nil
}

// absoluteLinks makes the README's links to other files work outside the
// repository.
func absoluteLinks(readme []byte) []byte {
	raw := strings.Replace(repository, "github.com", "raw.githubusercontent.com", 1) + "/v" + app.Version + "/docs/"
	blob := repository + "/blob/v" + app.Version + "/"
	for from, to := range map[string]string{
		`src="docs/`:     `src="` + raw,
		`srcset="docs/`:  `srcset="` + raw,
		"](docs/":        "](" + blob + "docs/",
		"](SECURITY.md)": "](" + blob + "SECURITY.md)",
		"](LICENSE)":     "](" + blob + "LICENSE)",
	} {
		readme = bytes.ReplaceAll(readme, []byte(from), []byte(to))
	}
	return readme
}
