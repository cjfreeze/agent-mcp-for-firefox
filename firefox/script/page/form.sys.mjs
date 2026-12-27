import { areasOf, describe, isMasked, kindOf, PageError, quote, squeeze } from "./describe.sys.mjs";

export function choose(select, wanted) {
  if (select.localName !== "select") {
    throw new PageError(`${describe(select)} is not a list of Firefox's own. Click it, then click an option.`);
  }
  if (select.matches(":disabled")) {
    throw new PageError(`${describe(select)} is disabled.`);
  }
  if (!areasOf(select).length) {
    throw new PageError(`${describe(select)} is hidden.`);
  }
  if (!select.multiple && wanted.length !== 1) {
    throw new PageError("This list takes exactly one option.");
  }
  const options = new Set(wanted.map((text) => findOption(select, text)));
  const isChanged = [...select.options].some((option) => option.selected !== options.has(option));
  if (isChanged) {
    if (select.multiple) {
      for (const option of select.options) {
        option.selected = options.has(option);
      }
    } else {
      [...options][0].selected = true;
    }
    const input = select.documentGlobal.windowUtils.setHandlingUserInput(true);
    try {
      select.userFinishedInteracting(true);
    } finally {
      input.destruct();
    }
  }
  if (!select.isConnected) {
    return { kind: kindOf(select), isGone: true };
  }
  const selected = isMasked(select) ? "(hidden)" : [...select.selectedOptions].map((option) => squeeze(option.label));
  return { kind: kindOf(select), selected };
}

/** The options with this label or, if there are none, with this value. */
function optionsCalled(select, text) {
  const options = [...select.options];
  const byLabel = options.filter((option) => squeeze(option.label) === squeeze(text));
  return byLabel.length ? byLabel : options.filter((option) => option.value === text);
}

function findOption(select, text) {
  const found = optionsCalled(select, text);
  if (!found.length) {
    throw new PageError(`${describe(select)} has no option ${quote(text)}.`);
  }
  if (found.length > 1) {
    const values = found
      .filter((option) => optionsCalled(select, option.value).every((other) => other === option))
      .map((option) => quote(option.value));
    const advice = values.length
      ? `Use the value of one: ${values.join(", ")}.`
      : "Their values don't tell them apart either.";
    throw new PageError(`Several options are called ${quote(text)}. ${advice}`);
  }
  if (found[0].matches(":disabled")) {
    throw new PageError(`The option ${quote(text)} is disabled.`);
  }
  return found[0];
}
