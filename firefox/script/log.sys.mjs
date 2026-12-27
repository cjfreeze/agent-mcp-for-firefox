import { paths } from "./app.sys.mjs";

const MAX_SIZE = 1 << 20;

let writing = Promise.resolve();

/** Records what was done where. Never pass typed text, page content or error details. */
export function log({ tool, site = "", element = "", outcome }) {
  const line = `${JSON.stringify({ time: new Date().toISOString(), tool, site, element, outcome })}\n`;
  writing = writing.then(() => append(line)).catch(console.error);
}

async function append(line) {
  await IOUtils.writeUTF8(paths.log, line, { mode: "appendOrCreate" });
  await IOUtils.setPermissions(paths.log, 0o600);
  if ((await IOUtils.stat(paths.log)).size > MAX_SIZE) {
    const text = await IOUtils.readUTF8(paths.log);
    const half = text.indexOf("\n", text.length / 2) + 1;
    await IOUtils.writeUTF8(paths.log, text.slice(half));
  }
}
