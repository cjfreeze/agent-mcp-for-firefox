import {
  childrenOf,
  detailsOf,
  isClickable,
  isMasked,
  nameOf,
  quote,
  roleOf,
  shorten,
  squeeze,
  styleOf,
} from "./describe.sys.mjs";

const MAX_LINES = 10_000;
const MAX_OPTIONS = 100;
const NAME_LENGTH = 200;

// Never shown, or shown in a way that isn't text.
export const SKIPPED = new Set([
  "audio",
  "canvas",
  "datalist",
  "defs",
  "desc",
  "head",
  "metadata",
  "noscript",
  "object",
  "script",
  "style",
  "template",
  "title",
  "video",
]);
const LEAVES = new Set(["iframe", "input", "select", "textarea"]);

/**
 * Lists the visible text, controls and structure of a page or of one element.
 *
 * lines have a depth and a text. Lines for elements also have the element's
 * index in elements, and those for frames the id of the browsing context.
 */
export function outline(root) {
  const lines = [];
  const elements = [];
  let text = "";
  let isCut = false;

  const endText = (depth) => {
    const content = squeeze(text);
    text = "";
    if (content) {
      lines.push({ depth, text: quote(content), isText: true });
    }
  };

  const visit = (node, depth) => {
    if (node.nodeType === node.TEXT_NODE) {
      if (styleOf(node.parentElement ?? node.getRootNode().host).visibility === "visible") {
        text += node.data;
      }
      return;
    }
    if (node.nodeType !== node.ELEMENT_NODE || SKIPPED.has(node.localName)) {
      return;
    }
    const style = styleOf(node);
    const control = node.localName === "label" ? hiddenControl(node) : null;
    if (style.display === "none") {
      return;
    }
    if (node.localName === "br") {
      text += " ";
      return;
    }
    const isBlock = !/^(inline|contents|ruby)/.test(style.display);
    if (isBlock) {
      endText(depth);
    }
    const isShown = style.visibility === "visible";
    const role = roleOf(control ?? node) ?? (isClickable(node, style) ? "clickable" : null);
    const hasLine = role && isShown;
    if (hasLine) {
      endText(depth);
    }
    if (lines.length >= MAX_LINES) {
      isCut = true;
      return;
    }

    const name = hasLine ? shorten(nameOf(control ?? node), NAME_LENGTH) : "";
    const line = { depth, element: elements.length };
    if (hasLine) {
      lines.push(line);
      elements.push(node);
      if (node.localName === "iframe") {
        line.frame = node.browsingContext?.id;
      }
    }
    const first = lines.length;
    const inside = hasLine ? depth + 1 : depth;
    if (node.localName === "select" && isShown) {
      lines.push(...optionsOf(node, inside));
    } else if (!LEAVES.has(node.localName) && style.contentVisibility !== "hidden") {
      for (const child of childrenOf(node)) {
        visit(child, inside);
      }
    }
    if (isBlock || hasLine) {
      endText(inside);
    }

    if (hasLine) {
      let content = name && quote(name, NAME_LENGTH);
      const onlyText = lines.length === first + 1 && lines[first].isText ? lines[first].text : null;
      if (onlyText && (!content || content === onlyText)) {
        content = onlyText;
        lines.pop();
      }
      line.text = [role, content, ...detailsOf(control ?? node)].filter(Boolean).join(" ");
    }
  };

  visit(root, 0);
  endText(0);
  return { lines, elements, isCut };
}

/** The checkbox or similar behind a label, if only the label is shown. */
function hiddenControl({ control }) {
  return control && !control.getClientRects().length ? control : null;
}

function optionsOf(select, depth) {
  const options = [...select.options];
  const isHidden = isMasked(select);
  const lines = options.slice(0, MAX_OPTIONS).map((option) => ({
    depth,
    text: [
      "option",
      quote(squeeze(option.label)),
      !isHidden && option.selected && "selected",
      option.disabled && "disabled",
    ]
      .filter(Boolean)
      .join(" "),
  }));
  if (options.length > MAX_OPTIONS) {
    const selected = [...select.selectedOptions].map((option) => quote(squeeze(option.label))).slice(0, MAX_OPTIONS);
    lines.push({
      depth,
      text: `(${options.length - MAX_OPTIONS} more options not shown. Selected: ${isHidden ? "(hidden)" : selected.join(", ") || "none"})`,
    });
  }
  return lines;
}
