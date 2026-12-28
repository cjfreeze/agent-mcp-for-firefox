# Agent MCP for Firefox

[![Test](https://github.com/cjfreeze/agent-mcp-for-firefox/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/cjfreeze/agent-mcp-for-firefox/actions/workflows/test.yml)
[![Firefox 153+](https://img.shields.io/badge/Firefox-153%2B-FF7139?logo=firefoxbrowser&logoColor=white)](#limits)
[![Latest release](https://img.shields.io/github/v/release/cjfreeze/agent-mcp-for-firefox)](https://github.com/cjfreeze/agent-mcp-for-firefox/releases/latest)
[![Go Report Card](https://goreportcard.com/badge/github.com/cjfreeze/agent-mcp-for-firefox)](https://goreportcard.com/report/github.com/cjfreeze/agent-mcp-for-firefox)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache_2.0-blue)](LICENSE)

**Give your agent your browser, not your computer. And only when you want to.**

An [MCP](https://modelcontextprotocol.io) server for the Firefox you already use. Agents work in background tabs, signed in as you, while you keep browsing.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/tab-menu-dark.png">
  <img src="docs/tab-menu-light.png" alt="A tab's menu in Firefox with Agent access open: Off, Read only and Full">
</picture>

- Agents only see the tabs they open. To share one of yours, right-click it and pick **Agent access**.
- Right-click something on a page and pick **Point agent at this**, then ask about it. If the tab isn't shared yet, the item says so and shares it read-only.
- Firefox asks you before an agent uses a new site.
- The toolbar button stops all agents at once.
- Agents can fill your saved logins and cards without being shown the password or card number. This is off by default.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/agent-at-work-dark.png">
  <img src="docs/agent-at-work-light.png" alt="A tab the agent works in, with a bar under the tab and an outline around the button it uses">
</picture>

It's a script that runs inside Firefox, loaded through [AutoConfig](https://support.mozilla.org/en-US/kb/customizing-firefox-using-autoconfig). You don't need an extension or a patched browser, but the script has the browser's full rights, so read [SECURITY.md](SECURITY.md) first.

Here is [how it compares](docs/comparison.md) to extensions, Mozilla's own MCP server and modified browsers.

## Install

You need Firefox 153 or newer [from Mozilla](https://www.mozilla.org/firefox/). On Ubuntu, that means [the .deb package](https://support.mozilla.org/en-US/kb/install-firefox-linux), because the preinstalled Snap is barely tested.

**Linux** (for arm64, change the first line to `linux-arm64`)

```sh
name=agent-mcp-for-firefox-0.1.0-linux-x64
from=https://github.com/cjfreeze/agent-mcp-for-firefox/releases/download/v0.1.0
curl -fL -O "$from/$name.tar.gz" -O "$from/SHA256SUMS"
sha256sum --check --ignore-missing SHA256SUMS && tar -xzf "$name.tar.gz" && "$name/agent-mcp-for-firefox" setup
```

**macOS** 13 or newer (for Intel, change the first line to `macos-x64`)

```sh
name=agent-mcp-for-firefox-0.1.0-macos-arm64
from=https://github.com/cjfreeze/agent-mcp-for-firefox/releases/download/v0.1.0
curl -fL -O "$from/$name.tar.gz" -O "$from/SHA256SUMS"
shasum -a 256 --check --ignore-missing SHA256SUMS && tar -xzf "$name.tar.gz" && "$name/agent-mcp-for-firefox" setup
```

**Windows**, in PowerShell

```powershell
$name = "agent-mcp-for-firefox-0.1.0-windows-x64"
$from = "https://github.com/cjfreeze/agent-mcp-for-firefox/releases/download/v0.1.0"
curl.exe -fL -O "$from/$name.zip" -O "$from/SHA256SUMS"
$sum = (certutil -hashfile "$name.zip" SHA256)[1]
if (Select-String -Quiet $sum SHA256SUMS) { tar.exe -xf "$name.zip"; if ($?) { & ".\$name\agent-mcp-for-firefox.exe" setup } } else { "The checksum is wrong." }
```

Setup shows what it will change and asks before it does. It may need administrator rights, or on macOS a permission that it helps you turn on.

Then restart Firefox (on macOS, quit it with Cmd+Q) and add the configuration that setup printed to your agent:

```json
{
  "mcpServers": {
    "firefox": {
      "type": "http",
      "url": "http://127.0.0.1:28417/mcp",
      "headers": { "Authorization": "Bearer YOUR_TOKEN" }
    }
  }
}
```

If something doesn't work, run `status`. It checks every part and tells you how to fix it.

| | |
|---|---|
| Linux | `~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox status` |
| macOS | `~/Library/Application\ Support/agent-mcp-for-firefox/agent-mcp-for-firefox status` |
| Windows | `& "$env:LOCALAPPDATA\agent-mcp-for-firefox\agent-mcp-for-firefox.exe" status` |

To remove it, run the same command with `uninstall`. To update, install the new version over the old one and restart Firefox.

## Settings

Open them from the arrow next to the toolbar button. You can allow or block sites, share all your tabs, and turn on saved logins, cards, file uploads and scripts. The [reference](docs/reference.md) lists every setting and tool.

## Limits

- A Firefox update can break this. It uses parts of Firefox that Mozilla may change at any time.
- Any program running as you can change the settings, including an agent with a shell.
- Agents can't see or open private windows, Firefox's own pages or local files.
- It doesn't solve CAPTCHAs or try to get around bot detection.

Tested on Linux, macOS 26 on Apple silicon, and Windows. [More on what's tested and what isn't](docs/reference.md#tested-versions).

## License

[Apache 2.0](LICENSE). Not affiliated with Mozilla. Firefox is a trademark of the Mozilla Foundation.
