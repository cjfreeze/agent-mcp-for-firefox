import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { dialogs } from "../dialogs.sys.mjs";
import { ToolError } from "../errors.sys.mjs";
import { follow } from "../loads.sys.mjs";

const POLL = 50;

export const handleDialog = {
  run(call, { tab: id, action, text }) {
    const tab = call.useTab(id);
    const dialog = dialogs.of(tab);
    if (!dialog) {
      throw new ToolError("This tab has no open dialog.");
    }
    const page = dialog.frame?.currentWindowGlobal;
    if (!page) {
      throw new ToolError("Only the user can answer this dialog. Firefox shows it, not the page.");
    }
    if (text !== undefined && (dialog.type !== "prompt" || action !== "accept")) {
      throw new ToolError("Text is only for accepting a prompt.");
    }
    return call.exclusively(async () => {
      await call.permit(page, "full");
      const { ui } = dialog;
      const button = action === "accept" ? ui.button0 : ui.button1;
      const isOpen = () => dialogs.of(tab)?.ui === ui;
      const until = async (done) => {
        while (isOpen() && !done()) {
          await call.wait(new Promise((resolve) => setTimeout(resolve, POLL)));
        }
      };
      await until(() => !button.disabled); // Firefox enables it after a moment.
      if (!isOpen()) {
        throw new ToolError("The dialog was closed before this tool could answer it.");
      }
      return JSON.stringify({
        answered: dialog.type,
        ...(await follow(call, async () => {
          if (text !== undefined) {
            ui.loginTextbox.value = text;
          }
          call.mayHaveActed = true;
          const element = ui.prompt.document.getElementById("commonDialog");
          if (action === "accept") {
            element.acceptDialog();
          } else {
            element.cancelDialog();
          }
          await until(() => false);
        })),
      });
    });
  },
};
