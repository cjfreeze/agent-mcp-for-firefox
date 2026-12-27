import { config } from "./config.sys.mjs";
import { link } from "./link.sys.mjs";
import { hostOf } from "./settings-file.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const LEVELS = ["off", "read-only", "full"];

// Sites the user allowed once: tab key -> { visit, hosts }. A visit lasts until
// the tab's page moves to another host.
const allowedOnce = new WeakMap();

export function start() {
  Services.obs.addObserver(({ gBrowser }) => {
    gBrowser.addTabsProgressListener({
      onLocationChange(browser, progress, _request, uri) {
        const key = browser.permanentKey;
        if (
          progress.isTopLevel &&
          allowedOnce.has(key) &&
          !(isWeb(uri) && hostOf(uri) === allowedOnce.get(key).visit)
        ) {
          allowedOnce.delete(key);
        }
      },
    });
  }, "browser-delayed-startup-finished");
}

/** The http(s) address whose site rules apply to a document, or null. */
export function siteOf(windowGlobal) {
  const principal = windowGlobal.documentPrincipal;
  // Sandboxed frames have no address of their own, but remember who made them.
  const uri = (principal.isNullPrincipal ? principal.precursorPrincipal : principal)?.URI;
  return isWeb(uri) ? uri : null;
}

/** The same for the page in a tab. A page that failed to load counts as what it should have been. */
function siteOfTab({ linkedBrowser: { browsingContext, currentURI } }) {
  const page = browsingContext?.currentWindowGlobal;
  return page ? (siteOf(page) ?? (isWeb(currentURI) ? currentURI : null)) : null;
}

/** Whether a tab is the user's and the agent may not even know about it. */
export const isHidden = (tab) => !tabs.isAgents(tab) && Boolean(decide(tab, siteOfTab(tab), "read-only").refusal);

/** Why nothing at all is allowed right now, or null. */
export function closedReason() {
  if (config.error) {
    return `Everything is refused because of a mistake in the settings: ${config.error}.`;
  }
  return config.enabled
    ? null
    : "The user turned agent access off. Only the user can turn it on, with the toolbar button in Firefox.";
}

export const unanswered = (host) =>
  `${host} needs the user's permission. Ask the user to answer the question in Firefox, then try again.`;

export const switchedOff = (feature) =>
  `This is switched off here. The setting is ${feature}. Only the user can turn it on.`;

/**
 * Decides whether the agent may do something. Nothing else grants access.
 *
 * needs is "read-only" or "full". feature is a setting that must be on as well.
 * choice is what the user chose for the tab.
 * Returns {}, { refusal } or { ask: host }.
 */
export function decide(tab, uri, needs, feature, choice = config.forTab(tabs.key(tab))) {
  const closed = closedReason();
  if (closed) {
    return { refusal: closed };
  }
  if (tabs.isPrivate(tab)) {
    return { refusal: "Private windows are never available." };
  }
  if (!isWeb(uri)) {
    return { refusal: "Only http and https pages are available. Navigate to one first." };
  }
  if (isOwnEndpoint(uri)) {
    return { refusal: "This server's own address is not available to the agent." };
  }

  const host = hostOf(uri);
  const pageSite = siteOfTab(tab);
  const settings = config.forHost(host);
  // A rule for a frame's site doesn't open up the page around it.
  const pageSettings = pageSite ? config.forHost(hostOf(pageSite)) : settings;
  if (settings.access === "never") {
    return { refusal: `The user's settings never allow ${host}.` };
  }
  if (feature && (settings[feature] === "off" || pageSettings[feature] === "off")) {
    return { refusal: switchedOff(feature) };
  }

  const level = Math.min(tabLevel(tab, host, choice), pageSite ? tabLevel(tab, hostOf(pageSite), choice) : Infinity);
  if (level < LEVELS.indexOf(needs)) {
    const allowed = level ? "you may only read it" : "you have no access to it";
    return {
      refusal: `This tab is the user's, and ${allowed}. The user can change that with "Agent access" in the tab's menu, or with the setting human_tabs. Or open your own tab.`,
    };
  }
  if (settings.access === "ask" && !allowedOnce.get(tabs.key(tab))?.hosts.has(host)) {
    return { ask: host };
  }
  return {};
}

/** The address that an error page stands for, or null. */
function failedAddress({ documentURI }) {
  const address = documentURI?.schemeIs("about") && URL.parse(documentURI.spec)?.searchParams.get("u");
  return (address && URL.parse(address)?.URI) || null;
}

/** Why the agent can't read a frame, in words about the frame alone, or null. A blocked site is not named. */
export function closedFrame(tab, windowGlobal, mayAsk) {
  const site = siteOf(windowGlobal);
  const uri = site ?? failedAddress(windowGlobal);
  const host = isWeb(uri) ? hostOf(uri) : "";
  if (host && config.forHost(host).access === "never") {
    return "a frame from a site the user has blocked";
  }
  if (host && isOwnEndpoint(uri)) {
    return "a frame with this server's own address";
  }
  const { refusal, ask } = host ? decide(tab, uri, "read-only") : {};
  if (refusal) {
    return `a frame from ${host} is closed by the user's settings`;
  }
  if (!site) {
    return "a frame that shows no web page";
  }
  return ask && !mayAsk
    ? `a frame from ${ask}, which the user hasn't allowed yet. To ask for it, read the frame's element`
    : null;
}

/** The agent's access to a tab as it is now, and what the user can choose for it. */
export function accessTo(tab) {
  const site = siteOfTab(tab);
  const host = site ? hostOf(site) : "";
  const isClosed = tabs.isPrivate(tab) || config.forHost(host).access === "never";
  return {
    level: isClosed ? "off" : LEVELS[tabLevel(tab, host, config.forTab(tabs.key(tab)))],
    choices: isClosed ? ["off"] : LEVELS.slice(0, highestLevel(host) + 1),
  };
}

function tabLevel(tab, host, choice) {
  if (tabs.isAgents(tab)) {
    return LEVELS.indexOf("full");
  }
  return choice
    ? Math.min(LEVELS.indexOf(choice), highestLevel(host))
    : LEVELS.indexOf(config.forHost(host).human_tabs);
}

/** A site rule limits the choice for a tab. The general setting doesn't. */
const highestLevel = (host) => LEVELS.indexOf(config.ruleFor(host).human_tabs ?? "full");

export function allowOnce(tab, host, isPage) {
  const page = tab.linkedBrowser.browsingContext.currentWindowGlobal;
  const visit = isPage ? host : hostOf(siteOf(page));
  const old = allowedOnce.get(tabs.key(tab));
  const hosts = old?.visit === visit ? old.hosts : new Set();
  allowedOnce.set(tabs.key(tab), { visit, hosts: hosts.add(host) });
}

function isWeb(uri) {
  return Boolean(uri) && (uri.schemeIs("http") || uri.schemeIs("https"));
}

function isOwnEndpoint(uri) {
  const host = hostOf(uri);
  const isLocalName = /(^|\.)localhost$/.test(host);
  const isAddress = host.includes(":") || /^[\d.]+$/.test(host);
  const port = uri.port === -1 ? (uri.schemeIs("https") ? 443 : 80) : uri.port;
  return (
    (isLocalName || isAddress) &&
    [config.general.port, config.general.link_port, link.endpointPort].includes(String(port))
  );
}
