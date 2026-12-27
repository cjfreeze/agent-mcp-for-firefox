import { VERSION } from "./app.sys.mjs";
import { button } from "./button.sys.mjs";
import { cancel, cancelAll, run } from "./calls.sys.mjs";
import { config } from "./config.sys.mjs";
import { guard } from "./guard.sys.mjs";
import { link } from "./link.sys.mjs";
import { marks } from "./marks.sys.mjs";
import { pages } from "./pages.sys.mjs";
import * as permissions from "./permissions.sys.mjs";
import { pointing } from "./pointing.sys.mjs";
import { popups } from "./popups.sys.mjs";
import { recordings } from "./recordings.sys.mjs";
import { fillValue } from "./tools/fill.sys.mjs";
import { tools } from "./tools.sys.mjs";

export async function start() {
  button.start();
  marks.start();
  permissions.start();
  guard.start();
  pages.start();
  popups.start();
  recordings.start();
  config.onChange(sendState);
  await config.start();
  link.run({ connected: sendState, received, disconnected: cancelAll });
}

function sendState() {
  link.send({ type: "state", version: VERSION, enabled: config.enabled, error: config.error ?? undefined });
}

async function received({ type, id, tool, arguments: args }) {
  if (type === "cancel") {
    cancel(id);
  } else if (type === "call" || type === "fill") {
    // Only the fill command can ask for a fill. No tool has its name.
    const result = await (type === "fill" ? run(id, "fill", fillValue, args) : run(id, tool, tools[tool], args));
    if (type === "call") {
      result.content.push(...pointing.note());
    }
    if (!link.send({ type: "result", id, ...result })) {
      const text = "The action finished, but its result is too large to send. Ask for less.";
      link.send({ type: "result", id, content: [{ type: "text", text }], isError: true });
    }
  }
}
