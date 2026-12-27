import { areasOf, describe, isControl, isFrame, kindOf, PageError, styleOf } from "./describe.sys.mjs";
import { keepClosed } from "./native-ui.sys.mjs";

const BUTTONS = { left: 0, right: 2 };
const MODIFIERS = { alt: "MODIFIER_ALT", ctrl: "MODIFIER_CONTROL", meta: "MODIFIER_META", shift: "MODIFIER_SHIFT" };
// Where to try inside each area of an element, starting with its center.
const SPOTS = [0.5, 0.25, 0.75, 0.05, 0.95].flatMap((x) => [0.5, 0.2, 0.8].map((y) => [x, y]));

/**
 * Finds a point where a click reaches the element. Returns { x, y }, or
 * { blocked } with the reason.
 */
export function aim(element, mayScroll) {
  if (element.matches(":disabled")) {
    throw new PageError(`${describe(element)} is disabled.`);
  }
  if (isFrame(element)) {
    throw new PageError("This is a frame. Take a snapshot, and click an element inside it.");
  }
  const candidates = [element, ...(element.labels ?? [])].filter((candidate) => areasOf(candidate).length);
  if (!candidates.length) {
    throw new PageError(`${describe(element)} is hidden.`);
  }
  if (mayScroll) {
    candidates[0].scrollIntoView({ block: "center", inline: "center", behavior: "instant" });
  }
  const { innerWidth, innerHeight } = element.documentGlobal;
  let cover = null;
  for (const candidate of candidates) {
    for (const area of areasOf(candidate)) {
      const left = Math.max(area.left, 0);
      const top = Math.max(area.top, 0);
      const width = Math.min(area.right, innerWidth) - left;
      const height = Math.min(area.bottom, innerHeight) - top;
      if (width <= 0 || height <= 0) {
        continue;
      }
      for (const [x, y] of SPOTS) {
        const point = { x: left + width * x, y: top + height * y };
        const other = inTheWay(element, candidate, point);
        if (!other) {
          return point;
        }
        cover ??= other;
      }
    }
  }
  return { blocked: cover ? `it is covered by ${describe(cover)}` : "it can't be scrolled into view" };
}

/** What a click at this point would reach instead of the element, or null. */
function inTheWay(element, candidate, { x, y }) {
  const top = topmostAt(element.ownerDocument, x, y);
  for (let node = top; node; node = node.flattenedTreeParentNode) {
    if (isFrame(node)) {
      return node; // The document inside would take the click.
    }
    if (node === element || node === candidate) {
      return null;
    }
    if (node.nodeType === node.ELEMENT_NODE && isControl(node)) {
      return node; // Another control inside the element would take the click.
    }
  }
  return top ?? element.ownerDocument.documentElement;
}

function topmostAt(document, x, y) {
  let top = document.elementFromPoint(x, y);
  for (;;) {
    const shadow = top?.openOrClosedShadowRoot;
    const inner = shadow && !shadow.isUAWidget() ? shadow.elementFromPoint(x, y) : null;
    if (!inner || inner === top) {
      return top;
    }
    top = inner;
  }
}

/** Turns a point in a frame into a point in the page around it, if it can be seen there. */
export function locate(window, { frame, x, y }) {
  const element = BrowsingContext.get(frame)?.embedderElement;
  if (element?.documentGlobal !== window) {
    throw new PageError("The page changed. Take a new snapshot.");
  }
  const area = element.getBoundingClientRect();
  const { paddingLeft, paddingTop } = styleOf(element);
  const point = {
    x: area.x + (element.clientLeft + parseFloat(paddingLeft) + x) * (area.width / element.offsetWidth),
    y: area.y + (element.clientTop + parseFloat(paddingTop) + y) * (area.height / element.offsetHeight),
  };
  if (point.x < 0 || point.y < 0 || point.x >= window.innerWidth || point.y >= window.innerHeight) {
    return { blocked: "its frame can't be scrolled into view" };
  }
  const top = topmostAt(window.document, point.x, point.y);
  if (top !== element) {
    return { blocked: `its frame is covered by ${top ? describe(top) : "something"}` };
  }
  return point;
}

function sendMouse(window, type, { x, y }, options) {
  window.synthesizeMouseEvent(type, x, y, options, { isDOMEventSynthesized: false, toWindow: true });
}

/**
 * Moves the mouse to a point found by aim. Returns whether the page noticed:
 * Firefox drops all mouse events for a moment after a page first shows.
 */
export function hover({ documentGlobal: window }, point) {
  let hasArrived = false;
  const note = (event) => {
    hasArrived ||= event.isTrusted;
  };
  window.windowRoot.addEventListener("mousemove", note, true);
  try {
    sendMouse(window, "mousemove", point, {});
  } finally {
    window.windowRoot.removeEventListener("mousemove", note, true);
  }
  return hasArrived;
}

/** Clicks once, where the mouse already is. If the page then asks for a file, it gets this one. */
export async function click(element, { x, y, button = "left", modifiers = [], file }) {
  const window = element.documentGlobal;
  const candidates = [element, ...(element.labels ?? [])];
  const others = candidates.map((candidate) => inTheWay(element, candidate, { x, y }));
  if (others.every(Boolean)) {
    throw new PageError(`Nothing was clicked: ${describe(others[0])} moved in front of the element.`);
  }
  const flags = modifiers.reduce((sum, name) => sum | window.windowUtils[MODIFIERS[name]], 0);
  const send = (type) =>
    sendMouse(window, type, { x, y }, { button: BUTTONS[button], clickCount: 1, modifiers: flags });

  const received = {};
  const act = () => {
    const note = (event) => {
      if (event.isTrusted) {
        received[event.type] ??= event.composedTarget;
      }
    };
    const types = ["mousedown", "click", "contextmenu"];
    for (const type of types) {
      window.windowRoot.addEventListener(type, note, true);
    }
    try {
      send("mousedown");
      send("mouseup");
      if (button === "right") {
        send("contextmenu");
      }
    } finally {
      for (const type of types) {
        window.windowRoot.removeEventListener(type, note, true);
      }
    }
  };
  const { given, ...wanted } = keepClosed(window, act, file);
  await given;
  const target = received[button === "right" ? "contextmenu" : "click"];
  return {
    kind: kindOf(element),
    receivedBy: target && describe(target),
    pressedOn: received.mousedown && describe(received.mousedown),
    wanted: Object.keys(wanted)[0],
    isGiven: Boolean(given),
  };
}
