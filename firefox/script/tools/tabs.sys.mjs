import { ToolError } from "../errors.sys.mjs";
import { decide, isHidden, siteOf } from "../permissions.sys.mjs";
import { hostOf } from "../settings-file.sys.mjs";
import { tabs } from "../tabs.sys.mjs";

export const listTabs = {
  run() {
    return JSON.stringify(tabs.all().map(describe).filter(Boolean), null, 1);
  },
};

function describe(tab) {
  if (isHidden(tab)) {
    return null;
  }
  const id = tabs.id(tab);
  const owner = tabs.isAgents(tab) ? "agent" : "user";
  const page = tab.linkedBrowser.browsingContext?.currentWindowGlobal;
  const site = page && siteOf(page);
  if (!site) {
    return { id, owner, note: "No web page is open." };
  }
  const { refusal, ask } = decide(tab, site, "read-only");
  if (refusal) {
    return null;
  }
  if (ask) {
    return { id, owner, note: "This page needs the user's permission. Reading it asks the user." };
  }
  return { id, owner, title: page.documentTitle, address: page.documentURI.spec };
}

export const closeTab = {
  run(call, { tab: id }) {
    const tab = call.useTab(id);
    if (!tabs.isAgents(tab)) {
      throw new ToolError("This tab is the user's. You can only close your own tabs.", "refused");
    }
    const page = tab.linkedBrowser.browsingContext?.currentWindowGlobal;
    const site = page && siteOf(page);
    call.logged.site = site ? hostOf(site) : "";
    tab.documentGlobal.gBrowser.removeTab(tab, { skipPermitUnload: true });
    return "Closed.";
  },
};
