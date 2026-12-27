// "Point agent at this" in the menu of a page: the user shows the agent an element.

import { PrivateBrowsingUtils } from "resource://gre/modules/PrivateBrowsingUtils.sys.mjs";
import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { pages, pagesAround } from "./pages.sys.mjs";
import { accessTo, decide, siteOf } from "./permissions.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const POINT = "Point agent at this";
const SHARE_AND_POINT = "Share this tab (read-only) and point";

let latest = null; // { tab, frame, reference, time, isNew, isNoted }
let next = Promise.withResolvers();

export const pointing = {
  /** What the user pointed at last, or null if nothing is left of it. */
  latest() {
    const tab = latest && tabs.find(latest.tab);
    return tab && pages.knows(tab, latest.reference) ? latest : null;
  },

  /** Forgets this point, but not one that came after it. */
  forget(point) {
    if (latest === point) {
      latest = null;
    }
  },

  /** Waits until the user points at something. */
  async wait(call, time) {
    await call.wait(Promise.race([next.promise, new Promise((resolve) => setTimeout(resolve, time))]));
  },

  /** A line for the next result of any tool, once for each time the user points. */
  note() {
    const point = this.latest();
    if (!point?.isNew || point.isNoted || !isOpen(tabs.find(point.tab), point.frame)) {
      return [];
    }
    point.isNoted = true;
    return [{ type: "text", text: "(The user pointed at something new. Use pointed_element to see it.)" }];
  },
};

/** Adds the item to the menu that opens on a page. */
export function addPageMenu(document) {
  const window = document.defaultView;
  if (PrivateBrowsingUtils.isWindowPrivate(window)) {
    return;
  }
  const menu = document.getElementById("contentAreaContextMenu");
  const separator = document.createXULElement("menuseparator");
  const item = document.createXULElement("menuitem");
  item.id = "agent-point";
  let place = null;
  menu.addEventListener("popupshowing", ({ target }) => {
    if (target === menu) {
      place = placeOf(window);
      item.hidden = !place;
      item.setAttribute("label", place?.mustShare ? SHARE_AND_POINT : POINT);
      menu.showHideSeparators(); // Firefox did this before our item changed
    }
  });
  item.addEventListener("command", () => point(place).catch(console.error));
  document.getElementById("inspect-separator").before(separator, item);
}

/** What the menu was opened on, or null if the agent can't be pointed at it. */
function placeOf({ gBrowser, gContextMenu }) {
  const { browser, targetIdentifier: identifier } = gContextMenu ?? {};
  const tab = browser && gBrowser.getTabForBrowser(browser);
  const context = identifier && BrowsingContext.get(identifier.browsingContextId);
  const frame = context?.currentWindowGlobal;
  if (!tab || !frame || context.top !== browser.browsingContext) {
    return null;
  }
  if (isOpen(tab, frame)) {
    return { tab, frame, identifier, mustShare: false };
  }
  const canShare = accessTo(tab).level === "off" && isOpen(tab, frame, "read-only");
  return canShare ? { tab, frame, identifier, mustShare: true } : null;
}

/** Whether the agent may read a document and those around it, now or if the user made this choice for the tab. */
const isOpen = (tab, frame, choice) =>
  [...pagesAround(frame), frame].every((page) => !decide(tab, siteOf(page), "read-only", undefined, choice).refusal);

async function point({ tab, frame, identifier, mustShare }) {
  const reference = await pages.addPoint(tab, frame, identifier);
  if (!reference) {
    return;
  }
  if (mustShare) {
    tabs.share([tab], "read-only");
  }
  latest = { tab: tabs.id(tab), frame, reference, time: ChromeUtils.now(), isNew: true, isNoted: false };
  next.resolve();
  next = Promise.withResolvers();
}
