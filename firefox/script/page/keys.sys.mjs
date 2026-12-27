import { describe, focusedIn, kindOf, PageError } from "./describe.sys.mjs";
import { keepClosed } from "./native-ui.sys.mjs";

const MODIFIERS = { alt: "Alt", ctrl: "Control", meta: "Meta", shift: "Shift" };

/** The frame that has the focus in this document, if the keys would go there. */
export const focusedFrame = (document) => ({ frame: focusedIn(document)?.browsingContext?.id });

/** Returns a function that presses and releases a key in whatever has the focus. */
export function openKeyboard(window) {
  const keyboard = Cc["@mozilla.org/text-input-processor;1"].createInstance(Ci.nsITextInputProcessor);
  if (!keyboard.beginInputTransactionForTests(window)) {
    throw new PageError("Firefox can't press keys right now. Try again.");
  }
  return (key, modifiers = []) => {
    const isCharacter = [...key].length === 1;
    const held = modifiers.map((name) => new window.KeyboardEvent("", { key: MODIFIERS[name] }));
    const event = new window.KeyboardEvent("", {
      key,
      code: isCharacter
        ? keyboard.guessCodeValueOfPrintableKeyInUSEnglishKeyboardLayout(key)
        : keyboard.computeCodeValueOfNonPrintableKey(key),
      keyCode: isCharacter ? keyboard.guessKeyCodeValueOfPrintableKeyInUSEnglishKeyboardLayout(key) : 0, // 0: by name
    });
    const flags = isCharacter ? keyboard.KEY_FORCE_PRINTABLE_KEY : keyboard.KEY_NON_PRINTABLE_KEY;
    for (const modifier of held) {
      keyboard.keydown(modifier);
    }
    keyboard.keydown(event, flags);
    keyboard.keyup(event, flags);
    for (const modifier of held.reverse()) {
      keyboard.keyup(modifier);
    }
  };
}

export function press(window, { key, modifiers }) {
  const { document } = window;
  const kind = kindOf(focusedIn(document) ?? document.documentElement);
  const strike = openKeyboard(window);
  const wanted = keepClosed(window, () => {
    const moveFocus = (event) => {
      if (event.defaultPrevented || event.ctrlKey || event.altKey || event.metaKey || !/^(Tab|F6)$/.test(event.key)) {
        return;
      }
      event.preventDefault(); // Firefox could move the focus out of the page, to the user's toolbar.
      if (event.key === "Tab") {
        const { MOVEFOCUS_FORWARD, MOVEFOCUS_BACKWARD, FLAG_BYKEY, FLAG_NOPARENTFRAME } = Ci.nsIFocusManager;
        const direction = event.shiftKey ? MOVEFOCUS_BACKWARD : MOVEFOCUS_FORWARD;
        Services.focus.moveFocus(window, null, direction, FLAG_BYKEY | FLAG_NOPARENTFRAME);
      }
    };
    const options = { capture: true, mozSystemGroup: true };
    window.windowRoot.addEventListener("keypress", moveFocus, options);
    try {
      strike(key, modifiers);
    } finally {
      window.windowRoot.removeEventListener("keypress", moveFocus, options);
    }
  });
  const focused = focusedIn(document);
  return { kind, focused: focused && describe(focused), wanted: Object.keys(wanted)[0] };
}
