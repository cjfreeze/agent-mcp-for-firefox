import { clearTimeout, setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { DISPLAY_NAME, NAME } from "./app.sys.mjs";
import { config } from "./config.sys.mjs";
import { allowOnce } from "./permissions.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const ANSWER_TIME = 60_000;

const open = new Map(); // "tab id, host" -> { promise, recheck }

export const isAsking = (tab) => [...open.keys()].some((key) => key.startsWith(`${tabs.id(tab)} `));

/**
 * Asks the user about a site, in Firefox's own notification bar. Resolves when
 * the user has answered, the question no longer matters or the time is up.
 * isPage says whether the host is the tab's own page or a frame in it.
 */
export function askUser(tab, host, isPage, isNeeded) {
  const key = `${tabs.id(tab)} ${host}`;
  if (!open.has(key)) {
    const { promise, resolve } = Promise.withResolvers();
    const recheck = () => !isNeeded() && resolve();
    open.set(key, { promise, recheck });
    show(tab, host, isPage, promise, resolve)
      .catch(console.error)
      .finally(() => open.delete(key));
  }
  return open.get(key).promise;
}

config.onChange(() => {
  for (const { recheck } of open.values()) {
    recheck();
  }
});

async function show(tab, host, isPage, answered, resolve) {
  const box = tab.documentGlobal.gNotificationBox;
  let isAnswered = false;
  // The bar goes away right after a click, before the answer is saved.
  const giveUp = () => isAnswered || resolve();
  const answer = (label, accessKey, action) => ({
    label,
    accessKey,
    callback: () => {
      isAnswered = true;
      Promise.resolve(action()).catch(console.error).finally(resolve);
    },
  });
  const timer = setTimeout(giveUp, ANSWER_TIME);
  tab.addEventListener("TabClose", resolve, { once: true });
  const bar = await box.appendNotification(
    `${NAME}-permission`,
    {
      label: `${DISPLAY_NAME}: your agent wants to use ${host}. “Allow once” lasts until this tab leaves the site.`,
      priority: box.PRIORITY_WARNING_HIGH,
      eventCallback: giveUp,
    },
    [
      answer("Allow once", "o", () => allowOnce(tab, host, isPage)),
      answer("Always allow", "a", () => config.set(host, "access", "allow")),
      answer("Never", "n", () => config.set(host, "access", "never")),
    ],
  );
  await answered;
  clearTimeout(timer);
  box.removeNotification(bar);
}
