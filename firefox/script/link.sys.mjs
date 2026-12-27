// The connection to the local service. Firefox connects to it, both sides
// prove they know the link key, and then calls arrive one JSON line at a time.

import { clearTimeout, setTimeout } from "resource://gre/modules/Timer.sys.mjs";
import { paths } from "./app.sys.mjs";
import { config } from "./config.sys.mjs";

const RETRY_INTERVAL = 1000;
const HANDSHAKE_TIME = 5000;
const HANDSHAKE_LIMIT = 1 << 10;
const RECEIVE_LIMIT = 4 << 20;
const SEND_LIMIT = 32 << 20;

const NEWLINE = 10;
const encoder = new TextEncoder();
const transportService = Cc["@mozilla.org/network/socket-transport-service;1"].getService(Ci.nsISocketTransportService);

let connection = null;
let endpoint = {};
const listeners = new Set();

export const link = {
  /** What the service last said about its address: { listening, warning, error }, or null. */
  get endpoint() {
    return connection && endpoint;
  },
  get endpointPort() {
    return endpoint.listening?.match(/\d+$/)[0];
  },

  /** Returns a function that stops listening. */
  onChange(listener) {
    listeners.add(listener);
    return () => listeners.delete(listener);
  },

  /** Returns false if the message is too large to send. */
  send: (message) => connection?.send(message) ?? true,

  /** Keeps a connection open for as long as Firefox runs. */
  async run({ connected, received, disconnected }) {
    for (;;) {
      try {
        const opened = await open(Number(config.general.link_port));
        connection = opened;
        connected();
        notify();
        for await (const message of opened.messages(RECEIVE_LIMIT)) {
          if (message.type === "endpoint") {
            endpoint = message;
            notify();
          } else {
            received(message);
          }
        }
      } catch {
        // The service isn't running, or isn't the one that shares our key.
      }
      if (connection) {
        connection.close();
        connection = null;
        disconnected();
        notify();
      }
      await new Promise((resolve) => setTimeout(resolve, RETRY_INTERVAL));
    }
  },
};

function notify() {
  for (const listener of listeners) {
    listener();
  }
}

async function open(port) {
  const key = await readKey();
  const opened = new Connection(port);
  const timer = setTimeout(() => opened.close(), HANDSHAKE_TIME);
  try {
    const nonce = crypto.getRandomValues(new Uint8Array(32)).toHex();
    opened.send({ role: "firefox", nonce });
    const { value: reply } = await opened.messages(HANDSHAKE_LIMIT).next();
    const transcript = `firefox\n${port}\n${nonce}\n${reply.nonce}`;
    const proof = Uint8Array.fromHex(reply.proof);
    if (!(await crypto.subtle.verify("HMAC", key, proof, encoder.encode(`service\n${transcript}`)))) {
      throw new Error("the service doesn't know the link key");
    }
    const ours = await crypto.subtle.sign("HMAC", key, encoder.encode(`firefox\n${transcript}`));
    opened.send({ proof: new Uint8Array(ours).toHex() });
    return opened;
  } catch (error) {
    opened.close();
    throw error;
  } finally {
    clearTimeout(timer);
  }
}

async function readKey() {
  const bytes = Uint8Array.fromHex((await IOUtils.readUTF8(paths.linkKey)).trim());
  return crypto.subtle.importKey("raw", bytes, { name: "HMAC", hash: "SHA-256" }, false, ["sign", "verify"]);
}

class Connection {
  #transport;
  #input;
  #output;
  #sending = Promise.resolve();
  #unread = new Uint8Array();

  constructor(port) {
    this.#transport = transportService.createTransport([], "127.0.0.1", port, null, null);
    this.#input = this.#transport.openInputStream(0, 0, 0).QueryInterface(Ci.nsIAsyncInputStream);
    this.#output = this.#transport.openOutputStream(0, 0, 0);
  }

  close() {
    this.#transport.close(Cr.NS_ERROR_ABORT);
  }

  send(message) {
    const bytes = encoder.encode(`${JSON.stringify(message)}\n`);
    if (bytes.length > SEND_LIMIT) {
      return false;
    }
    this.#sending = this.#sending.then(() => this.#write(bytes)).catch(() => this.close());
    return true;
  }

  #write(bytes) {
    const source = Cc["@mozilla.org/io/arraybuffer-input-stream;1"].createInstance(Ci.nsIArrayBufferInputStream);
    source.setData(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    const copier = Cc["@mozilla.org/network/async-stream-copier;1"].createInstance(Ci.nsIAsyncStreamCopier);
    const target = transportService.QueryInterface(Ci.nsIEventTarget);
    copier.init(source, this.#output, target, true, false, 0x8000, true, false);
    return new Promise((resolve, reject) => {
      copier.asyncCopy(
        {
          onStartRequest() {},
          onStopRequest: (_request, status) => (Components.isSuccessCode(status) ? resolve() : reject(status)),
        },
        null,
      );
    });
  }

  async *messages(limit) {
    for (;;) {
      const parts = [];
      let length = 0;
      let end = -1;
      while (end < 0) {
        const part = this.#unread.length ? this.#unread : await this.#read();
        end = part.indexOf(NEWLINE);
        parts.push(end < 0 ? part : part.subarray(0, end));
        this.#unread = end < 0 ? new Uint8Array() : part.subarray(end + 1);
        length += parts.at(-1).length;
        if (length > limit) {
          throw new Error("message too large");
        }
      }
      const text = await new Blob(parts).text();
      yield JSON.parse(text);
    }
  }

  #read() {
    return new Promise((resolve, reject) => {
      const onInputStreamReady = (stream) => {
        try {
          const buffer = new ArrayBuffer(stream.available());
          const reader = Cc["@mozilla.org/binaryinputstream;1"].createInstance(Ci.nsIBinaryInputStream);
          reader.setInputStream(stream);
          reader.readArrayBuffer(buffer.byteLength, buffer);
          resolve(new Uint8Array(buffer));
        } catch (error) {
          reject(error);
        }
      };
      this.#input.asyncWait({ onInputStreamReady }, 0, 0, Services.tm.mainThread);
    });
  }
}
