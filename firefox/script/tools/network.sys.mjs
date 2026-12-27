import { ToolError } from "../errors.sys.mjs";
import { pages } from "../pages.sys.mjs";
import { recordings } from "../recordings.sys.mjs";
import { hostOf } from "../settings-file.sys.mjs";

const FEATURE = "network_responses";

export const recordResponses = {
  async run(call, { tab: id, address }) {
    const tab = call.useTab(id);
    await pages.open(call, "read-only", FEATURE);
    recordings.begin(tab, address);
    return "Recording. Now do what makes the page ask for something, then use read_responses.";
  },
};

export const readResponses = {
  async run(call, { tab: id, response: number }) {
    const tab = call.useTab(id);
    await pages.open(call, "read-only", FEATURE);
    const recording = recordings.of(tab);
    if (!recording) {
      throw new ToolError("Nothing is being recorded in this tab. Use record_responses first, then act.");
    }
    return number === undefined ? list(recording) : readOne(call, recording, number);
  },
};

function list(recording) {
  const leftOut = Object.fromEntries(recording.leftOut);
  const responses = [];
  for (const response of recording.responses) {
    const { refusal, ask } = recording.decide(response.sites);
    if (refusal || ask) {
      leftOut[hostOf(response.sites[0])] = refusal ?? `${ask} needs the user's permission.`;
      continue;
    }
    const { headers, ...summary } = summarize(response);
    responses.push({ ...summary, type: headers.find(([name]) => /^content-type$/i.test(name))?.[1] });
  }
  return JSON.stringify({
    responses,
    not_recorded: Object.keys(leftOut).length ? leftOut : undefined,
    note: recording.isFull ? "The recording is full. Use record_responses to start a new one." : undefined,
  });
}

async function readOne(call, recording, number) {
  const response = recording.responses[number - 1];
  if (!response) {
    throw new ToolError(`There is no response ${number}. Use read_responses without a number to list them.`);
  }
  call.require(() => recording.decide(response.sites));
  call.recheck();
  const summary = summarize(response);
  const bytes = new Uint8Array(await call.wait(new Blob(response.chunks).arrayBuffer()));
  const text = decode(bytes, Boolean(summary.note));
  return [
    { type: "text", text: JSON.stringify({ ...summary, encoding: text === null ? "base64" : "text" }) },
    { type: "text", text: text ?? bytes.toBase64() },
  ];
}

const NOTES = {
  isLoading: "Still loading. This is what has arrived so far.",
  isCut: "The body is cut: only the beginning was kept.",
};

function summarize({ number, method, address, status, headers, size, isCut, isLoading }) {
  return {
    number,
    method,
    address,
    status,
    headers,
    size,
    note: isCut ? NOTES.isCut : isLoading ? NOTES.isLoading : undefined,
  };
}

/** The bytes as text, if that loses nothing. An unfinished text may end inside a character. */
function decode(bytes, isUnfinished) {
  try {
    return new TextDecoder("utf-8", { fatal: true, ignoreBOM: true }).decode(bytes, { stream: isUnfinished });
  } catch {
    return null;
  }
}
