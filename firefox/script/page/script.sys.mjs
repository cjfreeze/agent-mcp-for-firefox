import { PageError } from "./describe.sys.mjs";

const MAX_LENGTH = 1_000_000;

/** One script of the agent's, with the page's own rights and no more. */
export class PageScript {
  #sandbox;

  constructor(window) {
    this.#sandbox = Cu.Sandbox(window, { sandboxPrototype: window, wantXrays: false, wantComponents: false });
  }

  /** Runs the body of an async function. Returns { value } or { error }, as JSON. */
  async run(code) {
    // Only a string leaves the sandbox, so nothing of the page's runs out here.
    const wrapped = `(async () => {
      try {
        return JSON.stringify({ value: await (async () => {${code}
        })() });
      } catch (error) {
        return JSON.stringify({ error: String(error) });
      }
    })()`;
    let running;
    try {
      running = Cu.evalInSandbox(wrapped, this.#sandbox, "latest", "agent-script", 1);
    } catch (error) {
      throw new PageError(`The script has a mistake, so it didn't run: ${error.message}`);
    }
    const result = String(await Cu.unwaiveXrays(running));
    if (result.length > MAX_LENGTH) {
      const length = `${result.length} characters, and at most ${MAX_LENGTH} are possible`;
      throw new PageError(`The script ran, but its result has ${length}. Return less.`);
    }
    return result;
  }

  /** Cuts it off from the page, even if it's still waiting for something. */
  stop() {
    Cu.nukeSandbox(this.#sandbox);
  }
}
