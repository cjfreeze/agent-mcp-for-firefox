// Keeps what sites answer to the pages in a tab, once the agent has asked for it.

import { config } from "./config.sys.mjs";
import { RESPONSES } from "./loads.sys.mjs";
import { closedReason, decide, siteOf } from "./permissions.sys.mjs";
import { hostOf } from "./settings-file.sys.mjs";
import { tabs } from "./tabs.sys.mjs";

const MAX_RESPONSES = 100;
const MAX_BODY = 1_000_000;
const MAX_TOTAL = 20_000_000;
const PRIVATE_HEADERS = /cookie|auth/i;

const ArrayBufferInputStream = Components.Constructor(
  "@mozilla.org/io/arraybuffer-input-stream;1",
  "nsIArrayBufferInputStream",
  "setData",
);
const BinaryInputStream = Components.Constructor(
  "@mozilla.org/binaryinputstream;1",
  "nsIBinaryInputStream",
  "setInputStream",
);

let current = new WeakMap(); // tab key -> Recording

export const recordings = {
  start() {
    for (const topic of RESPONSES) {
      Services.obs.addObserver(onResponse, topic);
    }
    config.onChange(() => {
      if (closedReason()) {
        current = new WeakMap();
      }
    });
  },

  /** Records from now on, in place of what was recorded in this tab before. */
  begin: (tab, address) => current.set(tabs.key(tab), new Recording(tab, address)),

  of: (tab) => current.get(tabs.key(tab)),
};

function onResponse(subject) {
  const channel = subject.QueryInterface(Ci.nsIHttpChannel);
  const tab = tabs.ofContext(contextOf(channel.loadInfo));
  try {
    current.get(tab && tabs.key(tab))?.add(channel);
  } catch (error) {
    console.error(error); // The page must not notice.
  }
}

/** Where a request comes from, or which page or frame it opens. */
const contextOf = ({ targetBrowsingContext, associatedBrowsingContext }) =>
  targetBrowsingContext ?? associatedBrowsingContext; // for workers

/** What was recorded in one tab. */
class Recording {
  responses = [];
  /** Hosts whose answers were left out, and why. */
  leftOut = new Map();
  isFull = false;
  #size = 0;

  constructor(tab, address) {
    this.tab = tab;
    this.address = address;
  }

  /** Whether the agent may see an answer from these sites. */
  decide(sites) {
    for (const uri of sites) {
      const verdict = decide(this.tab, uri, "read-only", "network_responses");
      if (verdict.refusal || verdict.ask) {
        return verdict;
      }
    }
    return {};
  }

  add(channel) {
    if (this.address && !channel.URI.spec.includes(this.address)) {
      return;
    }
    const sites = [channel.URI, ...sitesAround(channel.loadInfo)];
    const { refusal, ask } = this.decide(sites);
    if (refusal || ask) {
      if (this.leftOut.size === MAX_RESPONSES) {
        this.leftOut.clear();
      }
      this.leftOut.set(hostOf(channel.URI), refusal ?? `${ask} needs the user's permission.`);
      return;
    }
    // Firefox asks again on the same channel once the user has signed in, for example.
    let response = this.responses.find(({ id }) => id === channel.channelId);
    const isNew = !response;
    if (isNew) {
      if (this.responses.length === MAX_RESPONSES) {
        this.isFull = true;
        return;
      }
      response = { id: channel.channelId, number: this.responses.length + 1, sites };
      this.responses.push(response);
    }
    Object.assign(response, describe(channel), { chunks: [], size: 0, isCut: false, isLoading: true });
    if (isNew) {
      const listener = new Listener(this, response);
      listener.next = channel.QueryInterface(Ci.nsITraceableChannel).setNewListener(listener, false);
    }
  }

  /** Keeps a piece of a body, as far as there is room. */
  keep(response, data) {
    const room = Math.max(0, Math.min(MAX_BODY - response.size, MAX_TOTAL - this.#size));
    const kept = data.slice(0, room);
    response.isCut ||= data.byteLength > room;
    response.chunks.push(kept);
    response.size += kept.byteLength;
    this.#size += kept.byteLength;
  }
}

/** Sits between a channel and the page, and passes everything on as it is. */
class Listener {
  QueryInterface = ChromeUtils.generateQI(["nsIStreamListener", "nsIRequestObserver"]);
  #decoder = null;

  constructor(recording, response) {
    this.recording = recording;
    this.response = response;
  }

  /** After a redirect, the next request arrives here too. It has its own entry. */
  #isOurs = (request) => request.QueryInterface(Ci.nsIIdentChannel).channelId === this.response.id;

  onStartRequest(request) {
    const decoder = {};
    if (this.#isOurs(request)) {
      const sink = {
        QueryInterface: this.QueryInterface,
        onStartRequest() {},
        onDataAvailable: (_request, stream, _offset, count) => this.#keep(read(stream, count)),
        onStopRequest() {},
      };
      request.QueryInterface(Ci.nsIEncodedChannel).doApplyContentConversions(sink, decoder, null);
    } else {
      this.response.isLoading = false;
    }
    this.next.onStartRequest(request);
    // The page's process usually decompresses the body itself, and turns this off here.
    this.#decoder = request.applyConversion ? null : decoder.value;
  }

  onDataAvailable(request, stream, offset, count) {
    const data = read(stream, count);
    if (this.#isOurs(request) && !this.response.isCut) {
      try {
        if (this.#decoder) {
          this.#decoder.onDataAvailable(request, streamOf(data), offset, count);
        } else {
          this.#keep(data);
        }
      } catch {
        this.response.isCut = true; // The page can't decode it either.
      }
    }
    this.next.onDataAvailable(request, streamOf(data), offset, count);
  }

  onStopRequest(request, status) {
    if (this.#isOurs(request)) {
      this.response.isLoading = false;
      this.response.isCut ||= !Components.isSuccessCode(status);
    }
    this.next.onStopRequest(request, status);
  }

  #keep(data) {
    this.recording.keep(this.response, data);
  }
}

function read(stream, count) {
  const data = new ArrayBuffer(count);
  new BinaryInputStream(stream).readArrayBuffer(count, data);
  return data;
}

const streamOf = (data) => new ArrayBufferInputStream(data, 0, data.byteLength);

function describe(channel) {
  const headers = [];
  channel.visitResponseHeaders((name, value) => {
    if (!PRIVATE_HEADERS.test(name)) {
      headers.push([name, value]);
    }
  });
  return {
    method: channel.requestMethod,
    address: channel.URI.spec,
    status: channel.responseStatus,
    headers,
  };
}

/** The sites of the page and the frames that a request comes from. */
function sitesAround(loadInfo) {
  const { TYPE_DOCUMENT, TYPE_SUBDOCUMENT } = Ci.nsIContentPolicy;
  const opensPage = [TYPE_DOCUMENT, TYPE_SUBDOCUMENT].includes(loadInfo.externalContentPolicyType);
  const sites = [];
  let context = contextOf(loadInfo);
  for (context = opensPage ? context.parent : context; context; context = context.parent) {
    const page = context.currentWindowGlobal;
    sites.push(page && siteOf(page));
  }
  return sites;
}
