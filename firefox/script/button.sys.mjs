import { CustomizableUI } from "moz-src:///browser/components/customizableui/CustomizableUI.sys.mjs";
import { content, DISPLAY_NAME } from "./app.sys.mjs";
import { config } from "./config.sys.mjs";
import { link } from "./link.sys.mjs";
import { createPanel, updatePanel } from "./panel.sys.mjs";
import { addPageMenu } from "./pointing.sys.mjs";
import { addTabMenu } from "./tab-menu.sys.mjs";
import { browserWindows } from "./tabs.sys.mjs";

const BUTTON = "agent-access-button";
const PANEL = "agent-access-panel";

export const button = {
  start() {
    CustomizableUI.createWidget({
      id: BUTTON,
      viewId: PANEL,
      type: "button-and-view",
      label: DISPLAY_NAME,
      defaultArea: CustomizableUI.AREA_NAVBAR,
      removable: false,
      overflows: false,
      onBeforeCreated: prepareWindow,
      onCreated: updateButton,
      // The main part turns access off at once, and the arrow opens the panel.
      // When access is off, both open it.
      onBeforeCommand: () => (config.enabled ? null : "view"),
      onCommand: () => config.turnOff(),
      onViewShowing: ({ target }) => updatePanel(target),
    });
    config.onChange(update);
    link.onChange(update);
  },
};

function prepareWindow(document) {
  const window = document.defaultView;
  window.windowUtils.loadSheetUsingURIString(content("browser.css"), window.windowUtils.AUTHOR_SHEET);
  document.getElementById("appMenu-viewCache").append(createPanel(document, PANEL));
  addTabMenu(document);
  addPageMenu(document);
}

function update() {
  for (const window of browserWindows()) {
    const { node } = CustomizableUI.getWidget(BUTTON).forWindow(window);
    if (node) {
      updateButton(node);
    }
    const panel = window.document.getElementById(PANEL);
    if (panel?.hasAttribute("visible")) {
      updatePanel(panel);
    }
  }
}

function updateButton(node) {
  const hint = config.enabled ? "Agent access is on. Click to turn it off." : "Agent access is off.";
  node.toggleAttribute("on", config.enabled);
  node.setAttribute("tooltiptext", hint);
  node.firstChild.setAttribute("tooltiptext", hint);
}
