import { pages } from "../pages.sys.mjs";
import { pointing } from "../pointing.sys.mjs";

const GONE = "What the user pointed at is no longer on the page. Ask them to point at it again.";
const NOTHING =
  'The user hasn\'t pointed at anything, or it is gone. They can right-click something on a page and choose "Point agent at this".';

export const pointedElement = {
  time: ({ seconds = 0 }) => (seconds + 30) * 1000,

  async run(call, { seconds }) {
    if (seconds && !pointing.latest()?.isNew) {
      await pointing.wait(call, seconds * 1000);
    }
    const point = pointing.latest();
    if (seconds && !point?.isNew) {
      return "The user didn't point at anything new in that time.";
    }
    if (!point) {
      return NOTHING;
    }
    const { tab, reference: element, time } = point;
    call.useTab(tab);
    const page = await pages.open(call, "read-only");
    const { frame, target } = await pages.find(call, element, "read-only");
    const { description } = await pages.ask(call, frame, "describe", { target });
    if (description === null) {
      pointing.forget(point);
      return GONE;
    }
    point.isNew = false;
    return JSON.stringify({
      element,
      tab,
      address: page.documentURI.spec,
      description,
      seconds_ago: Math.round((ChromeUtils.now() - time) / 1000),
    });
  },
};
