// What an element is, what it's called and what state it's in.

/** An error whose message is meant for the agent. */
export class PageError extends Error {
  constructor(message, hasActed = false) {
    super(message);
    this.hasActed = hasActed;
  }
}

const NAME_LENGTH = 100;
const VALUE_LENGTH = 500;
const LINK_LENGTH = 200;

const ROLES = {
  a: "link",
  article: "article",
  aside: "complementary",
  button: "button",
  dialog: "dialog",
  fieldset: "group",
  footer: "footer",
  form: "form",
  header: "header",
  iframe: "frame",
  main: "main",
  nav: "navigation",
  summary: "button",
  table: "table",
  td: "cell",
  textarea: "textbox",
  th: "cell",
  tr: "row",
};
const INPUT_ROLES = {
  button: "button",
  checkbox: "checkbox",
  file: "file upload",
  image: "button",
  number: "spinbutton",
  radio: "radio",
  range: "slider",
  reset: "button",
  submit: "button",
};
const PLAIN_ROLES = new Set(["none", "presentation", "generic", "list", "listitem", "paragraph", "text"]);
const CLICKABLE_ROLES = new Set([
  "button",
  "checkbox",
  "combobox",
  "gridcell",
  "link",
  "menuitem",
  "menuitemcheckbox",
  "menuitemradio",
  "option",
  "radio",
  "searchbox",
  "slider",
  "spinbutton",
  "switch",
  "tab",
  "textbox",
  "treeitem",
]);
const CONTROLS = "a[href], area[href], button, input, select, summary, textarea";
const CLICK_EVENTS = new Set(["click", "mousedown", "mouseup", "pointerdown", "pointerup"]);

const SECRET_PURPOSE = /^(cc-.*|(current|new)-password)$/;
const SECRET_NAME =
  /passw|pwd|cv[cv]|\bcsc\b|\bcc-?(no\b|num|name|exp|cs)|card-?(no\b|num|holder|exp)|name-?on-?card|security-?code|verification-?value/;
const MIN_SECRET = 8; // An agent could guess shorter ones: typed into another field, the right guess would be hidden.

const filled = new WeakSet();
const secrets = new WeakMap(); // document -> what was filled in there

const plain = (value) =>
  String(value ?? "")
    .replace(/[\s-]/g, "")
    .toLowerCase();

/**
 * Hides the value of this field from now on. Pages also replace fields with
 * copies, so a secret stays hidden in every field of the document.
 */
export function mask(field, secret = "") {
  filled.add(field);
  const { ownerDocument } = field;
  if (plain(secret).length >= MIN_SECRET) {
    secrets.set(ownerDocument, (secrets.get(ownerDocument) ?? new Set()).add(plain(secret)));
  }
}

/** Whether a field may hold a secret, even if it shows its content now. */
export const isMasked = (field) =>
  filled.has(field) ||
  field.hasBeenTypePassword ||
  SECRET_PURPOSE.test(field.getAutocompleteInfo?.()?.fieldName) ||
  Boolean(secrets.get(field.ownerDocument)?.has(plain(field.value))) ||
  ((hasValue(field) || field.localName === "select") && [field.name, field.id].some(namesSecret));

const namesSecret = (name) =>
  SECRET_NAME.test(
    name
      .replace(/([a-z])([A-Z])/g, "$1-$2")
      .replace(/[^a-z0-9]+/gi, "-")
      .toLowerCase(),
  );

/** Whether an element shows another document, which has its own permission. */
export const isFrame = (element) => Boolean(element.browsingContext);

/** The element with the focus in a document or shadow root, also inside further shadow roots. */
export function focusedIn(root) {
  const element = root.activeElement;
  const shadow = element?.openOrClosedShadowRoot;
  return shadow?.activeElement && !shadow.isUAWidget() ? focusedIn(shadow) : element;
}

export const isControl = (element) => element.matches(CONTROLS);

export const isTextField = (element) =>
  element.localName === "textarea" || (element.localName === "input" && !INPUT_ROLES[element.type]);

/** Whether a field shows its value, as text or in some other way. */
export const hasValue = (element) =>
  isTextField(element) || (element.localName === "input" && /^(number|range)$/.test(element.type));

export const squeeze = (text) => text.replace(/\s+/g, " ").trim();

export const shorten = (text, length) => (text.length > length ? `${text.slice(0, length).toWellFormed()}…` : text);

/** Page text always goes in quotes, so that it can't pass for the outline itself. */
export const quote = (text, length = VALUE_LENGTH) => JSON.stringify(shorten(text, length));

export const styleOf = (element) => element.documentGlobal.getComputedStyle(element);

/** The elements and text inside an element, as they are shown. */
export function childrenOf(element) {
  if (element.localName === "slot" && element.assignedNodes().length) {
    return element.assignedNodes();
  }
  if (element.localName === "details" && !element.open) {
    return [...element.children].filter((child) => child.localName === "summary").slice(0, 1);
  }
  const shadow = element.openOrClosedShadowRoot;
  return shadow && !shadow.isUAWidget() ? shadow.childNodes : element.childNodes;
}

/** The areas an element covers, or its content if it has none of its own. */
export function areasOf(element) {
  const own = [...element.getClientRects()].filter(({ width, height }) => width >= 1 && height >= 1);
  return own.length || element.localName === "select" ? own : [...element.children].flatMap(areasOf);
}

