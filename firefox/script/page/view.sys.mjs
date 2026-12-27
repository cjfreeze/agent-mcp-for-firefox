import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { areasOf, describe, PageError, styleOf } from "./describe.sys.mjs";

const PAINT_TIME = 100;

/** Scrolls by an amount, or until the element can be seen. */
export function scroll(element, { down, right }, window) {
  if (element && !areasOf(element).length) {
    throw new PageError(`${describe(element)} is hidden.`);
  }
  const page = window.document.scrollingElement ?? window.document.documentElement;
  const isAmount = down !== undefined || right !== undefined;
  const area = scrollingAreaOf(element, down, right) ?? page;
  if (isAmount) {
    area.scrollBy({ top: down ?? 0, left: right ?? 0, behavior: "instant" });
  } else {
    element.scrollIntoView({ block: "center", inline: "nearest", behavior: "instant" });
  }
  return {
    scrolled: area === page ? "the page" : describe(area),
    down: Math.round(area.scrollTop),
    downMax: area.scrollTopMax,
    right: Math.round(area.scrollLeft),
    rightMax: area.scrollLeftMax,
  };
}

/** The closest part of the page around an element that can scroll in the wanted direction. */
function scrollingAreaOf(element, down, right) {
  const isAny = !down && !right;
  for (let node = element; node; node = node.flattenedTreeParentNode) {
    if (
      node.nodeType === node.ELEMENT_NODE &&
      node !== node.ownerDocument.scrollingElement &&
      (((isAny || down) && node.scrollTopMax) || ((isAny || right) && node.scrollLeftMax)) &&
      /auto|scroll/.test(styleOf(node).overflow)
    ) {
      return node;
    }
  }
  return null;
}

export const isShown = (element) => areasOf(element).length > 0 && styleOf(element).visibility === "visible";

/**
 * Where an element is in the Firefox window, in device pixels, or null if it
 * can't be seen. It uses the latest layout, so that it takes no time.
 */
export function place(element) {
  const { windowUtils, innerWidth, innerHeight, document } = element.documentGlobal;
  if (element === document.body || element === document.documentElement) {
    return null;
  }
  for (const candidate of [element, ...(element.labels ?? [])]) {
    const box = windowUtils.getBoundsWithoutFlushing(candidate);
    const left = Math.max(box.left, 0);
    const top = Math.max(box.top, 0);
    const right = Math.min(box.right, innerWidth);
    const bottom = Math.min(box.bottom, innerHeight);
    if (left < right && top < bottom) {
      const { x, y, width, height } = windowUtils.toTopLevelWidgetRect(left, top, right - left, bottom - top);
      return { x, y, width, height };
    }
  }
  return null;
}

/**
 * The part of the page to draw, and the frames that lie on it, all relative to
 * the top left corner of the page.
 */
export function measure(window, element) {
  const { innerWidth, innerHeight, scrollX, scrollY, DOMRect } = window;
  const whole = element ? around(element, DOMRect) : new DOMRect(0, 0, innerWidth, innerHeight);
  const shown = element ? clip(element, whole, DOMRect) : whole;
  if (shown.width < 1 || shown.height < 1) {
    throw new PageError(
      whole.width < 1 || whole.height < 1
        ? `${describe(element)} is hidden.`
        : `${describe(element)} is scrolled out of the area it's in. Use scroll first.`,
    );
  }
  const place = ({ x, y, width, height }) => ({ x: x + scrollX, y: y + scrollY, width, height });
  return {
    area: place(shown),
    isClipped: shown.width < whole.width - 1 || shown.height < whole.height - 1,
    frames: window.browsingContext.children
      .map(({ id, embedderElement }) => ({ id, embedderElement, box: embedderElement.getBoundingClientRect() }))
      .filter(({ embedderElement, box }) => embedderElement.checkVisibility(VISIBLE) && overlaps(box, shown))
      .map(({ id, box }) => ({ id, ...place(box) })),
  };
}

/** Waits until the window has just been painted, so that there is some time until it is painted again. */
export function painted(window) {
  return new Promise((resolve) => {
    setTimeout(resolve, window.document.hidden ? 0 : PAINT_TIME);
    window.requestAnimationFrame(() => setTimeout(resolve));
  });
}

// Only Firefox's own style sheets can use this mark, so the page doesn't notice it.
const MARK = ":-moz-autofill-preview";
const STILL = `data:text/css,${MARK}{transition:none!important}`;
const HIDDEN = `data:text/css,${MARK}{opacity:0!important}`;
let marked = [];

/** Stops drawing these frames, until showFrames is called. What is in them doesn't notice. */
export function hideFrames({ browsingContext, windowUtils }, ids) {
  marked = browsingContext.children.filter(({ id }) => ids.includes(id)).map(({ embedderElement }) => embedderElement);
  for (const element of marked) {
    InspectorUtils.addPseudoClassLock(element, MARK);
  }
  for (const sheet of [STILL, HIDDEN]) {
    windowUtils.loadSheetUsingURIString(sheet, windowUtils.AGENT_SHEET);
  }
}

export function showFrames(window) {
  const { windowUtils } = window;
  windowUtils.removeSheetUsingURIString(HIDDEN, windowUtils.AGENT_SHEET);
  for (const element of marked) {
    window.getComputedStyle(element).opacity; // Applied before a transition of the page can start again.
    InspectorUtils.removePseudoClassLock(element, MARK);
  }
  windowUtils.removeSheetUsingURIString(STILL, windowUtils.AGENT_SHEET);
  marked = [];
}

const VISIBLE = { visibilityProperty: true };
const overlaps = (a, b) => a.left < b.right && b.left < a.right && a.top < b.bottom && b.top < a.bottom;

function around(element, DOMRect) {
  const areas = areasOf(element);
  const left = Math.min(...areas.map((area) => area.left));
  const top = Math.min(...areas.map((area) => area.top));
  const right = Math.max(...areas.map((area) => area.right));
  const bottom = Math.max(...areas.map((area) => area.bottom));
  return areas.length ? new DOMRect(left, top, right - left, bottom - top) : new DOMRect();
}

/** The part of an area that scrolling containers around the element leave visible. */
function clip(element, area, DOMRect) {
  const { body, scrollingElement } = element.ownerDocument;
  let { left, top, right, bottom } = area;
  for (let node = element; node && styleOf(node).position !== "fixed"; node = parentOf(node)) {
    const parent = parentOf(node);
    if (parent && parent !== body && parent !== scrollingElement && styleOf(parent).overflow !== "visible") {
      const outer = parent.getBoundingClientRect();
      left = Math.max(left, outer.left);
      top = Math.max(top, outer.top);
      right = Math.min(right, outer.right);
      bottom = Math.min(bottom, outer.bottom);
    }
  }
  return new DOMRect(left, top, Math.max(right - left, 0), Math.max(bottom - top, 0));
}

function parentOf(element) {
  const parent = element.flattenedTreeParentNode;
  return parent?.nodeType === element.ELEMENT_NODE ? parent : null;
}
