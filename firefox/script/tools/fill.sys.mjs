// Fills in secrets that the agent doesn't get to see. No message, result or log
// entry here may contain one.

import { AppConstants } from "resource://gre/modules/AppConstants.sys.mjs";
import { DISPLAY_NAME } from "../app.sys.mjs";
import { config } from "../config.sys.mjs";
import { ToolError } from "../errors.sys.mjs";
import { pages } from "../pages.sys.mjs";
import { switchedOff } from "../permissions.sys.mjs";

const lazy = {};
ChromeUtils.defineESModuleGetters(lazy, {
  formAutofillStorage: "resource://autofill/FormAutofillStorage.sys.mjs",
  OSKeyStore: "resource://gre/modules/OSKeyStore.sys.mjs",
});

export const listLogins = {
  async run(call, { tab, element }) {
    call.useTab(tab);
    const { frame } = await findPlace(call, element, "read-only", "saved_logins");
    const logins = await call.wait(savedLogins(frame));
    return JSON.stringify({ site: originOf(frame), usernames: [...new Set(logins.map(({ username }) => username))] });
  },
};

export const fillLogin = {
  run(call, { tab, username, element }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const { frame, target } = await findPlace(call, element, "full", "saved_logins");
      const [login] = (await call.wait(savedLogins(frame))).filter((saved) => saved.username === username);
      if (!login) {
        throw new ToolError(`Firefox has no login with this user name for ${originOf(frame)}. Use list_logins.`);
      }
      return JSON.stringify(await fill(call, frame, "fill-login", { target, username, password: login.password }));
    });
  },
};

export const listCards = {
  async run(call) {
    call.require(() => (config.isOnSomewhere("saved_cards") ? {} : { refusal: switchedOff("saved_cards") }));
    call.recheck();
    const cards = await call.wait(savedCards());
    return JSON.stringify(
      cards.map((card) => ({ card: card.guid, brand: card["cc-type"], last_four: card["cc-number"].slice(-4) })),
    );
  },
};

export const fillCard = {
  run(call, { tab, card: id, element }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const { frame, target } = await findPlace(call, element, "full", "saved_cards");
      const card = (await call.wait(savedCards())).find(({ guid }) => guid === id);
      if (!card) {
        throw new ToolError("Firefox has no card with this id. Use list_cards.");
      }
      await pages.ask(call, frame, "find-card-fields", { target });
      // In turn, because decrypting would also wait for the sign-in of another call.
      const number = await call.waitForUser(
        call.inTurn(lazy.OSKeyStore, async () => {
          await signIn(call);
          return call.wait(decryptNumber(card));
        }),
      );
      const details = Object.entries(card).filter(([key]) => /^cc-(?!number|csc)/.test(key));
      return JSON.stringify(
        await fill(call, frame, "fill-card", { target, card: { ...Object.fromEntries(details), "cc-number": number } }),
      );
    });
  },
};

/** For the fill command. It isn't a tool, so that no agent passes a secret along. */
export const fillValue = {
  run(call, { tab, field, value }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const { frame, target } = await findPlace(call, String(field), "full");
      const { state, kind } = await fill(call, frame, "fill-value", { target, value: String(value) });
      call.logged.element += ` ${kind}`;
      if (state === "not filled") {
        throw new ToolError("The page emptied the field again.");
      }
      return state === "filled"
        ? "Filled."
        : "Filled, but the field now holds something else. The page may have changed it.";
    });
  },
};

/** The document to fill in, once the agent may, and only if nobody can listen in. */
async function findPlace(call, element, needs, feature) {
  const place =
    element === undefined
      ? { frame: await pages.open(call, needs, feature) }
      : await pages.find(call, element, needs, feature);
  for (let context = place.frame.browsingContext; context; context = context.parent) {
    if (!context.currentWindowGlobal?.documentPrincipal.isOriginPotentiallyTrustworthy) {
      throw new ToolError("Saved logins, cards and secrets are only for HTTPS pages and this computer.", "refused");
    }
  }
  return place;
}

function fill(call, frame, name, data) {
  call.recheck();
  call.mayHaveActed = true;
  return pages.ask(call, frame, name, data);
}

/** The site as Firefox writes it in saved logins. */
function originOf(frame) {
  const { scheme, displayHostPort } = frame.documentPrincipal.URI;
  return `${scheme}://${displayHostPort}`;
}

/** The logins saved for exactly this origin, newest password first. */
async function savedLogins(frame) {
  requireUnlocked();
  const logins = await Services.logins.searchLoginsAsync({ origin: originOf(frame) });
  return logins
    .filter(({ httpRealm }) => httpRealm === null)
    .map((login) => login.QueryInterface(Ci.nsILoginMetaInfo))
    .sort((a, b) => b.timePasswordChanged - a.timePasswordChanged);
}

async function savedCards() {
  await lazy.formAutofillStorage.initialize();
  return lazy.formAutofillStorage.creditCards.getAll();
}

/**
 * On Windows and macOS, the user can have Firefox ask for the system's sign-in
 * before it fills a card. Then this does the same.
 */
async function signIn(call) {
  if (!lazy.OSKeyStore.canReauth() || !isSignInWanted()) {
    return;
  }
  const message =
    AppConstants.platform === "macosx" // The system puts "Firefox is trying to" before it.
      ? "let your agent fill a saved card"
      : `${DISPLAY_NAME}: your agent wants to fill a saved card.`;
  // While a sign-in is open, Firefox gives its answer to everyone who asks for
  // one. The user has to agree to this card on this site, so wait for the next.
  while (isSigningIn()) {
    await call.waitForUser(lazy.OSKeyStore.ensureLoggedIn(false));
  }
  const signedIn = lazy.OSKeyStore.ensureLoggedIn(message, DISPLAY_NAME, call.tab.documentGlobal);
  // A refusal is an answer here, not an error.
  if (!(await call.waitForUser(signedIn)).authenticated) {
    throw new ToolError("The user didn't sign in to unlock the card.", "locked");
  }
  call.recheck();
}

function isSigningIn() {
  const { isUIBusy } = lazy.OSKeyStore;
  if (typeof isUIBusy !== "boolean") {
    throw new ToolError(`${DISPLAY_NAME} can't ask for a sign-in in this version of Firefox. Look for an update.`);
  }
  return isUIBusy;
}

/** Firefox keeps this preference locked, which hides its value. */
function isSignInWanted() {
  const name = "extensions.formautofill.creditCards.os-auth.locked.enabled";
  Services.prefs.unlockPref(name);
  try {
    return Services.prefs.getBoolPref(name, true);
  } finally {
    Services.prefs.lockPref(name);
  }
}

async function decryptNumber(card) {
  requireUnlocked();
  const { creditCards } = lazy.formAutofillStorage;
  try {
    // Firefox ESR 153 has no decryptField.
    return await (creditCards.decryptField?.(card, "cc-number") ??
      lazy.OSKeyStore.decrypt(card["cc-number-encrypted"], "formautofill_cc"));
  } catch (error) {
    if (error.result !== Cr.NS_ERROR_ABORT) {
      throw error;
    }
    throw new ToolError(
      "The saved cards are locked. Ask the user to unlock the system's keyring, then try again.",
      "locked",
    );
  }
}

/** Reading a login or card while Firefox is locked would open a password prompt. */
function requireUnlocked() {
  if (!Services.logins.isLoggedIn) {
    throw new ToolError(
      "Firefox is locked. Ask the user to open Passwords in Firefox and enter the Primary Password, then try again.",
      "locked",
    );
  }
}
