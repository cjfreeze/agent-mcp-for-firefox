// Marks tabs in the tab bar: the agent's own, the user's that it may use, and
// those it is working in right now. browser.css draws the marks.

import { activity } from "./activity.sys.mjs";
import { config } from "./config.sys.mjs";
import { accessTo } from "./permissions.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

export const marks = {
  start() {
    config.onChange(() => tabs.all().forEach(marks.update));
    Services.obs.addObserver(watch, "browser-delayed-startup-finished");
  },

  update(tab) {
    const isShared = config.enabled && accessTo(tab).level !== "off";
    const owner = tabs.isAgents(tab) ? "agent" : isShared && "shared";
    if (owner) {
      tab.setAttribute("agent-access", owner);
    } else {
      tab.removeAttribute("agent-access");
    }
    tab.toggleAttribute("agent-working", activity.isShownIn(tab));
  },
};

function watch(window) {
  const { gBrowser } = window;
  const update = (browser) => {
    const tab = window.gBrowser?.getTabForBrowser(browser);
    if (tab) {
      marks.update(tab);
    }
  };
  gBrowser.tabContainer.addEventListener("TabOpen", ({ target }) => marks.update(target));
  gBrowser.addTabsProgressListener({
    onLocationChange: (browser, progress) => progress.isTopLevel && update(browser),
  });
  // A tab that moves to another window gets a new element there. The browser's
  // permanentKey follows just after this event.
  window.addEventListener(
    "EndSwapDocShells",
    ({ target }) => Services.tm.dispatchToMainThread(() => update(target)),
    true,
  );
  gBrowser.tabs.forEach(marks.update);
}
