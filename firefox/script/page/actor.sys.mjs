// Runs next to a page, in its process. It only answers Firefox's questions, and
// Firefox decides about access before it asks.

import { ContentDOMReference } from "resource://gre/modules/ContentDOMReference.sys.mjs";
import { aim, click, hover, locate } from "./click.sys.mjs";
import { focusedIn, PageError, summarize } from "./describe.sys.mjs";
import { fillCard, fillLogin, fillValue, findCardFields } from "./fill.sys.mjs";
import { choose } from "./form.sys.mjs";
import { focusedFrame, press } from "./keys.sys.mjs";
import { outline } from "./outline.sys.mjs";
import { PageScript } from "./script.sys.mjs";
import { readText } from "./text.sys.mjs";
import { type } from "./type.sys.mjs";
import { hideFrames, isShown, measure, painted, place, scroll, showFrames } from "./view.sys.mjs";

export class AgentPageChild extends JSWindowActorChild {
  #snapshot = null;
  #elements = [];
  #points = new Map(); // what the user pointed at
  #typing = null;
  #script = null;

  async receiveMessage({ name, data }) {
    try {
      return await this.#answer(name, data);
    } catch (error) {
      if (error instanceof PageError) {
        return { error: error.message, hasActed: error.hasActed };
      }
      throw error;
    }
  }

  #answer(name, data = {}) {
    if (name === "describe") {
      const element = this.#elementAt(data.target);
      return { description: element && summarize(element) };
    }
    const target = data.target && this.#find(data.target);
    switch (name) {
      case "outline": {
        const { elements, ...result } = outline(target ?? this.#root);
        this.#snapshot = data.snapshot;
        this.#elements = elements;
        return { ...result, count: elements.length };
      }
      case "point": {
        const element = ContentDOMReference.resolve(data.identifier);
        this.#points.set(data.list, element);
        return element?.ownerDocument === this.document;
      }
      case "text":
        return readText(target ?? this.#root);
      case "aim":
        return aim(target, data.scroll);
      case "locate":
        return locate(this.contentWindow, data);
      case "hover":
        return hover(target, data);
      case "click":
        return click(target, data);
      case "type": {
        const typing = {};
        this.#typing = typing;
        return type(target, data, () => this.#typing === typing);
      }
      case "focused-frame":
        return focusedFrame(this.document);
      case "press":
        return press(this.contentWindow, data);
      case "choose":
        return choose(target, data.options);
      case "scroll":
        return scroll(target, data, this.contentWindow);
      case "place":
        return place(target ?? focusedIn(this.document));
      case "is-ready":
        return isShown(target) && !target.matches(":disabled");
      case "is-shown":
        return isShown(target);
      case "measure":
        return measure(this.contentWindow, target);
      case "painted":
        return painted(this.contentWindow);
      case "hide-frames":
        return hideFrames(this.contentWindow, data.frames);
      case "show-frames":
        return showFrames(this.contentWindow);
      case "fill-value":
        return fillValue(target, data.value);
      case "fill-login":
        return fillLogin(target ?? this.#root, data);
      case "find-card-fields":
        return findCardFields(target ?? this.#root);
      case "fill-card":
        return fillCard(target ?? this.#root, data.card);
      case "run-script":
        this.#script = new PageScript(this.contentWindow);
        return this.#script.run(data.code);
      case "stop":
        this.#typing = null;
        this.#script?.stop();
        this.#script = null;
    }
  }

  /** The whole page. While it loads, a document can be without an element. */
  get #root() {
    return this.document.documentElement ?? this.document.createElement("html");
  }

  /** The element of a reference, or null if it is no longer on the page. */
  #elementAt({ list, index }) {
    const element = list === this.#snapshot ? this.#elements[index] : this.#points.get(list);
    return element?.isConnected && element.ownerDocument === this.document ? element : null;
  }

  #find(target) {
    const element = this.#elementAt(target);
    if (!element) {
      throw new PageError("That element is no longer on the page. Take a new snapshot.");
    }
    return element;
  }
}
