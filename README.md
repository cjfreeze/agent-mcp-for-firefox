# Agent MCP for Firefox

[![Test](https://github.com/cjfreeze/agent-mcp-for-firefox/actions/workflows/test.yml/badge.svg?branch=main)](https://github.com/cjfreeze/agent-mcp-for-firefox/actions/workflows/test.yml)
[![Firefox 153+](https://img.shields.io/badge/Firefox-153%2B-FF7139?logo=firefoxbrowser&logoColor=white)](#limits)
[![Latest release](https://img.shields.io/github/v/release/cjfreeze/agent-mcp-for-firefox)](https://github.com/cjfreeze/agent-mcp-for-firefox/releases/latest)
[![Go Report Card](https://goreportcard.com/badge/github.com/cjfreeze/agent-mcp-for-firefox)](https://goreportcard.com/report/github.com/cjfreeze/agent-mcp-for-firefox)
[![License: Apache 2.0](https://img.shields.io/badge/license-Apache_2.0-blue)](LICENSE)

**Give your agent your browser, not your computer. And only when you want to.**

Drop it into the Firefox you already have, and your agent can use your browser at the same time as you, as if it were you, including filling saved passwords if you let it.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/tab-menu-dark.png">
  <img src="docs/tab-menu-light.png" alt="A tab's menu in Firefox with Agent access open: Off, Read only and Full">
</picture>

- **You decide what it sees.** At first the agent sees only tabs it opened itself. To share one of yours, right-click the tab and choose **Agent access**: **Read only**, **Full** or **Off**. That lasts until the tab closes or Firefox restarts.
- **You can point.** Right-click something on a page and choose **Point agent at this**, then ask about "this". In a tab you haven't shared, the item shares it read-only first.
- **You see where it is.** Its own tabs carry a window icon, and tabs you share an eye. A bar moves under the tab it is working in, and an outline shows the element it reads or uses.
- **It asks first.** Firefox asks you before the agent uses a site: allow once, always or never.
- **One click stops it.** The toolbar button turns everything off, including calls that are running. It stays off until you turn it on.

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/agent-at-work-dark.png">
  <img src="docs/agent-at-work-light.png" alt="A tab the agent works in, with a bar under the tab and an outline around the button it uses">
</picture>

Computer-use tools work from screenshots and take over the mouse. This reads the page directly and works in background tabs, so you can keep using Firefox. For anything outside the browser, computer use is still the right tool.

It is an [MCP](https://modelcontextprotocol.io) server that runs on your computer. Firefox itself does the work: a script runs inside it with the browser's own rights, loaded through [AutoConfig](https://support.mozilla.org/en-US/kb/customizing-firefox-using-autoconfig), Mozilla's mechanism for administrators. There is no extension and no patched browser. Read [SECURITY.md](SECURITY.md) before you install it.

## How it compares

Checked on 2026-12-26.

| Approach | Real input events | Your own signed-in browser | Unmodified Firefox | Fills saved logins |
|---|---|---|---|---|
| This project | yes | yes | yes | yes |
| Extension in Firefox | no [1] | yes | yes | no [2] |
| [Mozilla's Firefox MCP](https://github.com/mozilla/firefox-mcp) | yes [3] | possible, not advised [4] | yes | no tool listed [5] |
| [camoufox-mcp](https://github.com/whit3rabbit/camoufox-mcp), with a modified browser | yes [6] | no, a separate browser | no | no tool listed [7] |

"Real" means that a page sees [`isTrusted`](https://developer.mozilla.org/en-US/docs/Web/API/Event/isTrusted) as `true`, as it does for your own clicks and keys.

1. Tested on 162.0.2. [One project](https://github.com/Antoniojesus122/firefox-mcp) gets real events through an experimental extension API, on Developer Edition and Nightly only.
2. The [WebExtension APIs](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/API) give no access to saved passwords. Tested on 162.0.2.
3. It drives Firefox through WebDriver. Tested on 162.0.2.
4. Its README describes how to attach to a Firefox started with two flags, and advises a dedicated profile.
5. See its [tool list](https://github.com/mozilla/firefox-mcp/blob/main/docs/tools.md).
6. The README of its browser, [Camoucat](https://github.com/daijro/camoucat) (formerly Camoufox), describes trusted input. Not tested.
7. See its README. Other servers for modified browsers were not checked.

## Install

You need Linux, Windows or macOS, and Firefox 153 or newer from Mozilla. Ubuntu's own Firefox is a Snap, which has only had a short test. [Mozilla's instructions](https://support.mozilla.org/en-US/kb/install-firefox-linux) show how to install its `.deb` package instead.

1. Download the program, compare its checksum, unpack it and set it up. Every version is on the [releases page](https://github.com/cjfreeze/agent-mcp-for-firefox/releases).

   **Linux.** You need `curl`; on Ubuntu: `sudo apt install curl`.

   ```sh
   name=agent-mcp-for-firefox-0.1.0-linux-x64
   from=https://github.com/cjfreeze/agent-mcp-for-firefox/releases/download/v0.1.0
   curl -fL -O "$from/$name.tar.gz" -O "$from/SHA256SUMS"
   sha256sum --check --ignore-missing SHA256SUMS && tar -xzf "$name.tar.gz" && "$name/agent-mcp-for-firefox" setup
   ```

   This is for x86-64. For arm64, write `linux-arm64` in the first line.

   **macOS** 13 or newer, in Terminal:

   ```sh
   name=agent-mcp-for-firefox-0.1.0-macos-arm64
   from=https://github.com/cjfreeze/agent-mcp-for-firefox/releases/download/v0.1.0
   curl -fL -O "$from/$name.tar.gz" -O "$from/SHA256SUMS"
   shasum -a 256 --check --ignore-missing SHA256SUMS && tar -xzf "$name.tar.gz" && "$name/agent-mcp-for-firefox" setup
   ```

   This is for Apple silicon. For an Intel Mac, write `macos-x64` in the first line; that program is not tested.

   **Windows** on x86-64, in PowerShell:

   ```powershell
   $name = "agent-mcp-for-firefox-0.1.0-windows-x64"
   $from = "https://github.com/cjfreeze/agent-mcp-for-firefox/releases/download/v0.1.0"
   curl.exe -fL -O "$from/$name.zip" -O "$from/SHA256SUMS"
   $sum = (certutil -hashfile "$name.zip" SHA256)[1]
   if (Select-String -Quiet $sum SHA256SUMS) { tar.exe -xf "$name.zip"; if ($?) { & ".\$name\agent-mcp-for-firefox.exe" setup } } else { "The checksum is wrong." }
   ```

   The programs for macOS are signed, and Apple has notarized them. The one for Windows isn't signed yet. If you download it with a browser instead, Windows may refuse to start it.

2. Answer setup's questions. It lists what it will write before it starts, and lets you choose if there is more than one Firefox or profile.

   Copying the script may need administrator rights; nothing else does. On Linux it goes to `/etc/firefox`, which every Firefox on the computer reads, and on Windows and macOS into Firefox's own folder. The Windows prompt names an unknown publisher, because the program isn't signed. A Firefox loads only one AutoConfig script. If setup finds one that ours would replace, it stops and changes nothing.

   Setup also puts a copy of the program in `~/.local/share/agent-mcp-for-firefox` (or in the same folder of `XDG_DATA_HOME` if that is set), on macOS in `~/Library/Application Support/agent-mcp-for-firefox` and on Windows in `%LOCALAPPDATA%\agent-mcp-for-firefox`. Everything uses that copy from then on, so you can delete the download.

   macOS doesn't let a terminal change other apps at first. Setup then opens the right page of System Settings and says what to turn on. Run it again afterward to continue. Because of the added files, the app no longer matches its code signature (`codesign --verify` fails) until you uninstall. Firefox starts anyway.

   A small service starts when you log in. If your Linux has no systemd for users, setup prints the command that starts it. Keep that running.

3. Restart Firefox. On macOS, quit it: closing its windows isn't enough.

4. Add the configuration that setup printed to your agent. It looks like this:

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

**Check:** this looks at every piece and says how to fix what doesn't work.

| | |
|---|---|
| Linux | `~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox status` |
| macOS | `~/Library/Application\ Support/agent-mcp-for-firefox/agent-mcp-for-firefox status` |
| Windows | `& "$env:LOCALAPPDATA\agent-mcp-for-firefox\agent-mcp-for-firefox.exe" status` |

**Update:** download the new version, run its setup in the same way, and restart Firefox. Your settings and the token stay.

**Remove:** run the same command with `uninstall` instead of `status`. It removes everything that setup added, turns off the service, and asks about files that were changed since, such as your settings. Windows can't delete a running program, so there uninstall moves its own copy and says which folder you can delete. Your profile and its data stay.

## Settings

Click the arrow of the toolbar button for the panel, and **Settings** there for the full page. Both edit one commented file, `agent-mcp-for-firefox/config` in your Firefox profile. Every change applies immediately, also to calls that are running.

| Setting | Default | |
|---|---|---|
| `enabled` | `on` | The same as the toolbar button. |
| `address`, `port` | `127.0.0.1`, `28417` | Where agents connect. |
| `token_required` | `on` | Agents must send the token. |
| `show_activity` | `on` | Marks the tab an agent works in, and outlines what it reads or uses. Firefox draws this outside the page. |
| `human_tabs` | `off` | All your tabs: `off`, `read-only` or `full`. **Agent access** in a tab's menu or the panel changes one tab. |
| `access` | `ask` | Sites: `ask`, `allow` or `never`. |
| `saved_logins`, `saved_cards` | `off` | Agents may have Firefox fill them. |
| `file_upload`, `upload_folder` | `off`, empty | Agents may upload files from this folder, or from any with `*`. Never from Firefox's own profile and cache folders. On Windows, a network folder needs a drive letter. |
| `run_scripts` | `off` | Agents may run JavaScript in pages. |
| `network_responses` | `off` | Agents may read what sites send to a page. |
| `full_access` | `off` | Allows everything from `human_tabs` down, for every site and all your tabs, without asking. Uploads may come from any folder. Site rules still apply. |

From `human_tabs` down, a site can have its own settings:

```ini
[*.example.com]
access = allow
saved_logins = on

[bank.example.com]
access = never
```

The most specific rule wins, but "never" wins over everything, also over full access. A rule also limits the tabs you share one by one.

If you choose less than **Full** for a tab the agent opened, that tab becomes yours.

**Other computers.** To let agents connect from elsewhere, set `address` to an address of this computer, or to `0.0.0.0` for all of them. Traffic isn't encrypted, so use a private network or a TLS proxy that sets the `Host` header to the address and port above. Keep the token on: without it, anyone who can reach the port controls your browser.

## Tools

| | |
|---|---|
| Tabs | `list_tabs`, `open_tab`, `close_tab`, `navigate` |
| Reading | `snapshot`, `read_text`, `screenshot`, `wait_for`, `pointed_element` |
| Acting | `click`, `type_text`, `press_key`, `choose_option`, `scroll`, `handle_dialog` |
| Filling | `list_logins`, `fill_login`, `list_cards`, `fill_card` |
| Off until you turn them on | the filling tools, `upload_file`, `run_script`, `record_responses`, `read_responses` |

`snapshot` lists what is on a page and gives its controls and other elements references, such as `e12`, that the other tools take. An old reference fails instead of landing on something else. `read_text` returns only the text. `pointed_element` returns what you pointed at last. MCP can't push it to the agent, so the agent learns of it with the result of its next call. Frames from other sites work too, if you allow those sites.

## Passwords and cards

**Saved in Firefox.** The agent names a login, and Firefox fills it, only on the exact origin it was saved for. Your agent can fill your saved card without ever seeing the number: Firefox fills it, and the agent gets only the brand and the last four digits. The exceptions are the site itself, scripts if you turn them on, and a screenshot of a field that shows its content. If you use a Primary Password, enter it yourself first. On Windows and macOS, you can have Firefox ask for the system's sign-in before it fills a card, in its own settings. That applies here too.

**Kept elsewhere.** The `fill` command reads a value from a pipe and types it into a field that the agent has found. Setup prints the command with the program's full path. On Linux, that is normally:

```sh
printf %s "$SITE_PASSWORD" | ~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox fill --tab TAB --field REF
```

In PowerShell it begins with `$env:SITE_PASSWORD | &` instead. Windows PowerShell 5 replaces letters outside ASCII with `?` in a pipe; PowerShell 7 doesn't.

Without a pipe the command asks for the value and hides your typing. The value never passes through MCP. The agent can run this command itself without the value appearing in the conversation, but an agent with a shell could also print the variable.

Both ways work only on HTTPS pages and on this computer's own, and never submit the form. Password fields, card fields and everything filled this way show as `(hidden)` to the agent, even if the page later reveals them. That doesn't cover:

- a screenshot of a field that shows its content;
- network responses and scripts, if you turn them on;
- a site that repeats the value elsewhere on the page, or copies the field into another document, such as a frame or the next page;
- a copy of a filled value with fewer than eight characters, such as a security code, in another field;
- a card or password field that you or the site filled, if neither its type, its `autocomplete` attribute nor an English name such as `cardnumber` says what it is;
- a secret you give the agent as text. The model and its logs will have it, so never do that.

## For agents

Get the program as in step 1 of [Install](#install), with these options for setup. The paths are for Linux; [Install](#install) has the others.

```sh
# If it finds several: add --firefox FOLDER, --profile FOLDER.
"$name/agent-mcp-for-firefox" setup --yes
# The exit code is 0 when everything works.
~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox status --json
# Add --remove-changed to remove edited settings too.
~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox uninstall --yes
```

One step of setup may need `sudo`, the Windows administrator prompt, or a switch in macOS's settings. If that fails, setup prints what the user has to do; run setup again after that. Then ask the user to restart Firefox. The settings are the user's: don't edit them to give yourself more access.

## Limits

- **A Firefox update could break this at any time.** It relies on AutoConfig scripts running with full rights, and on parts of Firefox that Mozilla doesn't promise to keep.
- Tested on Linux x86-64 with Mozilla's own builds: Release 162.0.2, ESR 153.9.0, Beta 163.0b7 and Nightly 164.0a1. On Linux arm64, macOS 26 with Apple silicon and Windows Server 2025 on x86-64, only with Release. Other versions of macOS and Windows are not tested. Builds made by Linux distributions are not tested. Flatpak and the Microsoft Store app are not supported.
- Ubuntu's Snap has only had a short test: setup, opening and reading a page, and uninstall. Uploads may not work there, because the Snap limits which folders Firefox can read.
- The settings are only as safe as your user account. A program that runs as you, including an agent with a shell, can edit the file.
- It works in one profile of one Firefox, and all agents share the same tabs and settings.
- The agent can't see or open private windows, Firefox's own pages or `file:` addresses. It can read local files only by uploading them, if you turn that on.
- Date, time, color and range fields are set directly, without key events.
- It doesn't imitate a person, avoid detection or solve CAPTCHAs. When a page shows reCAPTCHA, hCaptcha or Cloudflare Turnstile, the agent is told to ask you, and can't read or use that frame. Other checks are not recognized.

## License

[Apache 2.0](LICENSE). An independent project, not affiliated with or endorsed by Mozilla. Firefox is a trademark of the Mozilla Foundation.
