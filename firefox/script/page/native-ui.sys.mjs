// Keeps menus, lists, dialogs and new windows of Firefox's own from opening
// while the agent acts. They would appear in front of the user, and the agent
// couldn't use them.

const registrar = Components.manager.QueryInterface(Ci.nsIComponentRegistrar);
// Firefox opens these for an event...
const OPENERS = {
  mozshowdropdown: "list",
  "mozshowdropdown-sourcetouch": "list",
  MozOpenColorPicker: "picker",
  MozOpenDateTimePicker: "picker",
  MozOpenEyeDropper: "picker",
};
// ...and these through a component.
const COMPONENTS = [
  { contract: "@mozilla.org/filepicker;1", create: createFilePicker },
  { contract: "@mozilla.org/colorpicker;1", create: createColorPicker },
];
const FILE_PICKER_OPENING = "file-input-picker-opening";

const running = []; // More than one only while a page shows a dialog.

/**
 * Runs an action that sends input to a page. Returns what Firefox would
 * have done: { list }, { picker }, { scroll } or { file }, where file is the
 * field that asked for one. If a field in this document asks for a file and
 * there is one to give it, given is a promise that ends once the field has it.
 */
export function keepClosed(window, action, file) {
  const wanted = {};
  const current = { wanted };
  const onOpener = (event) => {
    wanted[OPENERS[event.type]] = true;
    event.stopPropagation();
  };
  const onKeyPress = (event) => {
    if (startsQuickFind(event)) {
      event.stopPropagation();
    } else if (!window.browsingContext.isActive && startsScrolling(event)) {
      wanted.scroll = true;
      event.preventDefault(); // Firefox would scroll only once the user opens the tab.
    }
  };
  const onFilePicker = (input) => {
    if (running.at(-1) !== current) {
      return;
    }
    wanted.file = input;
    if (file && !wanted.given && input.documentGlobal === window && !input.webkitdirectory) {
      wanted.given = current.picker.give(file, window);
    }
  };
  const listeners = [
    ...Object.keys(OPENERS).map((type) => [window.windowRoot, type, onOpener, { capture: true }]),
    [window.windowRoot, "click", preventNewWindow, { capture: true, mozSystemGroup: true }],
    [window.windowRoot, "contextmenu", preventDefault, { capture: true, mozSystemGroup: true }],
    [window, "keypress", onKeyPress, { mozSystemGroup: true }],
  ];

  for (const [target, ...listener] of listeners) {
    target.addEventListener(...listener);
  }
  Services.obs.addObserver(onFilePicker, FILE_PICKER_OPENING);
  if (running.push(current) === 1) {
    COMPONENTS.forEach(replace);
  }
  try {
    action();
  } finally {
    running.splice(running.indexOf(current), 1);
    if (!running.length) {
      COMPONENTS.forEach(restore);
    }
    Services.obs.removeObserver(onFilePicker, FILE_PICKER_OPENING);
    for (const [target, ...listener] of listeners) {
      target.removeEventListener(...listener);
    }
  }
  return wanted;
}

const preventDefault = (event) => event.preventDefault();

/** Firefox can search for any character that the page doesn't use. */
const startsQuickFind = (event) => event.charCode > 32 && !event.ctrlKey && !event.altKey && !event.metaKey;

const startsScrolling = ({ defaultPrevented, key, target }) =>
  !defaultPrevented &&
  /^( |Home|End|Page.+|Arrow.+)$/.test(key) &&
  !target.isContentEditable &&
  target.ownerDocument.designMode !== "on" &&
  !target.closest("button, input, select, textarea");

function preventNewWindow(event) {
  const isLink = event.composedPath().some((node) => node.localName === "a" || node.localName === "area");
  if (isLink && (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey)) {
    event.preventDefault();
  }
}

/** Puts a picker of ours in place of Firefox's own. */
function replace(component) {
  component.original ??= registrar.contractIDToCID(component.contract);
  component.id ??= Services.uuid.generateUUID();
  component.factory = {
    QueryInterface: ChromeUtils.generateQI(["nsIFactory"]),
    createInstance: (iid) => component.create(running.at(-1)).QueryInterface(iid),
  };
  registrar.registerFactory(component.id, "", component.contract, component.factory);
}

/** Gives a picker's answer. The field isn't ready for it before open has returned. */
const answer = (callback, value) =>
  new Promise((resolve) => {
    Services.tm.dispatchToMainThread(() => {
      callback.done(value);
      resolve();
    });
  });

function createColorPicker({ wanted }) {
  return {
    QueryInterface: ChromeUtils.generateQI(["nsIColorPicker"]),
    init() {},
    open(callback) {
      wanted.picker = true;
      answer(callback, "");
    },
  };
}

function createFilePicker(current) {
  const { returnCancel, returnOK } = Ci.nsIFilePicker;
  const isDone = Promise.withResolvers();
  return {
    QueryInterface: ChromeUtils.generateQI(["nsIFilePicker"]),
    init() {
      current.picker = this;
    },
    give(file, window) {
      const { name, type, lastModified } = file;
      this.domFileOrDirectory = new window.File([file], name, { type, lastModified });
      return isDone.promise;
    },
    /** Firefox may first look up the last folder, so this can come after the click. */
    open(callback) {
      isDone.resolve(answer(callback, this.domFileOrDirectory ? returnOK : returnCancel));
    },
    get domFileOrDirectoryEnumerator() {
      const files = [this.domFileOrDirectory];
      return {
        QueryInterface: ChromeUtils.generateQI(["nsISimpleEnumerator"]),
        hasMoreElements: () => files.length > 0,
        getNext: () => files.pop(),
      };
    },
  };
}

function restore(component) {
  registrar.unregisterFactory(component.id, component.factory);
  registrar.registerFactory(component.original, "", component.contract, null);
}
