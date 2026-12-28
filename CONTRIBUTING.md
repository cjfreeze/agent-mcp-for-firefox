# Contributing

Bug reports and small, focused changes are welcome. For anything bigger, open an issue first.

Out of scope for good: imitating a person, avoiding detection, solving CAPTCHAs, and browsers other than Firefox.

## Layout

| | |
|---|---|
| `main.go`, `fill.go` | the commands |
| `internal/service` | MCP over HTTP, and the connection to Firefox |
| `internal/link` | the authenticated connection itself |
| `internal/setup` | setup, status and uninstall; one file per system |
| `internal/program` | the lasting copy of the program, which setup makes |
| `firefox/tools.json` | what agents see of each tool |
| `firefox/script` | what runs inside Firefox: `tools/` in the browser, `page/` in the pages |
| `test` | tests of the real program in a real Firefox |
| `release` | builds the archives for the releases page into `dist`, and packages for npm and PyPI, which are not published yet |

The rules for sites and tabs are in `permissions.sys.mjs`. Nothing a page sends back is trusted.

## Checks

You need Go 1.27 or newer and [Biome](https://biomejs.dev) 2.6.12.

```sh
gofmt -l .
go vet ./...
biome check .
go test ./internal/...
FIREFOX=/path/to/firefox go test -count=1 -timeout 25m ./test
```

The last one starts Firefox in new profiles. It installs the script in `/etc/firefox`, which must be empty and writable, so use a container or a spare machine. On Windows and macOS it uses the folder of the Firefox you name, so give it a copy, and on Windows an account that doesn't have this program set up. On macOS, set `TMPDIR` to a folder whose path has no links. Add `-run TestTyping` for one test, and `HEADED=1` to watch. `UPDATE=1 … -run TestFirefoxUpdate` lets an older Firefox update itself and checks that everything still works.

`release/check.sh` builds the packages and tries them. It needs npm and Python 3.

The same source and Go version give the same files, except for the signatures on the programs for macOS. To compare one with your own build, run `codesign --remove-signature FILE && codesign --sign - --identifier x FILE` on both, on a Mac. Then they are identical.

A change in behavior needs a test. Comment only what the code can't say.

## Dependencies

- [`golang.org/x/term`](https://pkg.go.dev/golang.org/x/term), with `golang.org/x/sys`, hides what you type in `fill`. On Windows, `x/sys` also sets who may read a file and starts the service at login. The standard library can't do either.
