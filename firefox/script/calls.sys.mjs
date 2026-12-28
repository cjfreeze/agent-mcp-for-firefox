import { clearInterval, setInterval } from "resource://gre/modules/Timer.sys.mjs";
import { activity } from "./activity.sys.mjs";
import { config } from "./config.sys.mjs";
import { ToolError } from "./errors.sys.mjs";
import { HUMAN_CHECK, isHumanCheck } from "./human-checks.sys.mjs";
import { log } from "./log.sys.mjs";
import { closedReason, decide, isHidden, siteOf, unanswered } from "./permissions.sys.mjs";
import { askUser, isAsking } from "./prompt.sys.mjs";
import { hostOf } from "./settings-file.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const TICK = 500;
const CALL_TIME = 30_000;
const TOTAL_TIME = 120_000; // including time spent waiting for the user

const UNCONFIRMED = " Unconfirmed: the action may have happened. Look at the page before trying again.";

const running = new Map(); // id -> Call
const queues = new WeakMap(); // key -> the last action in its queue

/** One running tool call: its time limit, its permissions and its log entry. */
export class Call {
  tab = null;
  /** Set as soon as something may have changed on the page. */
  mayHaveActed = false;
  isOver = false;
  #isWaitingForUser = false;
  logged = { site: "", element: "" };
  #conditions = new Set();
  #stopped = Promise.withResolvers();
  #reason = null;
  #timer;
  #leaveTab = null;

  constructor(time = CALL_TIME) {
    this.#stopped.promise.catch(() => {});
    let total = TOTAL_TIME;
    let left = time;
    this.#timer = setInterval(() => {
      total -= TICK;
      left -= this.#isWaitingForUser || (this.tab && isAsking(this.tab)) ? 0 : TICK;
      if (total <= 0 || left <= 0) {
        this.stop(new ToolError("The time limit was reached.", "timed out"));
      }
    }, TICK);
  }

  stop(reason) {
    this.#reason ??= reason;
    this.#stopped.reject(this.#reason);
  }

  end() {
    clearInterval(this.#timer);
    this.isOver = true;
    this.#leaveTab?.();
  }

  /** Waits for a promise, but no longer than the call may run. */
  async wait(promise) {
    const value = await Promise.race([promise, this.#stopped.promise]);
    this.check();
    return value;
  }

  /** Like wait, for something that the user has to do first. */
  async waitForUser(promise) {
    this.#isWaitingForUser = true;
    try {
      return await this.wait(promise);
    } finally {
      this.#isWaitingForUser = false;
    }
  }

  /** Throws if the call was stopped. */
  check() {
    if (this.#reason) {
      throw this.#reason;
    }
  }

  /**
   * Finds a tab by its id. The caller still needs a permit for its page. A
   * hidden tab gets the same answer as one that doesn't exist.
   */
  useTab(id) {
    const tab = tabs.find(id);
    if (!tab || isHidden(tab)) {
      throw new ToolError(
        `There is no tab "${id}" that you may use. See list_tabs. The user can share one with "Agent access" in the tab's menu, or with the setting human_tabs.`,
      );
    }
    this.tab = tab;
    return tab;
  }

  /**
   * Returns once the agent may use this document, asking the user if necessary.
   * If that ends while the call is running, the call stops.
   */
  async permit(windowGlobal, needs, feature) {
    const { tab } = this;
    const check = () => {
      if (windowGlobal.isClosed || !windowGlobal.isCurrentGlobal) {
        return { refusal: "The page changed. Take a new snapshot." };
      }
      if (isHumanCheck(windowGlobal)) {
        return { refusal: HUMAN_CHECK };
      }
      return decide(tab, siteOf(windowGlobal), needs, feature);
    };
    let verdict = check();
    if (verdict.ask) {
      const host = verdict.ask;
      const isPage = windowGlobal === tab.linkedBrowser.browsingContext.currentWindowGlobal;
      await this.wait(askUser(tab, host, isPage, () => check().ask));
      verdict = check();
      if (verdict.ask) {
        throw new ToolError(unanswered(host), "refused");
      }
    }
    if (verdict.refusal) {
      throw new ToolError(verdict.refusal, "refused");
    }
    this.logged.site ||= hostOf(siteOf(windowGlobal));
    this.require(() => {
      const uri = !windowGlobal.isClosed && windowGlobal.isCurrentGlobal && siteOf(windowGlobal);
      return uri ? decide(tab, uri, needs, feature) : {};
    });
  }

  /**
   * Adds a decision that must stay positive. It is made again whenever a
   * setting changes. Returns a function that ends this.
   */
  require(decision) {
    this.#conditions.add(decision);
    if (this.tab) {
      this.#leaveTab ??= activity.enter(this.tab);
    }
    return () => this.#conditions.delete(decision);
  }

  /** Stops the call, and throws, if it is no longer allowed. */
  recheck() {
    const lost = [...this.#conditions].map((decision) => decision()).find((verdict) => verdict.refusal || verdict.ask);
    const reason = closedReason() ?? lost?.refusal ?? (lost && `The user withdrew permission for ${lost.ask}.`);
    if (reason) {
      this.stop(new ToolError(reason, "refused"));
    }
    this.check();
  }

  /** Runs one action at a time in each tab. */
  exclusively(action) {
    return this.inTurn(tabs.key(this.tab), async () => {
      this.isActing = true;
      try {
        return await action();
      } finally {
        this.isActing = false;
      }
    });
  }

  /** Runs one action at a time for each key, which is an object. */
  async inTurn(key, action) {
    const before = queues.get(key);
    const { promise, resolve } = Promise.withResolvers();
    queues.set(key, promise);
    try {
      await this.wait(before);
      return await action();
    } finally {
      // Keep the queue in order even if this call gave up while waiting.
      Promise.resolve(before).then(resolve);
    }
  }
}

config.onChange(() => {
  for (const call of running.values()) {
    try {
      call.recheck();
    } catch {
      // The call reports it.
    }
  }
});

/** Whether a call is acting in this tab right now. */
export const isDriving = (tab) => [...running.values()].some((call) => call.isActing && call.tab === tab);

export function cancel(id) {
  running.get(id)?.stop(new ToolError("The call was cancelled.", "cancelled"));
}

export function cancelAll() {
  for (const id of running.keys()) {
    cancel(id);
  }
}

/** Runs a tool and returns an MCP result. It never throws. */
export async function run(id, name, tool, args) {
  const call = new Call(tool?.time?.(args));
  running.set(id, call);
  let outcome = "done";
  try {
    if (!tool) {
      throw new ToolError(`Unknown tool: ${name}. Restart Firefox to finish an update.`);
    }
    await call.wait(config.reload());
    call.recheck();
    const result = await tool.run(call, args);
    call.recheck();
    return { content: typeof result === "string" ? [{ type: "text", text: result }] : result, isError: false };
  } catch (error) {
    let message = "Something went wrong inside Firefox.";
    outcome = "failed";
    if (error instanceof ToolError) {
      ({ message, outcome } = error);
    } else {
      console.error(error);
    }
    if (call.mayHaveActed) {
      message += UNCONFIRMED;
      outcome += ", unconfirmed";
    }
    return { content: [{ type: "text", text: message }], isError: true };
  } finally {
    call.end();
    running.delete(id);
    log({ tool: name, ...call.logged, outcome });
  }
}
