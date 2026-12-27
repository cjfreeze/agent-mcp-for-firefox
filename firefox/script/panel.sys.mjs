import { content, DISPLAY_NAME } from "./app.sys.mjs";
import { config } from "./config.sys.mjs";
import { LABELS } from "./labels.sys.mjs";
import { link } from "./link.sys.mjs";
import { accessTo, siteOf } from "./permissions.sys.mjs";
import { hostOf } from "./settings-file.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const parts = new WeakMap(); // panel -> its controls

export function createPanel(document, id) {
  const panel = document.createXULElement("panelview");
  panel.id = id;
  panel.className = "cui-widget-panelview PanelUI-subView";

  const body = document.createXULElement("vbox");
  body.className = "panel-subview-body";
  const toggle = document.createElement("moz-toggle");
  toggle.label = "Agent access";
  toggle.addEventListener("toggle", () => save(panel, toggle.pressed ? config.turnOn() : config.turnOff()));
  const status = document.createElement("p");
  const warning = document.createElement("p");
  const error = document.createElement("p");
  error.setAttribute("role", "alert");

  const site = createMenu(document, LABELS.access, (value) => save(panel, config.set(site.host, "access", value)));
  const thisTab = createMenu(document, LABELS.human_tabs, (value) =>
    tabs.share([document.defaultView.gBrowser.selectedTab], value),
  );
  thisTab.label.value = "This tab";
  const humanTabs = createMenu(document, LABELS.human_tabs, (value) =>
    save(panel, config.set(null, "human_tabs", value)),
  );
  humanTabs.label.value = "All your tabs";
  const note = document.createElement("p");
  body.append(toggle, status, warning, error, site.row, thisTab.row, humanTabs.row, note);

  const settings = document.createXULElement("toolbarbutton");
  settings.className = "subviewbutton panel-subview-footer-button";
  settings.setAttribute("label", "Settings");
  settings.setAttribute("closemenu", "auto");
  settings.addEventListener("command", () => {
    const window = document.defaultView;
    window.switchToTabHavingURI(content("settings.html"), true);
  });
  panel.append(body, document.createXULElement("toolbarseparator"), settings);
  parts.set(panel, { toggle, status, warning, error, site, thisTab, humanTabs, note });
  return panel;
}

function createMenu(document, labels, choose) {
  const row = document.createXULElement("hbox");
  row.className = "setting";
  const label = document.createXULElement("label");
  const menu = document.createXULElement("menulist");
  const popup = document.createXULElement("menupopup");
  for (const [value, text] of Object.entries(labels)) {
    const item = document.createXULElement("menuitem");
    item.setAttribute("value", value);
    item.setAttribute("label", text);
    popup.append(item);
  }
  menu.append(popup);
  menu.addEventListener("command", () => choose(menu.value));
  row.append(label, menu);
  return { row, label, menu };
}

export function updatePanel(panel) {
  const { toggle, status, warning, error, site, thisTab, humanTabs, note } = parts.get(panel);
  const { endpoint } = link;
  toggle.pressed = config.enabled;
  setText(
    status,
    endpoint?.listening
      ? `Address for agents: http://${endpoint.listening}/mcp`
      : `The ${DISPLAY_NAME} service isn't running.`,
  );
  setText(warning, endpoint?.warning);
  setText(error, config.describe(config.error ?? endpoint?.error));

  const { gBrowser } = panel.documentGlobal;
  const page = gBrowser.selectedBrowser.browsingContext.currentWindowGlobal;
  const uri = page && !tabs.isPrivate(gBrowser.selectedTab) && siteOf(page);
  const isFull = config.general.full_access === "on";
  const notes = isFull
    ? ["Full access is on, so agents may use every site and tab. You can change that in the settings."]
    : [];
  site.row.hidden = !uri;
  if (uri) {
    const host = hostOf(uri);
    const { access } = config.forHost(host);
    // "Never" always wins, so a choice here couldn't change it.
    const isWider = access === "never" && config.sites.get(host)?.access !== "never";
    site.host = host;
    site.label.value = host;
    site.menu.value = access;
    site.menu.disabled = isWider;
    if (isWider) {
      notes.push(`Another rule never allows ${host}. You can change that in the settings.`);
    }
  }
  const { level, choices } = accessTo(gBrowser.selectedTab);
  thisTab.row.hidden = tabs.isPrivate(gBrowser.selectedTab);
  thisTab.menu.value = level;
  for (const item of thisTab.menu.menupopup.children) {
    item.disabled = !choices.includes(item.value);
  }
  if (tabs.isAgents(gBrowser.selectedTab)) {
    notes.push("An agent opened this tab. It becomes yours if you choose less than Full for it.");
  }
  humanTabs.menu.value = isFull ? "full" : config.general.human_tabs;
  humanTabs.menu.disabled = isFull;
  setText(note, notes.join(" "));
}

function setText(element, text) {
  element.textContent = text ?? "";
  element.hidden = !text;
}

async function save(panel, saving) {
  try {
    await saving;
  } catch (problem) {
    updatePanel(panel);
    setText(parts.get(panel).error, config.describe(`The change was not saved: ${problem.message}`));
  }
}
