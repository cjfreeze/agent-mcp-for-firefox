import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { areasOf, describe, isEditingHost, isMasked, isTextField, kindOf, PageError, quote } from "./describe.sys.mjs";
import { openKeyboard } from "./keys.sys.mjs";

const PICKERS = new Set(["color", "date", "datetime-local", "month", "range", "time", "week"]);
const PAUSE_EVERY = 20; // Lets the page respond, and lets the user stop it.
const SETTLE_TIME = 100;

const sleep = (time) => new Promise((resolve) => setTimeout(resolve, time));

/** Types into a field with real key events, and reads back what it holds. */
export async function type(target, { text, append }, mayGoOn) {
  const field = editable(target);
  checkText(field, text);
  if (PICKERS.has(field.type)) {
    if (append) {
      throw new PageError(`${describe(field)} takes only a whole value, so append doesn't work here.`);
    }
    field.setUserInput(text);
    return { ...(await result(field, text)), wasSet: true };
  }

  field.focus();
  if (!hasFocus(field)) {
    throw new PageError(`${describe(field)} doesn't take the focus.`);
  }
  const expected = append ? contentOf(field) + text : text;
  select(field, append);
  if (text || (!append && contentOf(field))) {
    await press(field, text, mayGoOn);
  }
  return result(field, expected);
}

/** Throws if a field can't hold this text. */
export function checkText(field, text) {
  if (/[\r\0]/.test(text)) {
    throw new PageError("Fields can't hold carriage returns or null characters. Use \\n alone for a line break.");
  }
  if (field.localName === "input" && text.includes("\n")) {
    throw new PageError("This field has only one line, so the text can't have line breaks.");
  }
}

/** The field to type into, if the user could type into it too. */
export function editable(element) {
  let field = element;
  while (field.isContentEditable && !isEditingHost(field)) {
    field = field.parentElement;
  }
  const what = describe(field);
  if (!isTextField(field) && !isEditingHost(field) && !PICKERS.has(field.type) && field.type !== "number") {
    throw new PageError(`${what} is not a text field.`);
  }
  if (field.matches(":disabled") || field.readOnly) {
    throw new PageError(`${what} is ${field.readOnly ? "read-only" : "disabled"}.`);
  }
  if (!areasOf(field).length) {
    throw new PageError(`${what} is hidden.`);
  }
  return field;
}

const hasFocus = (field) => field.getRootNode().activeElement === field;

/** Selects everything, or puts the cursor at the end. */
function select(field, append) {
  const selection = field.editor?.selection ?? field.documentGlobal.getSelection();
  if (field.select) {
    field.select();
  } else {
    selection.selectAllChildren(field);
  }
  if (append && selection.rangeCount) {
    selection.collapseToEnd();
  }
}

async function press(field, text, mayGoOn) {
  const strike = openKeyboard(field.documentGlobal);
  const keys = text ? [...text] : ["Backspace"];
  let resumed = ChromeUtils.now();
  for (const [index, key] of keys.entries()) {
    if (ChromeUtils.now() - resumed > PAUSE_EVERY) {
      await sleep(0);
      resumed = ChromeUtils.now();
    }
    if (!mayGoOn() || !field.isConnected || !hasFocus(field)) {
      throw new PageError(`Typing stopped after ${index} of ${keys.length} characters: the focus moved.`, index > 0);
    }
    strike(key === "\n" ? "Enter" : key);
  }
}

// Editors end with an extra line break that isn't shown.
const contentOf = (field) => (isEditingHost(field) ? field.innerText.replace(/\n$/, "") : field.value);

/** Pages often correct a field shortly after it changes, so this waits a little. */
async function result(field, expected) {
  await sleep(SETTLE_TIME);
  if (!field.isConnected) {
    return { kind: kindOf(field), stuck: false, isGone: true };
  }
  const content = contentOf(field);
  const stuck = content === expected;
  return {
    kind: kindOf(field),
    stuck,
    isSpacing: !stuck && content.replace(/\s+/g, "") === expected.replace(/\s+/g, ""),
    content: stuck ? undefined : isMasked(field) ? "(hidden)" : quote(content),
  };
}