export function roleOf(element) {
  const { localName: name } = element;
  const [explicit] = (element.getAttribute("role") ?? "").trim().split(/\s+/);
  if (/^[a-z]+$/.test(explicit)) {
    return PLAIN_ROLES.has(explicit) ? null : explicit;
  }
  if (name === "a" || name === "area") {
    return element.hasAttribute("href") ? "link" : null;
  }
  if (name === "input") {
    return INPUT_ROLES[element.type] ?? "textbox";
  }
  if (name === "select") {
    return element.multiple || element.size > 1 ? "listbox" : "combobox";
  }
  if (/^h[1-6]$/.test(name)) {
    return `heading ${name[1]}`;
  }
  if (name === "img" || name === "svg") {
    return nameOf(element) ? "image" : null;
  }
  if (name === "section") {
    return nameOf(element) ? "region" : null;
  }
  if (isEditingHost(element)) {
    return "textbox";
  }
  return Object.hasOwn(ROLES, name) ? ROLES[name] : null;
}

export const isEditingHost = (element) => element.isContentEditable && !element.parentElement?.isContentEditable;

/** Whether clicking this element probably does something. */
export function isClickable(element, style) {
  const { parentElement: parent } = element;
  return (
    isControl(element) ||
    CLICKABLE_ROLES.has(element.getAttribute("role")) ||
    element.tabIndex >= 0 ||
    (style.cursor === "pointer" && !(parent && styleOf(parent).cursor === "pointer")) ||
    (!/^(html|body)$/.test(element.localName) &&
      Services.els.getListenerInfoFor(element).some((listener) => CLICK_EVENTS.has(listener.type)))
  );
}

/** The name a label, an attribute or a caption gives to an element. Not its content. */
export function nameOf(element) {
  const root = element.getRootNode();
  const labels = (element.getAttribute("aria-labelledby") ?? "")
    .split(/\s+/)
    .map((id) => id && root.getElementById?.(id))
    .concat(...(element.labels ?? []))
    .filter(Boolean);
  const isButton = element.localName === "input" && INPUT_ROLES[element.type] === "button";
  const candidates = [
    element.getAttribute("aria-label"),
    labels.map((label) => label.textContent).join(" "),
    element.getAttribute("alt"),
    isButton && ((!isMasked(element) && element.value) || element.type),
    element.localName === "svg" && element.querySelector("title")?.textContent,
    element.localName === "fieldset" && element.querySelector("legend")?.textContent,
    element.getAttribute("title"),
    element.getAttribute("placeholder"),
  ];
  return candidates.map((text) => squeeze(text || "")).find(Boolean) ?? "";
}

/** A few words for messages, such as: button "Save". */
export function describe(element) {
  const name = nameOf(element) || (isTextField(element) ? "" : squeeze(element.innerText ?? element.textContent));
  const role = roleOf(element) ?? `<${element.localName}>`;
  return name ? `${role} ${quote(name, NAME_LENGTH)}` : role;
}

/** One line about an element, its state and what it's part of. */
export function summarize(element) {
  const line = [describe(element), ...detailsOf(element)].join(" ");
  let parent = element.flattenedTreeParentNode;
  while (parent && !(parent.nodeType === element.ELEMENT_NODE && roleOf(parent))) {
    parent = parent.flattenedTreeParentNode;
  }
  return parent ? `${line}, in ${describe(parent)}` : line;
}

/** For the log: what kind of element it is, without anything the page wrote. */
export const kindOf = (element) =>
  element.localName === "input" ? `input ${element.type}` : element.localName.replace(/-.*/s, "-custom");

/** The rest of an element's line in the outline: its value, address and states. */
export function detailsOf(element) {
  const details = [];
  if (isTextField(element)) {
    if (element.type !== "text" && element.localName === "input") {
      details.push(`type=${element.type}`);
    }
  }
  if (hasValue(element) && element.value) {
    details.push(isMasked(element) ? "value hidden" : `value=${quote(element.value)}`);
  }
  if (element.localName === "select" && element.value && isMasked(element)) {
    details.push("value hidden");
  }
  if (element.localName === "a" && element.hasAttribute("href")) {
    const { origin } = element.documentGlobal.location;
    const written = element.getAttribute("href"); // A link in a drawing has no href that is text.
    const address = URL.parse(written, element.baseURI)?.href ?? written;
    details.push(`to ${quote(address.startsWith(`${origin}/`) ? address.slice(origin.length) : address, LINK_LENGTH)}`);
  }
  if (/^(checkbox|radio)$/.test(element.type)) {
    details.push(element.indeterminate ? "partly checked" : element.checked ? "checked" : "not checked");
  }
  if (element.localName === "summary" && element.parentElement?.localName === "details") {
    details.push(element.parentElement.open ? "expanded" : "collapsed");
  }
  for (const [attribute, ifTrue, ifFalse] of ARIA_STATES) {
    const value = element.getAttribute(attribute);
    if (value === "mixed") {
      details.push(`partly ${ifTrue}`);
    } else if (value && value !== "false") {
      details.push(ifTrue);
    } else if (value && ifFalse) {
      details.push(ifFalse);
    }
  }
  for (const [selector, state] of STATES) {
    if (element.matches(selector)) {
      details.push(state);
    }
  }
  return details;
}

const ARIA_STATES = [
  ["aria-checked", "checked", "not checked"],
  ["aria-expanded", "expanded", "collapsed"],
  ["aria-selected", "selected"],
  ["aria-pressed", "pressed", "not pressed"],
  ["aria-current", "current"],
  ["aria-disabled", "disabled"],
  ["aria-invalid", "invalid"],
];
const STATES = [
  [":disabled", "disabled"],
  ["input:read-only:is([readonly]), textarea[readonly]", "read-only"],
  [":required", "required"],
  [":focus", "focused"],
];
