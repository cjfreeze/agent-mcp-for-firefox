import { PrivateBrowsingUtils } from "resource://gre/modules/PrivateBrowsingUtils.sys.mjs";
import { config } from "./config.sys.mjs";
import { marks } from "./marks.sys.mjs";

// A tab's element changes when it moves to another window, but its browser's
// permanentKey stays the same.
const keyOf = (tab) => tab.linkedBrowser.permanentKey;
const ids = new WeakMap();
const agentTabs = new WeakSet();
let lastId = 0;

export const tabs = {
  id(tab) {
    if (!ids.has(keyOf(tab))) {
      ids.set(keyOf(tab), `t${++lastId}`);
    }
    return ids.get(keyOf(tab));
  },

  key: keyOf,

  all: () => browserWindows().flatMap((window) => [...window.gBrowser.tabs]),

  find: (id) => tabs.all().find((tab) => ids.get(keyOf(tab)) === id),

  /** The tab that shows this browsing context or one of its frames. */
  ofContext(context) {
    const browser = context?.top.embedderElement;
    return browser?.documentGlobal?.gBrowser?.getTabForBrowser(browser) ?? null;
  },

  isAgents: (tab) => agentTabs.has(keyOf(tab)),

  isPrivate: (tab) => PrivateBrowsingUtils.isBrowserPrivate(tab.linkedBrowser),

  /** Opens an empty background tab that belongs to the agent. */
  open() {
    const window = browserWindows().find((window) => !PrivateBrowsingUtils.isWindowPrivate(window));
    if (!window) {
      return null;
    }
    const tab = window.gBrowser.addTab("about:blank", {
      inBackground: true,
      skipLoad: true,
      triggeringPrincipal: Services.scriptSecurityManager.createNullPrincipal({}),
    });
    this.adopt(tab);
    return tab;
  },

  /** Makes a tab the agent's, unless the user has already decided about it. */
  adopt(tab) {
    if (!config.forTab(keyOf(tab))) {
      agentTabs.add(keyOf(tab));
      marks.update(tab);
    }
  },

  /** Sets what the agent may do in these tabs. Less than "full" makes the agent's tabs the user's. */
  share(list, level) {
    const keys = list.filter((tab) => level !== "full" || !this.isAgents(tab)).map(keyOf);
    for (const key of keys) {
      agentTabs.delete(key);
    }
    config.setForTabs(keys, level);
  },
};

/** Open browser windows, the most recently used first. */
export function browserWindows() {
  const windows = [...Services.wm.getEnumerator("navigator:browser")].filter(
    (window) => window.gBrowser && !window.closed,
  );
  const recent = Services.wm.getMostRecentWindow("navigator:browser");
  return windows.sort((a, b) => (b === recent) - (a === recent));
}
