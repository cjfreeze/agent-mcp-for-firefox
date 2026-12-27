// The config file's format: "key = value" lines, "#" comments, and one
// "[host]" section per site rule.

export const ANY_FOLDER = "*";

const SWITCH = ["off", "on"];

// These check free text. They return what it must be, or null if it is that.
const text = () => null; // The service checks it.
const port = (value) => (/^\d+$/.test(value) && value >= 1 && value <= 65535 ? null : "a number from 1 to 65535");
const folder = (value) =>
  !value || value === ANY_FOLDER || PathUtils.isAbsolute(value) ? null : "a complete path, or * for any folder";

// The first value is the default.
export const SITE_SETTINGS = {
  human_tabs: ["off", "read-only", "full"],
  access: ["ask", "allow", "never"],
  saved_logins: SWITCH,
  saved_cards: SWITCH,
  file_upload: SWITCH,
  upload_folder: folder,
  run_scripts: SWITCH,
  network_responses: SWITCH,
  full_access: SWITCH,
};
export const GENERAL_SETTINGS = {
  enabled: ["on", "off"],
  address: text,
  port,
  link_port: port,
  token_required: ["on", "off"],
  allowed_origins: text,
  show_activity: ["on", "off"],
};
const ALL_SETTINGS = { ...GENERAL_SETTINGS, ...SITE_SETTINGS };

const DEFAULTS = {
  ...Object.fromEntries(Object.entries(ALL_SETTINGS).map(([key, values]) => [key, values[0]])),
  address: "127.0.0.1",
  port: "28417",
  link_port: "28418",
  allowed_origins: "",
  upload_folder: "",
};

const FULL_ACCESS = {
  human_tabs: "full",
  access: "allow",
  saved_logins: "on",
  saved_cards: "on",
  file_upload: "on",
  upload_folder: ANY_FOLDER,
  run_scripts: "on",
  network_responses: "on",
};

/** Turns "Example.com." or "*.example.com" into the form used for comparing. */
export function normalizePattern(pattern) {
  const [, wildcard, host] = pattern.trim().match(/^(\*\.)?(.*)$/);
  const isAddress = host.includes(":") ? `[${host}]` : host;
  const uri = Services.io.newURI(`http://${isAddress}/`);
  if (!host || uri.pathQueryRef !== "/" || uri.port !== -1 || uri.userPass) {
    throw new Error(`"${pattern}" is not a host name`);
  }
  return (wildcard ?? "") + hostOf(uri);
}

export function hostOf(uri) {
  return uri.asciiHost.replace(/\.$/, "");
}

export class Settings {
  /** Throws an error that names the line if anything is unknown or misspelled. */
  constructor(text) {
    this.general = { ...DEFAULTS };
    this.sites = new Map();
    let section = this.general;
    let seen = new Set();
    for (const [index, line] of splitLines(text).entries()) {
      try {
        const header = parseHeader(line);
        if (header) {
          if (this.sites.has(header)) {
            throw new Error(`[${header}] appears twice`);
          }
          section = {};
          seen = new Set();
          this.sites.set(header, section);
          continue;
        }
        const setting = parseSetting(line);
        if (!setting) {
          continue;
        }
        const [key, value] = setting;
        const known = section === this.general ? ALL_SETTINGS : SITE_SETTINGS;
        if (!Object.hasOwn(known, key)) {
          throw new Error(`"${key}" is not a setting that can be used here`);
        }
        checkValue(key, value);
        if (seen.has(key)) {
          throw new Error(`${key} is set twice`);
        }
        seen.add(key);
        section[key] = value;
      } catch (error) {
        throw new Error(`line ${index + 1}: ${error.message}`);
      }
    }
  }

  /** The settings for one host: the general ones, then full access, then site rules. */
  forHost(host) {
    const rules = this.#rulesFor(host);
    const settings = Object.assign({}, this.general, ...rules);
    if (settings.full_access === "on") {
      Object.assign(settings, FULL_ACCESS, ...rules);
    }
    if (rules.some((rule) => rule.access === "never")) {
      settings.access = "never";
    }
    return settings;
  }

  /** Only what the site rules say about a host. */
  ruleFor(host) {
    return Object.assign({}, ...this.#rulesFor(host));
  }

  /** Whether a switch is on for at least one site. "*.example.com" stands for any host below example.com. */
  isOnSomewhere(key) {
    return ["", ...this.sites.keys()].some((host) => this.forHost(host)[key] === "on");
  }

  #rulesFor(host) {
    const patterns = [];
    for (let parent = host; parent; parent = parent.split(".").slice(1).join(".")) {
      patterns.unshift(`*.${parent}`);
    }
    patterns.push(host);
    return patterns.map((pattern) => this.sites.get(pattern)).filter(Boolean);
  }
}

/** Changes one setting and leaves every other line as it was. A null value removes it. */
export function changeSetting(text, host, key, value) {
  const lines = splitLines(text);
  const start = host ? lines.findIndex((line) => parseHeader(line) === host) + 1 : 0;
  if (host && !start) {
    return value === null ? text : changeSetting(addSite(text, host), host, key, value);
  }
  let end = lines.findIndex((line, index) => index >= start && parseHeader(line));
  if (end < 0) {
    end = lines.length;
  }
  const existing = lines.findIndex((line, index) => index >= start && index < end && parseSetting(line)?.[0] === key);
  if (value === null) {
    lines.splice(existing, existing < 0 ? 0 : 1);
  } else if (existing >= 0) {
    lines[existing] = `${key} = ${value}`;
  } else {
    while (end > start && lines[end - 1] === "") {
      end--;
    }
    lines.splice(end, 0, `${key} = ${value}`);
  }
  return lines.join("\n");
}

export function addSite(text, host) {
  const header = `[${normalizePattern(host)}]`;
  return `${text.trimEnd()}\n\n${header}\n`;
}

export function removeSite(text, host) {
  const lines = splitLines(text);
  const start = lines.findIndex((line) => parseHeader(line) === host);
  if (start < 0) {
    return text;
  }
  const next = lines.findIndex((line, index) => index > start && parseHeader(line));
  lines.splice(start, (next < 0 ? lines.length : next) - start);
  return lines.join("\n");
}

function checkValue(key, value) {
  const allowed = ALL_SETTINGS[key];
  const isList = Array.isArray(allowed);
  const mustBe = isList ? !allowed.includes(value) && `one of: ${allowed.join(", ")}` : allowed(value);
  if (mustBe) {
    throw new Error(`${key} must be ${mustBe}`);
  }
}

const splitLines = (text) => text.split(/\r?\n/);

function parseHeader(line) {
  const match = line.trim().match(/^\[(.*)\]$/);
  return match && normalizePattern(match[1]);
}

function parseSetting(line) {
  if (/^\s*(#|$)/.test(line)) {
    return null;
  }
  const [, key, value] = line.match(/^([^=]*)=?(.*)$/);
  return [key.trim(), value.trim()];
}
