import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { DialogError, ToolError } from "../errors.sys.mjs";
import { openUpload } from "../files.sys.mjs";
import { follow } from "../loads.sys.mjs";
import { pages } from "../pages.sys.mjs";

const AIM_ATTEMPTS = 10; // The page may still be loading, scrolling or moving things.
const AIM_PAUSE = 100;

// What Firefox would have done in front of the user, and the tool to use instead.
const INSTEAD = {
  list: "This opens a list that only the user could see, so it was kept closed. Use choose_option.",
  picker: "This opens a picker that only the user could see, so it was kept closed. Use type_text.",
  scroll: "This key doesn't scroll in a background tab. Use scroll.",
  file: "The page asked for a file. Firefox's file dialog was kept closed. Use upload_file.",
};

const GONE = "The page removed or replaced this element, so the result wasn't checked. Take a new snapshot.";

export const click = {
  run(call, { tab, element, button = "left", modifiers = [] }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const { frame, target } = await pages.find(call, element, "full");
      let answer = {};
      const after = await follow(call, async () => {
        answer = await clickOn(call, frame, target, { button, modifiers });
      });
      const { receivedBy, pressedOn, kind, wanted } = answer;
      call.logged.element += kind ? ` ${kind}` : "";
      if (!after.dialog && !receivedBy) {
        const pressed = pressedOn ? `Only the mouse press arrived, on ${pressedOn}.` : "No mouse event arrived.";
        throw new ToolError(`The page received no click. ${pressed}`);
      }
      return JSON.stringify({ clicked: receivedBy, ...withNote(after, INSTEAD[wanted]) });
    });
  },
};

const withNote = (after, note) => ({ ...after, note: [note, after.note].filter(Boolean).join(" ") || undefined });

async function clickOn(call, frame, target, options) {
  const point = await aim(call, frame, target);
  call.recheck();
  call.mayHaveActed = true;
  return pages.ask(call, frame, "click", { target, ...point, ...options });
}

/**
 * Finds a point where the element is on top, in its frame and in every page
 * around it, and moves the mouse there.
 */
async function aim(call, frame, target) {
  for (let attempt = 1; ; attempt++) {
    const point = await pages.ask(call, frame, "aim", { target, scroll: attempt > 1 });
    let { blocked, x, y } = point;
    for (
      let { browsingContext } = frame;
      !blocked && browsingContext.parent;
      browsingContext = browsingContext.parent
    ) {
      const around = browsingContext.parent.currentWindowGlobal;
      ({ blocked, x, y } = await pages.ask(call, around, "locate", { frame: browsingContext.id, x, y }));
    }
    if (!blocked) {
      if (await pages.ask(call, frame, "hover", { target, ...point })) {
        return point;
      }
      blocked = "the page doesn't accept the mouse yet";
    }
    if (attempt === AIM_ATTEMPTS) {
      throw new ToolError(`Nothing was clicked: ${blocked}.`);
    }
    await call.wait(new Promise((resolve) => setTimeout(resolve, AIM_PAUSE)));
  }
}

export const typeText = {
  run(call, { tab, element, text, append = false }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const { frame, target } = await pages.find(call, element, "full");
      call.recheck();
      call.mayHaveActed = true;
      try {
        const { kind, stuck, content, isGone, isSpacing, wasSet } = await pages.ask(call, frame, "type", {
          target,
          text,
          append,
        });
        call.logged.element += ` ${kind}`;
        const notes = [
          wasSet && "This kind of field was set directly, without key events.",
          isSpacing && "Only spaces or line breaks differ. Editors often store them in their own way.",
          isGone && GONE,
          !stuck &&
            !isGone &&
            !isSpacing &&
            "The field doesn't hold the text that was typed. The page may have changed it.",
        ];
        return JSON.stringify({ stuck, content, note: notes.filter(Boolean).join(" ") || undefined });
      } catch (error) {
        pages.tell(frame, "stop");
        if (error instanceof DialogError) {
          throw new ToolError(`Typing stopped. ${error.message}`);
        }
        throw error;
      }
    });
  },
};

const KEYS = /^(Enter|Tab|Escape|Backspace|Delete|Home|End|PageUp|PageDown|Arrow(Up|Down|Left|Right)|F([1-9]|1[0-2]))$/;

export const pressKey = {
  run(call, { tab, key, modifiers = [] }) {
    call.useTab(tab);
    const isOne = [...key].length === 1 && !/\p{C}/u.test(key);
    if (!isOne && !KEYS.test(key)) {
      throw new ToolError(`There is no key "${key}". Give one character, or a name such as Enter, Tab or ArrowDown.`);
    }
    const isCommand = modifiers.includes("ctrl") || modifiers.includes("meta");
    if ((isCommand && /^[cvx]$/i.test(key)) || (modifiers.includes("shift") && key === "Delete")) {
      throw new ToolError("This would use the user's clipboard. Use read_text and type_text instead.");
    }
    return call.exclusively(async () => {
      let frame = await pages.open(call, "full");
      for (;;) {
        const { frame: id } = await pages.ask(call, frame, "focused-frame");
        const inner = pages.frameIn(frame, id);
        if (!inner) {
          break;
        }
        await call.permit(inner, "full");
        frame = inner;
      }
      let answer = {};
      const after = await follow(call, async () => {
        call.recheck();
        call.mayHaveActed = true;
        answer = await pages.ask(call, frame, "press", { key, modifiers });
      });
      call.logged.element = answer.kind ?? "";
      return JSON.stringify({ focused: answer.focused, ...withNote(after, INSTEAD[answer.wanted]) });
    });
  },
};

export const chooseOption = {
  run(call, { tab, element, options }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const { frame, target } = await pages.find(call, element, "full");
      let answer = {};
      const after = await follow(call, async () => {
        call.recheck();
        call.mayHaveActed = true;
        answer = await pages.ask(call, frame, "choose", { target, options });
      });
      call.logged.element += answer.kind ? ` ${answer.kind}` : "";
      return JSON.stringify({ selected: answer.selected, ...withNote(after, answer.isGone && GONE) });
    });
  },
};

export const uploadFile = {
  run(call, { tab, element, path }) {
    call.useTab(tab);
    return call.exclusively(async () => {
      const { frame, target } = await pages.find(call, element, "full", "file_upload");
      const file = await openUpload(call, frame, path);
      let answer = {};
      const after = await follow(call, async () => {
        answer = await clickOn(call, frame, target, { file });
      });
      const { kind, wanted, isGiven } = answer;
      call.logged.element += kind ? ` ${kind}` : "";
      if (!isGiven && !after.dialog) {
        throw new ToolError(
          wanted === "file"
            ? "The page asked for a folder, or asked in another frame, so it got nothing."
            : "The page didn't ask for a file. Give the file field, its label or the button that opens the file dialog.",
        );
      }
      const note =
        after.dialog && "A dialog opened during the upload. Answer it, then see whether the page has the file.";
      return JSON.stringify({ name: file.name, size: file.size, ...withNote(after, note) });
    });
  },
};
