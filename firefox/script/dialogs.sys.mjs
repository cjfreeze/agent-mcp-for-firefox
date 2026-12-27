// The messages a page can show with alert, confirm and prompt, or when it asks
// whether to leave.

import { DialogError } from "./errors.sys.mjs";
import { decide, siteOf } from "./permissions.sys.mjs";

const OPENED = "common-dialog-loaded";

export const dialogs = {
  /** The dialog on top of a tab, or null. */
  of(tab) {
    const { gBrowser } = tab.documentGlobal;
    const box = gBrowser.getTabDialogBox(tab.linkedBrowser);
    const open = [...box.getTabDialogManager().dialogs, ...box.getContentDialogManager().dialogs];
    const found = open.map((dialog) => dialog.frameContentWindow?.Dialog).find((dialog) => dialog?.args);
    if (!found) {
      return null;
    }
    const { args, ui } = found;
    return {
      ui,
      type: args.inPermitUnload ? "leave page" : args.promptType.replace("Check", ""),
      text: args.text,
      // Sign-in windows and the like belong to Firefox, not to a page.
      frame: args.modalType === Services.prompt.MODAL_TYPE_CONTENT ? args.owningBrowsingContext : null,
    };
  },

  check(tab) {
    const dialog = dialogs.of(tab);
    if (dialog) {
      throw new DialogError(explain(tab, dialog));
    }
  },

  /** Waits for a promise, but fails as soon as the tab has an open dialog. */
  async race(tab, promise) {
    dialogs.check(tab);
    const opened = Promise.withResolvers();
    const check = () => {
      try {
        dialogs.check(tab);
      } catch (error) {
        opened.reject(error);
      }
    };
    Services.obs.addObserver(check, OPENED);
    try {
      return await Promise.race([promise, opened.promise]);
    } finally {
      Services.obs.removeObserver(check, OPENED);
      promise.catch(() => {}); // It may still fail after the dialog.
    }
  },
};

function explain(tab, { type, text, frame }) {
  if (!frame) {
    return "Firefox is showing a dialog in this tab that only the user can answer.";
  }
  const page = frame.currentWindowGlobal;
  const { refusal, ask } = decide(tab, page && siteOf(page), "read-only");
  const words = refusal || ask ? "" : `: ${JSON.stringify(text)}`;
  return `The page is showing a dialog (${type})${words}. Use handle_dialog to answer it.`;
}
