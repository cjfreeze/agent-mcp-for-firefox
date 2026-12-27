import { DialogError, ToolError } from "../errors.sys.mjs";
import { follow } from "../loads.sys.mjs";
import { pages } from "../pages.sys.mjs";

export const runScript = {
  run(call, { tab, element, code }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const frame = element
        ? (await pages.find(call, element, "full", "run_scripts")).frame
        : await pages.open(call, "full", "run_scripts");
      let answer = "{}";
      const after = await follow(call, async () => {
        call.recheck();
        call.mayHaveActed = true;
        try {
          answer = await pages.ask(call, frame, "run-script", { code });
        } catch (error) {
          if (!(error instanceof DialogError)) {
            pages.tell(frame, "stop");
          }
          throw error;
        }
      });
      const { value, error } = JSON.parse(answer);
      if (error !== undefined) {
        call.mayHaveActed = false; // It ended, and the agent knows how.
        throw new ToolError(`The script stopped with an error: ${error}`);
      }
      return JSON.stringify({ result: value, ...after });
    });
  },
};
