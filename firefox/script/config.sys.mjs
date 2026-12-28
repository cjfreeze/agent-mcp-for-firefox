import { setInterval, setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { NAME, paths } from "./app.sys.mjs";
import { addSite, changeSetting, removeSite, Settings } from "./settings-file.sys.mjs";

const CHECK_INTERVAL = 1000;
const REPLACE_ATTEMPTS = 20;
const REPLACE_INTERVAL = 50;

// Says that access is off until the config file says so too, so that turning it
// off lasts even if the file can't be changed.
const OFF_PREF = `${NAME}.off`;

let text = null;
let settings = new Settings("");
let error = "not read yet";
let switches = 0;
let settled = 0; // the last switch to off that was saved or couldn't be
let isPrefSaved = true;
let reading = Promise.resolve();
let writing = Promise.resolve();
const listeners = new Set();
const tabAccess = new WeakMap(); // tab key -> the level the user chose for that tab, never saved

export const config = {
  /** Why everything is refused right now, or null. */
  get error() {
    return error;
  },
  get enabled() {
    return !error && this.general.enabled === "on";
  },
  /** What to tell the user: that access is off but not saved, if so, and then the other problem, if any. */
  describe: (problem) => [offProblem(), problem].filter(Boolean).join(" "),
  get general() {
    return isForcedOff() ? { ...settings.general, enabled: "off" } : settings.general;
  },
  get sites() {
    return settings.sites;
  },
  forHost: (host) => settings.forHost(host),
  ruleFor: (host) => settings.ruleFor(host),
  forTab: (key) => tabAccess.get(key),
  setForTabs(keys, level) {
    for (const key of keys) {
      tabAccess.set(key, level);
    }
    notify();
  },
  isOnSomewhere: (key) => settings.isOnSomewhere(key),

  /** Returns a function that stops listening. */
  onChange(listener) {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },

  async start() {
    await this.reload();
    setInterval(() => this.reload(), CHECK_INTERVAL);
  },

  /** Reads the file again. Reads never overlap, so an older one can't win. */
  reload() {
    reading = reading.then(readFile);
    return reading;
  },

  /** host is null for a general setting. A null value removes a site's setting. */
  set: (host, key, value) => edit((old) => changeSetting(old, host, key, value)),
  addSite: (host) => edit((old) => addSite(old, host)),
  removeSite: (host) => edit((old) => removeSite(old, host)),

  /** Takes effect at once. If it then can't be saved, describe says so. */
  async turnOff() {
    const latest = ++switches;
    Services.prefs.setBoolPref(OFF_PREF, true);
    notify();
    savePrefs();
    let isSaved = true;
    try {
      await this.set(null, "enabled", "off");
      if (latest === switches) {
        Services.prefs.clearUserPref(OFF_PREF);
      }
    } catch (problem) {
      console.error(problem);
      isSaved = await isOffSaved();
    }
    if (latest === switches) {
      isPrefSaved = isSaved;
      settled = latest;
      notify();
    }
  },
  async turnOn() {
    switches++;
    Services.prefs.clearUserPref(OFF_PREF);
    savePrefs(); // An earlier switch to off may still be in the file.
    try {
      await this.set(null, "enabled", "on");
    } finally {
      notify(); // The file may have said on all along.
    }
  },
};

const isForcedOff = () => Services.prefs.getBoolPref(OFF_PREF, false);

const prefsFile = () => Services.dirsvc.get("PrefF", Ci.nsIFile);

function savePrefs() {
  try {
    Services.prefs.savePrefFile(prefsFile()); // Without the file, it would return before anything is written.
  } catch (problem) {
    console.error(problem);
  }
}

/** Firefox doesn't report that it couldn't write its preferences, so this looks at the file. */
async function isOffSaved() {
  try {
    const lines = (await IOUtils.readUTF8(prefsFile().path)).split(/\r?\n/);
    return lines.includes(`user_pref("${OFF_PREF}", true);`);
  } catch {
    return false;
  }
}

function offProblem() {
  if (!isForcedOff() || settled !== switches || settings.general.enabled !== "on") {
    return null;
  }
  const future = isPrefSaved ? "It stays off until you turn it on." : "It may be on again after a restart.";
  return `Access is off, but that couldn't be saved in ${paths.config}. ${future}`;
}

async function readFile() {
  let now = null;
  let problem = null;
  try {
    now = await IOUtils.readUTF8(paths.config);
  } catch {
    problem = `${paths.config} can't be read`;
  }
  if (now === text && (!problem || problem === error)) {
    return;
  }
  text = now;
  if (!problem) {
    try {
      settings = new Settings(now);
    } catch (mistake) {
      problem = `${paths.config} ${mistake.message}`;
    }
  }
  error = problem;
  notify();
}

function notify() {
  for (const listener of listeners) {
    try {
      listener();
    } catch (problem) {
      console.error(problem);
    }
  }
}

function edit(change) {
  const done = writing.then(async () => {
    const changed = change(await IOUtils.readUTF8(paths.config));
    new Settings(changed); // Throws rather than saving a mistake.
    await replaceFile(paths.config, changed);
    await config.reload();
  });
  writing = done.catch(() => {});
  return done;
}

export async function replaceFile(path, contents) {
  const temporary = `${path}.new`;
  await IOUtils.writeUTF8(temporary, contents);
  await IOUtils.setPermissions(temporary, 0o600);
  for (let attempt = 1; ; attempt++) {
    try {
      await IOUtils.move(temporary, path);
      return;
    } catch (problem) {
      // On Windows this fails while another program has the file open, as the service does every second.
      if (attempt === REPLACE_ATTEMPTS) {
        throw problem;
      }
      await new Promise((resolve) => setTimeout(resolve, REPLACE_INTERVAL));
    }
  }
}
