# Reference

- [What setup changes](#what-setup-changes)
- [Settings](#settings)
- [Tools](#tools)
- [Passwords and cards](#passwords-and-cards)
- [For agents](#for-agents)
- [Tested versions](#tested-versions)
- [Other limits](#other-limits)

## What setup changes

| | Linux | macOS | Windows |
|---|---|---|---|
| The script | `/etc/firefox`, read by every Firefox on the computer | inside Firefox.app | Firefox's own folder |
| The program | `~/.local/share/agent-mcp-for-firefox` | `~/Library/Application Support/agent-mcp-for-firefox` | `%LOCALAPPDATA%\agent-mcp-for-firefox` |

It also adds a small service that starts when you log in, and a folder with the settings and the token in your Firefox profile. You can delete the download afterwards.

- Only the script may need administrator rights. The Windows prompt says "unknown publisher", because the program isn't signed there yet.
- macOS doesn't let Terminal change other apps at first. Setup opens the right page of System Settings; turn on Terminal, let it restart, and run setup again.
- On macOS, the service is listed under Login Items by the name on the certificate, not as "agent-mcp-for-firefox". `codesign --verify` fails for Firefox until you uninstall, but Firefox starts normally.
- Firefox can load only one AutoConfig script. If you already have another one, setup stops without changing anything.
- On Linux, the program goes to `XDG_DATA_HOME` instead of `~/.local/share` if that is set.
- Linux without systemd for users: setup prints the command that starts the service. Keep it running.

`uninstall` removes all of this and asks before it deletes files you have changed. Your Firefox profile stays. On Windows, it tells you which folder is left to delete.

## Settings

Click the arrow next to the toolbar button, then **Settings**. They are stored in `agent-mcp-for-firefox/config` in your Firefox profile, which you can also edit by hand. Changes apply immediately.

| Setting | Default | |
|---|---|---|
| `enabled` | `on` | The same as the toolbar button. |
| `address`, `port` | `127.0.0.1`, `28417` | Where agents connect. |
| `link_port` | `28418` | Connects Firefox to the service, on this computer only. |
| `token_required` | `on` | Agents must send the token. |
| `allowed_origins` | empty | Web apps that may connect, such as `https://example.com`, separated by spaces. |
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

A tab you share stays shared until you close it or restart Firefox. If you choose less than **Full** for a tab the agent opened, that tab becomes yours.

### Agents on other computers

To let agents connect from elsewhere, set `address` to an address of this computer, or to `0.0.0.0` for all of them. Traffic isn't encrypted, so use a private network or a TLS proxy that sets the `Host` header to the address and port above. Keep the token on: without it, anyone who can reach the port controls your browser.

## Tools

| | |
|---|---|
| Tabs | `list_tabs`, `open_tab`, `close_tab`, `navigate` |
| Reading | `snapshot`, `read_text`, `screenshot`, `wait_for`, `pointed_element` |
| Acting | `click`, `type_text`, `press_key`, `choose_option`, `scroll`, `handle_dialog` |
| Filling | `list_logins`, `fill_login`, `list_cards`, `fill_card` |
| Off until you turn them on | the filling tools, `upload_file`, `run_script`, `record_responses`, `read_responses` |

`snapshot` lists what's on a page and gives each element a reference, such as `e12`, for the other tools. A reference that's out of date gives an error. `pointed_element` returns what you last pointed at; the agent hears about it with its next call. Frames from other sites work if you allow those sites.

## Passwords and cards

### Saved in Firefox

The agent picks a login, and Firefox fills it in, only on the exact site it was saved for. For cards, the agent gets the brand and the last four digits. If you use a Primary Password, enter it yourself first. If you've set Firefox to ask for your Windows or macOS sign-in before filling cards, it asks for agents too.

### Kept somewhere else

The `fill` command types a value from a pipe into a field that the agent has found:

```sh
printf %s "$SITE_PASSWORD" | ~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox fill --tab TAB --field REF
```

Setup prints the exact command for your system. In PowerShell it starts with `$env:SITE_PASSWORD | &`. Windows PowerShell 5 turns letters outside ASCII into `?` in a pipe; PowerShell 7 doesn't.

Without a pipe, the command asks for the value and hides what you type. An agent can run it without the value showing up in the conversation, but an agent with a shell could also print the variable.

### What agents can still see

Both ways work only on HTTPS pages and pages on this computer, and don't submit the form. Password fields, card fields and filled values show as `(hidden)` to the agent. A value can still get out through:

- a screenshot of a field that shows its content;
- network responses and scripts, if you turn them on;
- a site that repeats the value elsewhere on the page, or copies the field into another document, such as a frame or the next page;
- a copy of a filled value with fewer than eight characters, such as a security code, in another field;
- a card or password field that you or the site filled, if neither its type, its `autocomplete` attribute nor an English name such as `cardnumber` says what it is.

Don't give the agent a password as text. The model and its logs would have it.

## For agents

Download the program as shown in the [README](../README.md#install), then run setup with these options. The paths are for Linux.

```sh
# If it finds several: add --firefox FOLDER, --profile FOLDER.
"$name/agent-mcp-for-firefox" setup --yes
# The exit code is 0 when everything works.
~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox status --json
# Add --remove-changed to remove edited settings too.
~/.local/share/agent-mcp-for-firefox/agent-mcp-for-firefox uninstall --yes
```

One step of setup may need `sudo`, the Windows administrator prompt, or a switch in macOS's settings. If that fails, setup prints what the user has to do; run setup again after that. Then ask the user to restart Firefox. The settings are the user's: don't edit them to give yourself more access.

## Tested versions

| | Tested with |
|---|---|
| Linux, x86-64 | Firefox 162.0.2, ESR 153.9.0, Beta 163.0b7 and Nightly 164.0a1, all from Mozilla |
| Linux, arm64 | Firefox 162.0.2 |
| macOS 26, Apple silicon | Firefox 162.0.2 |
| Windows 10 and Windows Server 2025, x86-64 | Firefox 162.0.2 |

- Not tested: Intel Macs, other versions of macOS and Windows, and Firefox packages made by Linux distributions.
- Ubuntu's Snap has only had a short test of setup, opening and reading a page, and uninstall. Uploads may not work there.
- Flatpak and the Microsoft Store version aren't supported.

## Other limits

- It works in one profile of one Firefox. All agents share its tabs and settings.
- Agents can read a local file only by uploading it, if you turn that on.
- Date, time, color and range fields are set directly, without key events.
- On pages with reCAPTCHA, hCaptcha or Cloudflare Turnstile, the agent is told to ask you, and can't read or use that frame. Other checks aren't recognized.
