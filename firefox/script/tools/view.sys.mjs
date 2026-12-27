import { setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { DialogError, ToolError } from "../errors.sys.mjs";
import { pages } from "../pages.sys.mjs";
import { frameProblem, textOf } from "./read.sys.mjs";

const WAIT = 10; // seconds
const WAIT_PAUSE = 500;
const MAX_SIDE = 2000; // pixels
const DRAW_ATTEMPTS = 3;
const DOCUMENT_CREATED = "window-global-created";

export const scroll = {
  run(call, { tab, element, down, right }) {
    call.useTab(tab);
    if (!element && down === undefined && right === undefined) {
      throw new ToolError("Give an element to scroll to, or an amount in down or right.");
    }
    return call.exclusively(async () => {
      const { frame, target } = element
        ? await pages.find(call, element, "full")
        : { frame: await pages.open(call, "full") };
      call.recheck();
      call.mayHaveActed = true;
      return JSON.stringify(await pages.ask(call, frame, "scroll", { target, down, right }));
    });
  },
};

export const waitFor = {
  time: ({ seconds = WAIT }) => (seconds + 5) * 1000,

  async run(call, { tab, text, element, address, gone = false, seconds = WAIT }) {
    call.useTab(tab);
    const wanted = squeeze(text ?? "");
    if ([wanted, element, address].filter(Boolean).length !== 1) {
      throw new ToolError("Give one of text, element and address.");
    }
    const found = element && (await pages.find(call, element, "read-only"));
    const unread = new Set();
    let isIncomplete;
    const note = (problem, isPassing) => {
      unread.add(`Not read: ${problem}`);
      isIncomplete ||= isPassing;
      return "";
    };
    const isThere = async () => {
      unread.clear();
      isIncomplete = false;
      if (found) {
        return pages.ask(call, found.frame, gone ? "is-shown" : "is-ready", { target: found.target });
      }
      const page = await pages.open(call, "read-only");
      return address
        ? page.documentURI.spec.includes(address)
        : squeeze(await textOf(call, { frame: page }, false, note)).includes(wanted);
    };
    const end = ChromeUtils.now() + seconds * 1000;
    for (;;) {
      let isMet = false;
      let isUnsure = false;
      try {
        const isFound = await isThere();
        // Frames that are closed to the agent don't count, but one that is loading may still show the text.
        isUnsure = gone && !isFound && isIncomplete;
        isMet = isFound !== gone && !isUnsure;
      } catch (error) {
        if (found && isReplaced(call.tab, found.frame, element)) {
          throw new ToolError(
            "A newer snapshot replaced this reference. Wait again with one from the latest snapshot.",
          );
        }
        const isChange = error instanceof ToolError && !(error instanceof DialogError) && error.outcome === "failed";
        if (!isChange || (found && !gone)) {
          throw error;
        }
        isMet = Boolean(found); // An element of a page that is gone is gone too.
      }
      if (isMet || ChromeUtils.now() >= end) {
        const missing = isUnsure ? ["The text wasn't in the parts of the page that could be read."] : [];
        const notes = [...(isMet ? [] : ["The time is up."]), ...missing, ...(isMet && !gone ? [] : unread)];
        return JSON.stringify({ met: isMet, note: notes.join("\n") || undefined });
      }
      await call.wait(new Promise((resolve) => setTimeout(resolve, WAIT_PAUSE)));
    }
  },
};

/** Whether a reference stopped working because of a newer snapshot, which says nothing about the element. */
const isReplaced = (tab, frame, reference) => !frame.isClosed && frame.isCurrentGlobal && !pages.knows(tab, reference);

const squeeze = (text) => text.replace(/\s+/g, " ").trim();

export const screenshot = {
  async run(call, { tab, element }) {
    call.useTab(tab);
    const { frame, target } = element
      ? await pages.find(call, element, "read-only")
      : { frame: await pages.open(call, "read-only") };
    const created = [];
    const note = ({ browsingContext }) => created.push(frameAround(frame, browsingContext));
    Services.obs.addObserver(note, DOCUMENT_CREATED);
    try {
      for (let attempt = 1; attempt <= DRAW_ATTEMPTS; attempt++) {
        created.length = 0;
        const plan = await planDrawing(call, frame, target);
        const bitmap = await draw(call, frame, plan);
        // A frame may have moved or shown something else while Firefox was drawing.
        const now = await planDrawing(call, frame, target);
        if (JSON.stringify(now) === JSON.stringify(plan) && created.every((id) => !id || plan.hidden.includes(id))) {
          const image = { type: "image", data: await encode(call, bitmap, plan), mimeType: "image/png" };
          const notes = describePlan(plan);
          return notes ? [image, { type: "text", text: notes }] : [image];
        }
        bitmap.close();
      }
    } finally {
      Services.obs.removeObserver(note, DOCUMENT_CREATED);
    }
    throw new ToolError("The page kept changing while its picture was taken. Try again.");
  },
};

/** What to draw, and which frames to hide because the agent may not read them. */
async function planDrawing(call, frame, target) {
  const { area, isClipped, frames } = await pages.ask(call, frame, "measure", { target });
  const covers = [];
  const readable = new Set();
  for (const { id, ...place } of frames) {
    const problem = await problemInside(call, pages.frameIn(frame, id));
    if (problem) {
      covers.push({ ...place, problem });
    } else {
      readable.add(id);
    }
  }
  const hidden = frame.browsingContext.children.map(({ id }) => id).filter((id) => !readable.has(id));
  const scale = Math.min(1, MAX_SIDE / Math.max(area.width, area.height));
  return { area, scale, isClipped, covers, hidden };
}

/** Why a frame, or one inside it, can't be read. */
async function problemInside(call, frame) {
  const problem = await frameProblem(call, frame, false);
  if (problem) {
    return problem;
  }
  for (const { currentWindowGlobal } of frame.browsingContext.children) {
    const inner = await problemInside(call, currentWindowGlobal);
    if (inner) {
      return inner;
    }
  }
  return null;
}

/** The id of the frame directly inside a document that holds this browsing context. */
function frameAround(frame, context) {
  let inner = context;
  while (inner && inner.parent !== frame.browsingContext) {
    inner = inner.parent;
  }
  return inner?.id;
}

/**
 * Draws a document without its hidden frames. Covering them afterwards isn't
 * enough, because the page can move their picture with a filter or a script.
 */
async function draw(call, frame, { area, scale, hidden }) {
  const { DOMRect } = call.tab.documentGlobal;
  const rect = new DOMRect(area.x, area.y, area.width, area.height);
  if (!hidden.length) {
    return call.wait(frame.drawSnapshot(rect, scale, "white"));
  }
  // The page process handles these three in a row right after painting, so the user doesn't see the frames disappear.
  await pages.ask(call, frame, "painted");
  const hiding = pages.ask(call, frame, "hide-frames", { frames: hidden });
  const drawing = frame.drawSnapshot(rect, scale, "white");
  pages.tell(frame, "show-frames");
  const [, bitmap] = await call.wait(Promise.all([hiding, drawing]));
  return bitmap;
}

async function encode(call, bitmap, { area, scale, covers }) {
  const canvas = new OffscreenCanvas(bitmap.width, bitmap.height);
  const context = canvas.getContext("2d");
  context.drawImage(bitmap, 0, 0);
  bitmap.close();
  context.scale(scale, scale);
  context.fillStyle = "gray";
  for (const { x, y, width, height } of covers) {
    context.fillRect(x - area.x - 1, y - area.y - 1, width + 2, height + 2);
  }
  const blob = await call.wait(canvas.convertToBlob());
  return new Uint8Array(await call.wait(blob.arrayBuffer())).toBase64();
}

function describePlan({ scale, isClipped, covers }) {
  const problems = [...new Set(covers.map(({ problem }) => problem))];
  return [
    scale < 1 && `The picture was scaled to ${Math.round(scale * 100)}%.`,
    isClipped && "The element is only partly in view inside the area it scrolls in.",
    ...problems.map((problem) => `Covered in gray: ${problem}`),
  ]
    .filter(Boolean)
    .join("\n");
}
