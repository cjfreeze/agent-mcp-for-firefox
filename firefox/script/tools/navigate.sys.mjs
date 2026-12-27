import { DialogError, ToolError } from "../errors.sys.mjs";
import { watchLoad } from "../loads.sys.mjs";
import { decide } from "../permissions.sys.mjs";
import { isAsking } from "../prompt.sys.mjs";
import { tabs } from "../tabs.sys.mjs";

const HISTORY_STEPS = { back: -1, forward: 1 };

export const openTab = {
  async run(call, { address }) {
    const uri = parseAddress(address);
    const tab = tabs.open();
    if (!tab) {
      throw new ToolError("No normal Firefox window is open. Private windows can't be used.");
    }
    call.tab = tab;
    const load = {};
    try {
      return await call.exclusively(() => goTo(call, uri, load));
    } catch (error) {
      if (!tab.closing && !load.isReplaced) {
        tab.documentGlobal.gBrowser.removeTab(tab, { skipPermitUnload: true });
      }
      throw error;
    }
  },
};

export const navigate = {
  async run(call, { tab: id, address, action }) {
    if (Boolean(address) === Boolean(action)) {
      throw new ToolError("Give either an address or an action.");
    }
    const uri = address && parseAddress(address);
    call.useTab(id);
    return call.exclusively(() => {
      const { linkedBrowser: browser } = call.useTab(id); // Its page may have changed while waiting.
      if (uri) {
        return goTo(call, uri);
      }
      if (action === "reload") {
        return open(call, browser.currentURI, () => browser.reload());
      }
      const history = browser.browsingContext.sessionHistory;
      const index = history.index + HISTORY_STEPS[action];
      if (index < 0 || index >= history.count) {
        throw new ToolError(`This tab has no page to go ${action} to.`);
      }
      return open(call, history.getEntryAtIndex(index).URI, () => browser.gotoIndex(index));
    });
  },
};

function parseAddress(address) {
  const url = URL.parse(address);
  if (!url || !/^https?:$/.test(url.protocol)) {
    throw new ToolError("The address must be complete and start with http:// or https://.");
  }
  return url.URI;
}

function goTo(call, uri, load = {}) {
  const { linkedBrowser: browser } = call.tab;
  load.principal = Services.scriptSecurityManager.createNullPrincipal({});
  return open(call, uri, () => browser.loadURI(uri, { triggeringPrincipal: load.principal }), load);
}

/** Starts a page load, waits for it and describes the page it ends on. */
async function open(call, uri, start, load = {}) {
  const { tab } = call;
  // The guard asks the user if necessary, once the request is about to leave.
  const mayLoad = () => {
    const verdict = decide(tab, load.uri ?? uri, "full");
    return verdict.ask && isAsking(tab) ? {} : verdict;
  };
  const { refusal } = mayLoad();
  if (refusal) {
    throw new ToolError(refusal, "refused");
  }
  const loaded = call.require(mayLoad);
  let end;
  try {
    end = await watchLoad(call, load, start, uri);
  } catch (error) {
    if (error instanceof DialogError) {
      return JSON.stringify({ tab: tabs.id(tab), dialog: error.message });
    }
    call.mayHaveActed = Boolean(load.isSent);
    throw error;
  }
  const { httpStatus, error, isLoading } = end;
  loaded();
  if (load.refusal) {
    throw new ToolError(load.refusal, "refused");
  }
  if (error) {
    throw new ToolError(
      `The page did not load (${error}). If the address is a download, it can't be opened as a page.`,
    );
  }
  call.mayHaveActed = true;
  if (load.isReplaced) {
    throw new ToolError("Another page was opened in this tab instead.");
  }
  const page = tab.linkedBrowser.browsingContext.currentWindowGlobal;
  await call.permit(page, "read-only");
  return JSON.stringify({
    tab: tabs.id(tab),
    address: page.documentURI.spec,
    status: httpStatus,
    note: isLoading ? "Parts of the page are still loading." : undefined,
  });
}
