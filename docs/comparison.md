# How it compares

Checked on 2026-12-26 with Firefox 162.0.2.

| Approach | Real input events | Your own signed-in browser | Unmodified Firefox | Fills saved logins |
|---|---|---|---|---|
| This project | yes | yes | yes | yes |
| Extension in Firefox | no [1] | yes | yes | no [2] |
| [Mozilla's Firefox MCP](https://github.com/mozilla/firefox-mcp) | yes [3] | possible, not advised [4] | yes | no tool listed [5] |
| [camoufox-mcp](https://github.com/whit3rabbit/camoufox-mcp), with a modified browser | yes [6] | no, a separate browser | no | no tool listed [7] |

"Real" means that a page sees [`isTrusted`](https://developer.mozilla.org/en-US/docs/Web/API/Event/isTrusted) as `true`, as it does for your own clicks and keys.

1. Tested. [One project](https://github.com/Antoniojesus122/firefox-mcp) gets real events through an experimental extension API, on Developer Edition and Nightly only.
2. The [WebExtension APIs](https://developer.mozilla.org/en-US/docs/Mozilla/Add-ons/WebExtensions/API) give no access to saved passwords. Tested.
3. It drives Firefox through WebDriver. Tested.
4. Its README describes how to attach to a Firefox started with two flags, and advises a dedicated profile.
5. See its [tool list](https://github.com/mozilla/firefox-mcp/blob/main/docs/tools.md).
6. The README of its browser, [Camoucat](https://github.com/daijro/camoucat) (formerly Camoufox), describes trusted input. Not tested.
7. See its README. Other servers for modified browsers were not checked.

Computer-use tools take screenshots and move the mouse. They work with every program, but you usually can't use the computer at the same time.
