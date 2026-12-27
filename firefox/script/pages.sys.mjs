// Talks to the documents in a tab. Every document needs its own permit first,
// and what comes back from a page process is untrusted.

import { activity } from "./activity.sys.mjs";
import { content } from "./app.sys.mjs";
import { dialogs } from "./dialogs.sys.mjs";
import { ToolError } from "./errors.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const ACTOR = "AgentPage";
const ACTIONS = new Set(["click", "type", "press", "choose", "fill-value", "fill-login", "fill-card"]);
const CHANGED = "The page changed. Take a new snapshot.";

const snapshots = new WeakMap(); // tab key -> the tab's latest snapshot
const points = new WeakMap(); // tab key -> what the user pointed at, as ranges of one element
let lastSnapshot = 0;
let lastReference = 0;

const isCurrent = (frame) => !frame.isClosed && frame.isCurrentGlobal;

/** Whether this is only the empty document Firefox shows until the first load has an answer. */
const isPlaceholder = (frame) =>
  frame.isInitialDocument && Boolean(frame.browsingContext.webProgress?.isLoadingDocument);

export const pages = {
  isCurrent,
  isPlaceholder,

  start() {
    ChromeUtils.registerWindowActor(ACTOR, {
      child: { esModuleURI: content("page/actor.sys.mjs") },
      allFrames: true,
      safeForUntrustedWebProcess: true,
    });
    Services.obs.addObserver(({ gBrowser }) => {
      gBrowser.addTabsProgressListener({
        // The same document can come back with the back button. Its old references can't.
        onLocationChange({ permanentKey }, progress, _request, _uri, flags) {
          if (progress.isTopLevel && !(flags & Ci.nsIWebProgressListener.LOCATION_CHANGE_SAME_DOCUMENT)) {
            snapshots.delete(permanentKey);
            points.delete(permanentKey);
          }
        },
      });
    }, "browser-delayed-startup-finished");
  },

  /** The tab's page, once the agent may use it. */
  async open(call, needs, feature) {
    const page = call.tab.linkedBrowser.browsingContext?.currentWindowGlobal;
    if (!page) {
      throw new ToolError("This tab isn't loaded. Ask the user to open it, or navigate it first.");
    }
    if (isPlaceholder(page)) {
      throw new ToolError("The page is still loading. Try again.");
    }
    await call.permit(page, needs, feature);
    return page;
  },

  /** Asks a document something. Fails if a dialog opens before it answers. */
  async ask(call, frame, name, data = {}) {
    let answer;
    if (data.target || name === "press") {
      activity.outline(call, () => placeOf(frame, data.target), ACTIONS.has(name)).catch(console.error);
    }
    try {
      const reply = frame.getActor(ACTOR).sendQuery(name, data);
      answer = await call.wait(dialogs.race(call.tab, reply));
    } catch (error) {
      throw !isCurrent(frame) && !(error instanceof ToolError) ? new ToolError(CHANGED) : error;
    }
    if (answer?.error) {
      call.mayHaveActed &&= Boolean(answer.hasActed);
      throw new ToolError(String(answer.error));
    }
    return answer;
  },

  tell(frame, name) {
    if (isCurrent(frame)) {
      frame.getActor(ACTOR).sendAsyncMessage(name);
    }
  },

  /** A frame's document, if it's directly inside this one. */
  frameIn(parent, id) {
    const context = Number.isInteger(id) ? BrowsingContext.get(id) : null;
    return context?.parent && context.parent === parent.browsingContext ? context.currentWindowGlobal : null;
  },

  newSnapshot(tab) {
    const snapshot = { id: ++lastSnapshot, ranges: [] };
    snapshots.set(tabs.key(tab), snapshot);
    return snapshot;
  },

  latestSnapshot: (tab) => snapshots.get(tabs.key(tab)),

  /** Numbers the elements a document found. Numbers are never used again. */
  addElements(snapshot, frame, count) {
    const first = lastReference + 1;
    lastReference += count;
    snapshot.ranges.push({ list: snapshot.id, frame, first, last: lastReference });
    return first;
  },

  /** Gives an element from Firefox's page menu a reference, which works until the page changes. */
  async addPoint(tab, frame, identifier) {
    const list = ++lastSnapshot;
    const isFound = await frame.getActor(ACTOR).sendQuery("point", { list, identifier });
    if (isFound !== true || !isCurrent(frame)) {
      return null;
    }
    const first = ++lastReference;
    const key = tabs.key(tab);
    points.set(key, [...(points.get(key) ?? []), { list, frame, first, last: first }]);
    return `e${first}`;
  },

  /** Whether a reference still stands for an element of a page that is open. */
  knows(tab, reference) {
    const range = rangeOf(tab, reference);
    return Boolean(range) && isCurrent(range.frame);
  },

  /**
   * Finds an element by its reference. Returns its document and what the
   * page needs to find it. The agent must be allowed to read every page around it.
   */
  async find(call, reference, needs, feature) {
    const range = rangeOf(call.tab, reference);
    if (!range) {
      throw new ToolError(
        `"${reference}" is not in the latest snapshot of this tab. Take a new snapshot and use its references.`,
      );
    }
    const { list, frame, first } = range;
    for (const page of pagesAround(frame)) {
      await call.permit(page, "read-only");
    }
    await call.permit(frame, needs, feature);
    call.logged.element = reference;
    return { frame, target: { list, index: numberIn(reference) - first } };
  },
};

/** The documents around a frame, from the outside in. */
export function pagesAround(frame) {
  const around = [];
  for (let context = frame.browsingContext?.parent; context; context = context.parent) {
    around.unshift(context.currentWindowGlobal);
  }
  return around;
}

const numberIn = (reference) => Number(/^e([1-9]\d*)$/.exec(reference)?.[1]);

function rangeOf(tab, reference) {
  const number = numberIn(reference);
  const key = tabs.key(tab);
  return [...(snapshots.get(key)?.ranges ?? []), ...(points.get(key) ?? [])].find(
    ({ first, last }) => number >= first && number <= last,
  );
}

/** Where an element is, or the one with the focus. The page process may answer anything. */
async function placeOf(frame, target) {
  const { x, y, width, height } = (await frame.getActor(ACTOR).sendQuery("place", { target })) ?? {};
  return [x, y, width, height].every(Number.isFinite) ? { x, y, width, height } : null;
}
