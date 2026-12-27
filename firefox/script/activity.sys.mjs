// Shows the user where the agent is working: which tab, and which element on
// the page. All of it is drawn by Firefox around the page, never in it.

import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { config } from "./config.sys.mjs";
import { marks } from "./marks.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const LINGER = 1000; // Most calls are too short to see.
const FLASH = 400; // as long as in browser.css

const working = new Map(); // tab key -> its running calls, and those that just ended
const outlines = new WeakMap(); // tab key -> the outline that is shown there

const isShown = () => config.general.show_activity === "on";

export const activity = {
  /** Whether a call works in this tab and the user wants to see it. */
  isShownIn: (tab) => isShown() && working.has(tabs.key(tab)),

  /** Marks a tab while a call works in it. Returns a function that ends this. */
  enter(tab) {
    const key = tabs.key(tab);
    count(key, 1);
    return () => setTimeout(() => count(key, -1), LINGER);
  },

  /**
   * Outlines an element until shortly after the call has ended, whenever it is
   * in sight. place returns where the element is, or null. Nothing waits for this.
   */
  async outline(call, place, isUsed) {
    const browser = call.tab.linkedBrowser;
    if (!isShown() || !browser.docShellIsActive) {
      return;
    }
    const outline = {};
    outlines.set(browser.permanentKey, outline);
    const window = browser.documentGlobal;
    const start = ChromeUtils.now();
    let end = Infinity;
    let box = null;
    for (;;) {
      const area = await place().catch(() => null);
      if (outlines.get(browser.permanentKey) !== outline) {
        return;
      }
      if (area) {
        box ??= boxIn(browser, isUsed);
        put(box, area, browser);
      } else if (ChromeUtils.now() >= start + FLASH) {
        layerOf(browser)?.remove();
        box = null;
      }
      if (call.isOver) {
        end = Math.min(end, ChromeUtils.now() + LINGER);
      }
      if (ChromeUtils.now() >= end || !isShown()) {
        break;
      }
      await new Promise((resolve) => window.requestAnimationFrame(resolve));
    }
    layerOf(browser)?.remove();
  },
};

function count(key, change) {
  const calls = (working.get(key) ?? 0) + change;
  if (calls) {
    working.set(key, calls);
  } else {
    working.delete(key);
  }
  const tab = tabs.all().find((tab) => tabs.key(tab) === key);
  if (tab) {
    marks.update(tab);
  }
}

const layerOf = (browser) => browser.parentNode?.querySelector(".agent-outline");

/** The box that is moved to the element. A new one plays the flash from its start. */
function boxIn(browser, isUsed) {
  const document = browser.ownerDocument;
  let layer = layerOf(browser);
  if (!layer) {
    layer = document.createElement("div");
    layer.className = "agent-outline";
    browser.after(layer);
  }
  if (isUsed || !layer.firstChild) {
    const box = document.createElement("div");
    box.toggleAttribute("used", isUsed);
    layer.replaceChildren(box);
  }
  return layer.firstChild;
}

/** Both the area and the layer are measured in device pixels of the same window. */
function put(box, area, { documentGlobal: window }) {
  const { x, y, width, height } = box.parentNode.getBoundingClientRect();
  const layer = window.windowUtils.toTopLevelWidgetRect(x, y, width, height);
  const inWindow = (pixels) => `${pixels / window.devicePixelRatio}px`;
  Object.assign(box.style, {
    left: inWindow(area.x - layer.x),
    top: inWindow(area.y - layer.y),
    width: inWindow(area.width),
    height: inWindow(area.height),
  });
}
