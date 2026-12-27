import { childrenOf, hasValue, isMasked, squeeze, styleOf } from "./describe.sys.mjs";
import { SKIPPED } from "./outline.sys.mjs";

/**
 * Reads the visible text of a page or of one element. Returns parts in order:
 * strings, and { frame } where a frame's text belongs.
 */
export function readText(root) {
  const parts = [];
  let text = "";
  let isLineOver = false; // The next text starts a new line.
  let hasLooseSpace = false; // The last space only counts if text follows on the same line.

  const add = (content, isLoose = false) => {
    if (content) {
      text += (isLineOver ? "\n" : "") + content;
      isLineOver = false;
      hasLooseSpace = isLoose;
    }
  };
  const addCollapsed = (content) => {
    const collapsed = content.replace(/[ \t\r\n\f]+/g, " ");
    const isAfterSpace = isLineOver || /(^|\s)$/.test(text);
    add(isAfterSpace ? collapsed.replace(/^ /, "") : collapsed, collapsed.endsWith(" "));
  };
  const dropLooseSpace = () => {
    text = hasLooseSpace ? text.slice(0, -1) : text;
    hasLooseSpace = false;
  };
  const endBlock = () => {
    dropLooseSpace();
    isLineOver ||= text !== "" || parts.length > 0;
  };
  const addLineBreak = () => {
    dropLooseSpace();
    text += isLineOver ? "\n" : "";
    isLineOver = true;
  };

  const visit = (node) => {
    if (node.nodeType === node.TEXT_NODE) {
      const style = styleOf(node.parentElement ?? node.getRootNode().host);
      if (style.visibility !== "visible") {
        return;
      }
      if (style.whiteSpaceCollapse === "collapse") {
        addCollapsed(node.data);
      } else if (style.whiteSpaceCollapse === "preserve-breaks") {
        for (const [index, line] of node.data.split("\n").entries()) {
          if (index > 0) {
            addLineBreak();
          }
          addCollapsed(line);
        }
      } else {
        add(node.data.replace(/\n$/, ""));
        if (node.data.endsWith("\n")) {
          addLineBreak();
        }
      }
      return;
    }
    if (node.nodeType !== node.ELEMENT_NODE || SKIPPED.has(node.localName)) {
      return;
    }
    const style = styleOf(node);
    if (style.display === "none") {
      return;
    }
    const isShown = style.visibility === "visible";
    if (node.localName === "br") {
      addLineBreak();
    } else if (node.localName === "iframe") {
      if (isShown && node.browsingContext) {
        endBlock();
        parts.push(isLineOver ? `${text}\n` : text, { frame: node.browsingContext.id });
        text = "";
        isLineOver = true;
      }
    } else if (hasValue(node) || node.localName === "select") {
      if (isShown) {
        add(contentOf(node));
      }
    } else if (node.localName !== "input" && style.contentVisibility !== "hidden") {
      const isBlock = !/^(inline|contents|ruby|table-cell)/.test(style.display);
      if (isBlock) {
        endBlock();
      } else if (style.display === "table-cell" && node.previousElementSibling) {
        dropLooseSpace();
        add("\t");
      }
      for (const child of childrenOf(node)) {
        visit(child);
      }
      if (isBlock) {
        endBlock();
      }
    }
  };

  visit(root);
  return { parts: [...parts, text] };
}

function contentOf(field) {
  if (isMasked(field) && field.value) {
    return "(hidden)";
  }
  if (field.localName === "select") {
    return [...field.selectedOptions].map((option) => squeeze(option.label)).join(", ");
  }
  return field.value;
}
