import { PrivateBrowsingUtils } from "resource://gre/modules/PrivateBrowsingUtils.sys.mjs";
import { LABELS } from "./labels.sys.mjs";
import { accessTo } from "./permissions.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

/** Adds "Agent access" to the menu that opens on a tab. */
export function addTabMenu(document) {
  const window = document.defaultView;
  if (PrivateBrowsingUtils.isWindowPrivate(window)) {
    return;
  }
  const menu = document.createXULElement("menu");
  menu.id = "agent-access-menu";
  menu.setAttribute("label", "Agent access");
  const popup = document.createXULElement("menupopup");
  for (const [level, label] of Object.entries(LABELS.human_tabs)) {
    const item = document.createXULElement("menuitem");
    item.setAttribute("type", "radio");
    item.setAttribute("autocheck", "false");
    item.setAttribute("value", level);
    item.setAttribute("label", label);
    popup.append(item);
  }
  popup.addEventListener("popupshowing", () => {
    const now = chosenTabs(window).map(accessTo);
    for (const item of popup.children) {
      const level = item.getAttribute("value");
      item.toggleAttribute(
        "checked",
        now.every((access) => access.level === level),
      );
      item.disabled = !now.some((access) => access.choices.includes(level));
    }
  });
  popup.addEventListener("command", ({ target }) => tabs.share(chosenTabs(window), target.getAttribute("value")));
  menu.append(popup);
  document.getElementById("context_closeTab").before(menu, document.createXULElement("menuseparator"));
}

function chosenTabs({ gBrowser, TabContextMenu: { contextTab } }) {
  return contextTab.multiselected ? gBrowser.selectedTabs : [contextTab];
}
