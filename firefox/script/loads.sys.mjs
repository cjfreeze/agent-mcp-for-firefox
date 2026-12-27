import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { dialogs } from "./dialogs.sys.mjs";
import { DialogError } from "./errors.sys.mjs";
import { guard } from "./guard.sys.mjs";
import { decide, siteOf } from "./permissions.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

// How long to wait for the rest of a page once it has started to show.
const SETTLE_TIME = 15_000;

// How long a page may take to start a load after a click.
const REACTION_TIME = 300;

export const RESPONSES = [
  "http-on-examine-response",
  "http-on-examine-cached-response",
  "http-on-examine-merged-response",
];

/**
 * Waits for the page load that start begins, up to the end of the call.
 * start can resolve to false if there is no load to wait for. With a target,
 * the load of another page in its place ends the wait too.
 */
export async function watchLoad(call, load, start, target) {
  const { tab } = call;
  const browser = tab.linkedBrowser;
  const { promise, resolve } = Promise.withResolvers();
  let httpStatus;
  const onReplaced = () => {
    load.isReplaced = true;
    if (target) {
      resolve({});
    }
  };
  guard.follow(tab, Object.assign(load, { onReplaced }));

  const onResponse = (subject) => {
    const channel = subject.QueryInterface(Ci.nsIHttpChannel);
    const { externalContentPolicyType: type, targetBrowsingContext } = channel.loadInfo;
    if (type === Ci.nsIContentPolicy.TYPE_DOCUMENT && tabs.ofContext(targetBrowsingContext) === tab) {
      httpStatus = channel.responseStatus;
    }
  };
  const { STATE_STOP, STATE_IS_NETWORK, LOCATION_CHANGE_SAME_DOCUMENT, LOCATION_CHANGE_ERROR_PAGE } =
    Ci.nsIWebProgressListener;
  const listener = {
    QueryInterface: ChromeUtils.generateQI(["nsIWebProgressListener", "nsISupportsWeakReference"]),
    onStateChange(progress, _request, flags, status) {
      const isEnd = flags & STATE_STOP && flags & STATE_IS_NETWORK;
      // An older load that this one replaced also ends here, as aborted.
      if (progress.isTopLevel && isEnd && status !== Cr.NS_BINDING_ABORTED) {
        resolve(Components.isSuccessCode(status) ? {} : { error: Components.Exception("", status).name });
      }
    },
    onLocationChange(progress, _request, uri, flags) {
      if (!progress.isTopLevel || flags & LOCATION_CHANGE_ERROR_PAGE || uri.spec === "about:blank") {
        return;
      }
      if (flags & LOCATION_CHANGE_SAME_DOCUMENT) {
        if (!load.uri && target?.equals(uri)) {
          resolve({});
        }
        return;
      }
      load.isShown = true;
      if (target && !uri.equalsExceptRef(load.uri ?? target)) {
        onReplaced();
      }
      setTimeout(resolve, SETTLE_TIME, { isLoading: true });
    },
  };

  for (const topic of RESPONSES) {
    Services.obs.addObserver(onResponse, topic);
  }
  browser.addProgressListener(listener, Ci.nsIWebProgress.NOTIFY_STATE_ALL | Ci.nsIWebProgress.NOTIFY_LOCATION);
  try {
    if ((await start()) === false) {
      return {};
    }
    const end = await call.wait(dialogs.race(tab, promise)).catch((error) => {
      if (!(error instanceof DialogError)) {
        browser.stop();
      }
      throw error;
    });
    return { ...end, httpStatus };
  } finally {
    browser.removeProgressListener(listener);
    for (const topic of RESPONSES) {
      Services.obs.removeObserver(onResponse, topic);
    }
  }
}

/**
 * Does something in a page and waits for a load it starts. Returns the address
 * afterwards, and notes about dialogs and loads that didn't work out.
 */
export async function follow(call, action) {
  const { tab } = call;
  const load = {};
  const after = {};
  try {
    const { error, isLoading } = await watchLoad(call, load, async () => {
      await action();
      await call.wait(dialogs.race(tab, new Promise((resolve) => setTimeout(resolve, REACTION_TIME))));
      return Boolean(load.uri);
    });
    if (load.refusal) {
      after.note = `This led to a page that was not opened. ${load.refusal}`;
    } else if (error) {
      after.note = `This led to a page that did not load, or to a download (${error}).`;
    } else if (load.isReplaced) {
      after.note = "Another page load took the place of the one this started.";
    } else if (isLoading) {
      after.note = "Parts of the page are still loading.";
    }
  } catch (error) {
    if (!(error instanceof DialogError) || !call.mayHaveActed) {
      throw error;
    }
    after.dialog = error.message;
  }
  const page = tab.linkedBrowser.browsingContext?.currentWindowGlobal;
  const { refusal, ask } = decide(tab, page && siteOf(page), "read-only");
  after.address = refusal || ask ? "(not available)" : page.documentURI.spec;
  return after;
}
