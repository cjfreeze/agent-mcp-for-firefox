const load = (file) => ChromeUtils.importESModule(new URL(file, import.meta.url).href);
const { paths } = load("app.sys.mjs");
const { config, replaceFile } = load("config.sys.mjs");
const { LABELS } = load("labels.sys.mjs");
const { link } = load("link.sys.mjs");

const get = (id) => document.getElementById(id);
const generalControls = [...document.querySelectorAll("[data-setting]")];
let problem = null;
let rules = new Map(); // host -> its controls

setUp(generalControls, (key, value) => {
  if (key === "enabled") {
    return value === "on" ? config.turnOn() : config.turnOff();
  }
  return config.set(null, key, value);
});

function setUp(controls, change) {
  for (const control of controls) {
    const key = control.dataset.setting;
    if (control.localName === "select") {
      control.append(...Object.entries(LABELS[key]).map(([value, label]) => new Option(label, value)));
    }
    if (isToggle(control)) {
      control.addEventListener("toggle", () => save(change(key, control.pressed ? "on" : "off")));
    } else {
      control.addEventListener("change", () => save(change(key, control.value.trim())));
    }
  }
}

get("add-site").addEventListener("submit", (event) => {
  event.preventDefault();
  const { host } = event.target.elements;
  save(config.addSite(host.value)).then((isSaved) => isSaved && event.target.reset());
});

get("path").textContent = paths.config;
get("show-token").addEventListener("click", async () => {
  const token = get("token");
  token.value = token.hidden ? await readToken() : "";
  token.hidden = !token.value;
  get("show-token").textContent = token.hidden ? "Show" : "Hide";
});
get("copy-token").addEventListener("click", async () => navigator.clipboard.writeText(await readToken()));
get("new-token").addEventListener("click", async () => {
  const token = crypto.getRandomValues(new Uint8Array(32)).toHex();
  await save(replaceFile(paths.token, `${token}\n`));
  if (!get("token").hidden) {
    get("token").value = token;
  }
});

const readToken = async () => (await IOUtils.readUTF8(paths.token)).trim();

for (const stop of [config.onChange(show), link.onChange(show)]) {
  addEventListener("pagehide", stop, { once: true });
}
show();

function show() {
  const { endpoint } = link;
  showValues(generalControls, config.general);
  setText("error", config.describe(problem ?? config.error ?? endpoint?.error));
  setText("warning", endpoint?.warning);
  setText(
    "listening",
    endpoint?.listening
      ? `Agents connect to http://${endpoint.listening}/mcp`
      : "The service isn't running, so agents can't connect.",
  );
  const hosts = [...config.sites.keys()];
  if (hosts.join() !== [...rules.keys()].join()) {
    rules = new Map();
    get("sites").replaceChildren(...hosts.map(createRule));
  }
  for (const [host, values] of config.sites) {
    showValues(rules.get(host), values);
  }
}

function showValues(controls, values) {
  for (const control of controls) {
    const value = values[control.dataset.setting] ?? "";
    if (isToggle(control)) {
      control.pressed = value === "on";
    } else if (control !== document.activeElement || control.localName === "select") {
      control.value = value;
    }
  }
}

/** In a rule, an empty value means the same as for other sites. */
function createRule(host) {
  const rule = get("rule").content.firstElementChild.cloneNode(true);
  const controls = [...rule.querySelectorAll("[data-setting]")];
  rules.set(host, controls);
  rule.ariaLabel = host;
  rule.querySelector("strong").textContent = host;
  rule.querySelector("details").open = Object.keys(config.sites.get(host)).some((key) => key !== "access");
  setUp(controls, (key, value) => config.set(host, key, value || null));
  rule.querySelector("button").addEventListener("click", () => save(config.removeSite(host)));
  return rule;
}

function isToggle(control) {
  return control.localName === "moz-toggle";
}

function setText(id, text) {
  get(id).textContent = text ?? "";
  get(id).hidden = !text;
}

async function save(saving) {
  problem = null;
  try {
    await saving;
  } catch (error) {
    problem = `The change was not saved: ${error.message}`;
  }
  show();
  return !problem;
}
