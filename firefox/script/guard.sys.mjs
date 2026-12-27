// Checks every load of a page, frame or object in a tab the agent uses,
// including each redirect, before the request leaves Firefox. Some loads never
// get here (such as pages kept in memory for the back button), so tools always
// check the document they end up with as well.

import { isDriving } from "./calls.sys.mjs";
import { config } from "./config.sys.mjs";
import { decide, unanswered } from "./permissions.sys.mjs";
import { popups } from "./popups.sys.mjs";
import { askUser } from "./prompt.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const REQUEST = "http-on-modify-request";
const { TYPE_DOCUMENT, TYPE_SUBDOCUMENT, TYPE_OBJECT } = Ci.nsIContentPolicy;
const loads = new WeakMap(); // tab key -> Load

/**
 * The page load a tool follows in a tab.
 * @typedef {object} Load
 * @property {nsIPrincipal} [principal] What the tool starts it with, to tell it from other loads.
 * @property {Function} onReplaced Called if another load takes its place.
 * @property {boolean} [isShown] Whether its page has replaced the one before.
 * @property {nsIURI} [uri] Its last request.
 * @property {boolean} [isSent] Whether a request has left Firefox.
 * @property {string} [refusal] Why it was stopped.
 */

export const guard = {
  start: () => Services.obs.addObserver(onRequest, REQUEST),

  /** Follows the next load in this tab. Updates the given Load and returns it. */
  follow(tab, load) {
    loads.set(tabs.key(tab), load);
    return load;
  },
};

function onRequest(subject) {
  const channel = subject.QueryInterface(Ci.nsIHttpChannel);
  const type = channel.loadInfo.externalContentPolicyType;
  const isPage = type === TYPE_DOCUMENT;
  if (!isPage && type !== TYPE_SUBDOCUMENT && type !== TYPE_OBJECT) {
    return;
  }
  const tab = tabs.ofContext(channel.loadInfo.targetBrowsingContext);
  if (!tab || !config.enabled) {
    return;
  }
  popups.claim(tab);
  if (!tabs.isAgents(tab) && !isDriving(tab)) {
    return;
  }
  const load = (isPage && loads.get(tabs.key(tab))) || {};
  if (isReplacement(load, channel.loadInfo)) {
    load.onReplaced();
    if (!tabs.isAgents(tab) && (load.principal || channel.loadInfo.triggeringPrincipal.isSystemPrincipal)) {
      return; // The user went somewhere else in their own tab.
    }
  }
  load.uri = channel.URI;
  const check = () => decide(tab, channel.URI, "read-only");
  const { refusal, ask } = check();
  if (refusal) {
    stop(channel, load, refusal);
  } else if (ask && isPage) {
    // A frame may load. Its content stays closed until the user allows the site.
    channel.suspend();
    askUser(tab, ask, true, () => check().ask).then(() => {
      const now = check();
      if (now.refusal || now.ask) {
        stop(channel, load, now.refusal ?? unanswered(ask));
      } else {
        load.isSent = true;
      }
      channel.resume();
    });
  } else {
    load.isSent = true;
  }
}

/** Whether this is a new load, and not a redirect or something the followed page does. */
function isReplacement(load, loadInfo) {
  const { triggeringPrincipal: by, redirectChainIncludingInternalRedirects: redirects } = loadInfo;
  const isFollowed = load.principal ? by.equals(load.principal) : !load.uri;
  if (!load.onReplaced || isFollowed || redirects.length) {
    return false;
  }
  return !load.isShown || by.isSystemPrincipal || loadInfo.hasValidUserGestureActivation;
}

function stop(channel, load, refusal) {
  load.refusal = refusal;
  channel.cancel(Cr.NS_ERROR_BLOCKED_BY_POLICY);
}
