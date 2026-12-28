# Security

## What you are trusting

- **The script runs with the browser's full rights.** A bug in it is a bug in your browser.
- **An agent can do what you can do**, within your settings. That includes acting on accounts you are signed in to, on every site you allow.
- **So can anyone who has the token.** With full access on, that is everything you have open or are signed in to, and also filling your saved logins and cards and reading them back with a script.
- **Any program that runs as you can read the token, and can change the settings.** So can an agent with a shell.
- **With the token off, any program on this computer can control the browser.** If you also open the port to a network, so can anyone who reaches it. Traffic isn't encrypted.
- **Any program on this computer can keep the service busy** with more than a thousand connections, and so can anyone who reaches the port. On Windows, more than 200 new ones at once can do so for a moment. That blocks your agents, but gives no access.
- **A program that takes the port before the service does gets the token**, because agents then send it there. The service says that the port is in use, and doesn't start. If you didn't expect that, stop that program and [change the token](#changing-the-token).
- **Web pages can carry instructions aimed at your agent.** The tools mark page content as untrusted, and site settings limit the damage, but neither prevents it.
- **Scripts together with saved logins or cards let an agent read the filled values.** A script may also leave code running in the page until you reload it.

The [README](README.md#passwords-and-cards) lists where a filled value can still show up.

## How it is built

- A small service answers MCP over HTTP and passes calls to Firefox. The script in Firefox makes every decision about access, so the service can't grant any.
- The service refuses requests with a `Host` that isn't its own address, or with an `Origin` that isn't in `allowed_origins`, which is empty at first. It only acts on POST requests, and browsers add `Origin` to every one that a page sends, so this keeps pages out even with the token off. Unless you turn the token off, a request also needs the token. If the settings or the token can't be read, the service refuses everything.
- Firefox and the service connect through a second port that only this computer can reach. Each side proves that it knows a private key, `link-key`, without sending it. This stays on when the token is off.
- **Who can use that key:** any program that runs as you. It could pose as Firefox or as the service. The `fill` command proves itself with this key instead of the token, and can only fill a field and ask for the status; your site settings apply to it as they do to agents.
- The token, the key, the settings and the log are in the `agent-mcp-for-firefox` folder of your Firefox profile, readable only by you.
- The log records the time, tool, site, element and outcome of each call. It never holds typed text, filled values, page content or the token, and stays under about 1 MB.
- No tool can read or change a setting, share a tab, point at something for you, answer a permission question, or open the settings page.

## Turning it off

- **Now:** click the toolbar button. It cancels running calls, and stays off when Firefox restarts.
- **For good:** run the program's `uninstall`, as under [Install](README.md#install), then restart Firefox.

## Changing the token

Choose **Create a new one** next to the token on the settings page. Agents that use the old one are disconnected at once.

## Reporting a vulnerability

Please don't open a public issue. Use **Report a vulnerability** on the repository's Security tab, and say which versions of Firefox and this project you used. Only the latest version gets fixes.
