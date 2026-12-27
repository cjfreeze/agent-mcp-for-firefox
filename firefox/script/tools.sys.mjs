import { handleDialog } from "./tools/dialog.sys.mjs";
import { fillCard, fillLogin, listCards, listLogins } from "./tools/fill.sys.mjs";
import { chooseOption, click, pressKey, typeText, uploadFile } from "./tools/input.sys.mjs";
import { navigate, openTab } from "./tools/navigate.sys.mjs";
import { readResponses, recordResponses } from "./tools/network.sys.mjs";
import { pointedElement } from "./tools/pointing.sys.mjs";
import { readText, snapshot } from "./tools/read.sys.mjs";
import { runScript } from "./tools/script.sys.mjs";
import { closeTab, listTabs } from "./tools/tabs.sys.mjs";
import { screenshot, scroll, waitFor } from "./tools/view.sys.mjs";

/** name -> { run(call, args), time? }. Descriptions and inputs are in tools.json. */
export const tools = {
  list_tabs: listTabs,
  open_tab: openTab,
  close_tab: closeTab,
  navigate,
  snapshot,
  read_text: readText,
  screenshot,
  wait_for: waitFor,
  pointed_element: pointedElement,
  click,
  type_text: typeText,
  press_key: pressKey,
  choose_option: chooseOption,
  scroll,
  upload_file: uploadFile,
  run_script: runScript,
  record_responses: recordResponses,
  read_responses: readResponses,
  list_logins: listLogins,
  fill_login: fillLogin,
  list_cards: listCards,
  fill_card: fillCard,
  handle_dialog: handleDialog,
};
