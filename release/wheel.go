package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/cjfreeze/agent-mcp-for-firefox/internal/app"
)

// The format: https://packaging.python.org/en/latest/specifications/binary-distribution-format/

var wheelPrefix = strings.ReplaceAll(app.Name, "-", "_") + "-" + app.Version

func wheelName(t target) string {
	return wheelPrefix + "-py3-none-" + strings.Join(t.wheel, ".") + ".whl"
}

// wheel holds only the program, which installers put next to Python's own.
func wheel(t target, program file, readme []byte, licenses []file) []byte {
	info := wheelPrefix + ".dist-info/"
	var metadata, tags, record bytes.Buffer
	fmt.Fprintf(&metadata, "Metadata-Version: 2.4\nName: %s\nVersion: %s\nSummary: %s\nLicense-Expression: %s\n",
		app.Name, app.Version, description, license)
	for _, f := range licenses {
		fmt.Fprintf(&metadata, "License-File: %s\n", f.name)
	}
	fmt.Fprintf(&metadata, "Project-URL: Repository, %s\nRequires-Python: >=3.8\nDescription-Content-Type: text/markdown\n\n%s", repository, readme)
	fmt.Fprint(&tags, "Wheel-Version: 1.0\nGenerator: "+app.Name+"\nRoot-Is-Purelib: false\n")
	for _, platform := range t.wheel {
		fmt.Fprintf(&tags, "Tag: py3-none-%s\n", platform)
	}

	program.name = wheelPrefix + ".data/scripts/" + program.name
	files := []file{program, {name: info + "METADATA", contents: metadata.Bytes()}, {name: info + "WHEEL", contents: tags.Bytes()}}
	for _, f := range licenses {
		f.name = info + "licenses/" + f.name
		files = append(files, f)
	}
	for _, f := range files {
		hash := sha256.Sum256(f.contents)
		fmt.Fprintf(&record, "%s,sha256=%s,%d\n", f.name, base64.RawURLEncoding.EncodeToString(hash[:]), len(f.contents))
	}
	fmt.Fprintf(&record, "%sRECORD,,\n", info)
	return zipped("", append(files, file{name: info + "RECORD", contents: record.Bytes()}))
}
