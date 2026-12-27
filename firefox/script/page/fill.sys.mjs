// Fills in secrets. The answers say which fields were filled, never what they
// hold, and every field is masked before it gets its value.

import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { areasOf, childrenOf, describe, isTextField, kindOf, mask, PageError } from "./describe.sys.mjs";
import { checkText, editable } from "./type.sys.mjs";

const lazy = {};
ChromeUtils.defineESModuleGetters(lazy, {
  LoginManagerChild: "resource://gre/modules/LoginManagerChild.sys.mjs",
});

const SETTLE_TIME = 100;
const IN_FRAME = "If it is in a frame, pass one of its fields as element.";

export async function fillValue(target, value) {
  const field = editable(target);
  if (!isTextField(field) && field.type !== "number") {
    throw new PageError(`${describe(field)} can't be filled this way. Only text and number fields can.`);
  }
  checkText(field, value);
  const { state } = await fill({ state: [field, value] });
  return { state, kind: kindOf(field) };
}

export function fillLogin(root, { username, password }) {
  const { usernameField, passwordField } = findLoginForm(root);
  return fill({
    ...(usernameField && { username: [usernameField, username] }),
    ...(passwordField && { password: [passwordField, password] }),
  });
}

/** The first form that takes an existing login, as Firefox itself recognizes them. */
function findLoginForm(root) {
  const forms = lazy.LoginManagerChild.forWindow(root.documentGlobal).stateForDocument(root.ownerDocument);
  const inputs = controlsIn(root).filter((control) => control.localName === "input");
  const passwords = inputs.filter((input) => input.hasBeenTypePassword);
  for (const input of [...passwords, ...inputs]) {
    const [usernameField, newPassword, oldPassword] = forms.getUserNameAndPasswordFields(input);
    const passwordField = oldPassword ?? newPassword;
    if (passwordField?.getAutocompleteInfo()?.fieldName === "new-password") {
      continue;
    }
    const form = {
      usernameField: isUsable(usernameField) && usernameField,
      passwordField: isUsable(passwordField) && passwordField,
    };
    if (form.usernameField || form.passwordField) {
      return form;
    }
  }
  throw new PageError(`No login form was found. ${IN_FRAME}`);
}

/** Enters each [field, value], and says what became of it. */
async function fill(entries) {
  const all = Object.entries(entries);
  for (const [name, [field, value]] of all) {
    mask(field, name === "username" ? "" : value);
  }
  for (const [, [field, value]] of all) {
    field.setUserInput(value);
  }
  await settle();
  return Object.fromEntries(
    all.map(([name, [field, value]]) => {
      mask(field, name === "username" ? "" : field.value); // The page may have changed it.
      const isLeft = field.isConnected && field.value;
      return [name, !isLeft ? "not filled" : field.value === value ? "filled" : "changed by the page"];
    }),
  );
}

/** Throws if there is no card form, so that the card isn't unlocked for nothing. */
export const findCardFields = (root) => void findCardForm(root);

/** Uses Firefox's own card filling, which fits the values to the form. */
export async function fillCard(root, card) {
  const { form, fields } = findCardForm(root);
  const maskAll = () => {
    for (const { element } of form.fieldDetails) {
      mask(element, element.value);
    }
  };
  const ids = fields.map(({ elementId }) => elementId);
  form.setIdentifiedFieldDetails(fields);
  maskAll();
  form.fillFields(ids[0], ids, card);
  maskAll(); // Firefox also fills fields that the page puts in place of others.
  await settle();
  maskAll();
  const isFilled = ({ element }) =>
    element.isConnected && element.autofillState === "autofill" && Boolean(element.value);
  // A number can be split over several fields. It is filled if all of them are.
  return Object.fromEntries(
    form.fieldDetails
      .toSorted((a, b) => isFilled(b) - isFilled(a))
      .map((field) => [field.fieldName, isFilled(field) ? "filled" : "not filled"]),
  );
}

function findCardForm(root) {
  const autofill = root.documentGlobal.windowGlobalChild.getActor("FormAutofill");
  const seen = new Set();
  for (const control of controlsIn(root)) {
    if (seen.has(control)) {
      continue;
    }
    // Works on a copy, so that Firefox's own record of the form stays as it is.
    const known = autofill._fieldDetailsManager.getOrCreateFormHandler(control);
    const form = new known.constructor(known.form);
    form.updateFormByElement(control);
    for (const element of form.form.elements) {
      seen.add(element);
    }
    const fields = known.constructor
      .collectFormFieldDetails(form.form)
      .filter(({ fieldName, element }) => fieldName.startsWith("cc-") && isUsable(element));
    if (fields.length) {
      return { form, fields };
    }
  }
  throw new PageError(`No card form was found. ${IN_FRAME}`);
}

function controlsIn(node) {
  if (node.nodeType !== node.ELEMENT_NODE) {
    return [];
  }
  return /^(input|select)$/.test(node.localName) ? [node] : [...childrenOf(node)].flatMap(controlsIn);
}

const isUsable = (field) =>
  Boolean(field) && !field.matches(":disabled") && !field.readOnly && areasOf(field).length > 0;

const settle = () => new Promise((resolve) => setTimeout(resolve, SETTLE_TIME));
