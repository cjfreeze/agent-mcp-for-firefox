// Tabs and windows that the agent's pages open belong to the agent, and open in
// the background.

import { config } from "./config.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const { OPEN_NEWTAB_BACKGROUND } = Ci.nsIBrowserDOMWindow;

export const popups = {
  start: () => Services.obs.addObserver(onNewWindow, "browser-delayed-startup-finished"),

  /** Gives a tab that is still empty to the agent if the agent's page opened it. */
  claim(tab) {
    const { browsingContext } = tab.linkedBrowser;
    if (browsingContext.currentWindowGlobal?.isInitialDocument && opener(tab)) {
      tabs.adopt(tab);
    }
  },
};

function onNewWindow(window) {
  const { gBrowser } = window;
  const tab = gBrowser.selectedTab;
  const from = opener(tab);
  if (from && !window.toolbar.visible) {
    const target = from.documentGlobal.gBrowser;
    tabs.adopt(target.adoptTab(tab, { tabIndex: target.tabs.length, selectTab: false }));
  } else {
    window.browserDOMWindow = keepInBackground(window.browserDOMWindow, gBrowser);
  }
}

const opener = ({ linkedBrowser: { browsingContext } }) =>
  agentTab(browsingContext.opener ?? browsingContext.crossGroupOpener);

const agentTab = (context) => {
  const tab = config.enabled && tabs.ofContext(context);
  return tab && tabs.isAgents(tab) ? tab : null;
};

/** Wraps the object through which Firefox opens links in a window. */
function keepInBackground(original, gBrowser) {
  const inFrame =
    (method) =>
    (uri, params, where, ...rest) => {
      const from = agentTab(params.openWindowInfo?.parent ?? params.openerBrowser?.browsingContext);
      const browser = original[method](uri, params, from ? OPEN_NEWTAB_BACKGROUND : where, ...rest);
      const tab = from && browser && gBrowser.getTabForBrowser(browser);
      if (tab) {
        tabs.adopt(tab);
      }
      return browser;
    };
  return {
    QueryInterface: ChromeUtils.generateQI(["nsIBrowserDOMWindow"]),
    get tabCount() {
      return original.tabCount;
    },
    canClose: () => original.canClose(),
    openURI: (...args) => original.openURI(...args),
    createContentWindow: (...args) => original.createContentWindow(...args),
    openURIInFrame: inFrame("openURIInFrame"),
    createContentWindowInFrame: inFrame("createContentWindowInFrame"),
  };
}
