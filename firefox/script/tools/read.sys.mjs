import { ToolError } from "../errors.sys.mjs";
import { isHumanCheck } from "../human-checks.sys.mjs";
import { pages } from "../pages.sys.mjs";
import { closedFrame } from "../permissions.sys.mjs";

const OUTLINE_LENGTH = 40_000;
const TEXT_LENGTH = 30_000;

const NO_PAGE = "a frame without a page";
const HUMAN_FRAME =
  "a check for humans, which only the user can complete. If the page needs it, ask them to, then go on";

export const snapshot = {
  async run(call, { tab: id, element, part }) {
    const tab = call.useTab(id);
    const page = await pages.open(call, "read-only");
    if (part) {
      return laterPart(call, pages.latestSnapshot(tab), part);
    }
    const start = element ? await pages.find(call, element, "read-only") : { frame: page };
    const snapshot = pages.newSnapshot(tab);
    const lines = await outline(call, snapshot, start, Boolean(element));
    snapshot.parts = split(lines);
    const heading = `Page: ${JSON.stringify(page.documentTitle)} at ${page.documentURI.spec}`;
    return `${heading}\n${firstPart(snapshot)}`;
  },
};

/** Lists a document and its frames, as finished lines. */
async function outline(call, snapshot, { frame, target }, mayAsk, indent = 0) {
  const { lines, count, isCut } = await pages.ask(call, frame, "outline", { snapshot: snapshot.id, target });
  const first = pages.addElements(snapshot, frame, count);
  const finished = [];
  for (const { depth, text, element, frame: id } of lines) {
    const margin = " ".repeat(indent + depth);
    finished.push(margin + (element === undefined ? text : `[e${first + element}] ${text}`));
    if (id !== undefined) {
      const inside = indent + depth + 1;
      const read = (inner) => outline(call, snapshot, { frame: inner }, false, inside);
      const note = (problem) => [`${" ".repeat(inside)}(Not read: ${problem})`];
      finished.push(...(await readFrame(call, frame, id, mayAsk && depth === 0, read, note)));
    }
  }
  if (isCut) {
    finished.push("(The page is too long to list completely. Take a snapshot of one element to see more of it.)");
  }
  return finished;
}

/** Reads a frame, or returns a note that says why not, and whether that may soon change by itself. */
async function readFrame(call, parent, id, mayAsk, read, note) {
  const frame = pages.frameIn(parent, id);
  if (!frame || pages.isPlaceholder(frame)) {
    return note(frame ? "a frame that is still loading" : NO_PAGE, true);
  }
  const problem = await frameProblem(call, frame, mayAsk);
  if (problem) {
    return note(problem, false);
  }
  try {
    return await read(frame);
  } catch (error) {
    // A frame that loads something else meanwhile doesn't spoil the rest of the page.
    if (pages.isCurrent(parent) && !pages.isCurrent(frame)) {
      return note("a frame that changed just now", true);
    }
    throw error;
  }
}

/** Why a frame can't be read, or null once it can. */
export async function frameProblem(call, frame, mayAsk) {
  if (!frame) {
    return NO_PAGE;
  }
  const problem = isHumanCheck(frame) ? HUMAN_FRAME : closedFrame(call.tab, frame, mayAsk);
  if (problem) {
    return problem;
  }
  await call.permit(frame, "read-only");
  return null;
}

function split(lines) {
  const parts = [];
  let length = Infinity;
  for (const line of lines) {
    if (length + line.length > OUTLINE_LENGTH) {
      parts.push([]);
      length = 0;
    }
    parts.at(-1).push(line);
    length += line.length + 1;
  }
  return parts.map((part) => part.join("\n"));
}

const firstPart = ({ parts }) => (parts.length ? describePart(parts, 1) : "(The page is empty.)");

const describePart = (parts, number) =>
  parts.length === 1
    ? parts[0]
    : `${parts[number - 1]}\n(Part ${number} of ${parts.length}. ${number < parts.length ? `For more, use part=${number + 1}.` : "This is the end."})`;

/** The parts of a snapshot share its references, so they come from memory. */
async function laterPart(call, latest, number) {
  if (!latest?.parts?.[number - 1]) {
    throw new ToolError(`The latest snapshot of this tab has no part ${number}. Take a new snapshot.`);
  }
  for (const { frame } of latest.ranges) {
    await call.permit(frame, "read-only");
  }
  return describePart(latest.parts, number);
}

/** Moves a position back if it is between the two halves of a character such as an emoji. */
const wholeCharacter = (text, position) =>
  /^[\ud800-\udbff][\udc00-\udfff]$/.test(text.slice(Math.max(position - 1, 0), position + 1))
    ? position - 1
    : position;

export const readText = {
  async run(call, { tab: id, element, start: from = 0 }) {
    call.useTab(id);
    const page = await pages.open(call, "read-only");
    const source = element ? await pages.find(call, element, "read-only") : { frame: page };
    const text = await textOf(call, source, Boolean(element), (problem) => `(Not read: ${problem})`);
    const start = wholeCharacter(text, from);
    const end = wholeCharacter(text, Math.min(start + TEXT_LENGTH, text.length));
    const content = [{ type: "text", text: text.slice(start, end) }];
    if (end < text.length) {
      const note = `(Characters ${start} to ${end} of ${text.length}. For more, use start=${end}.)`;
      content.push({ type: "text", text: note });
    } else if (start >= text.length) {
      content[0].text = text.length ? `(The text has only ${text.length} characters.)` : "(There is no text.)";
    }
    return content;
  },
};

/** The text of a document or element and of the frames in it, with a note for each frame that can't be read. */
export async function textOf(call, { frame, target }, mayAsk, note) {
  const { parts } = await pages.ask(call, frame, "text", { target });
  let text = "";
  for (const part of parts) {
    if (typeof part === "string") {
      text += part;
      continue;
    }
    const read = (inner) => textOf(call, { frame: inner }, false, note);
    text += await readFrame(call, frame, part.frame, mayAsk, read, note);
  }
  return text;
}
