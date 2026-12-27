import test from "node:test";
import assert from "node:assert/strict";

import { RelayAwarenessClient } from "./relay-awareness.js";

test("awareness websocket fallback does not wait for an empty document snapshot", async () => {
  const originalWebSocket = globalThis.WebSocket;
  const originalRTCPeerConnection = globalThis.RTCPeerConnection;
  const originalWindow = globalThis.window;
  const sockets = [];

  class MockWebSocket {
    static OPEN = 1;

    constructor() {
      this.readyState = 0;
      this.listeners = new Map();
      this.sent = [];
      sockets.push(this);
      queueMicrotask(() => {
        this.readyState = MockWebSocket.OPEN;
        this.emit("open");
      });
    }

    addEventListener(type, listener) {
      const listeners = this.listeners.get(type) || [];
      listeners.push(listener);
      this.listeners.set(type, listeners);
    }

    emit(type, data) {
      for (const listener of this.listeners.get(type) || []) {
        listener({ type, data });
      }
    }

    send(message) {
      this.sent.push(JSON.parse(message));
    }

    close() {}
  }

  globalThis.WebSocket = MockWebSocket;
  globalThis.RTCPeerConnection = undefined;
  globalThis.window = {
    location: { origin: "http://relay.test" },
    setInterval,
    clearInterval,
  };
  try {
    const client = new RelayAwarenessClient({
      basePath: "/api/local/documents/fresh",
      participantID: "browser-a",
      documentID: "fresh",
      displayName: "Browser A",
      color: "#1d6fd6",
    });

    const failures = [];
    const confirmations = [];
    client.on("error", (_error, details) => failures.push(details));
    client.on("transport-recovered", (details) => confirmations.push(details));
    await client.connect();

    assert.equal(sockets.length, 1);
    assert.deepEqual(sockets[0].sent[0], {
      type: "post-awareness",
      participant_id: "browser-a",
      cursor: 0,
      head: 0,
      typing: false,
      display_name: "Browser A",
      color: "#1d6fd6",
      embodiment: "browser",
      replica_cid: "",
    });
    const socket = sockets[0];
    socket.emit("message", JSON.stringify({ type: "error", message: "write rejected" }));
    assert.equal(failures[0].direction, "send");
    client.updateSelection(1, 1);
    await Promise.resolve();
    assert.deepEqual(confirmations, []);

    socket.emit("message", JSON.stringify({ type: "awareness-state", document_id: "other", awareness: [] }));
    assert.deepEqual(confirmations, []);
    socket.emit("message", JSON.stringify({ type: "awareness-state", document_id: "fresh", awareness: [] }));
    assert.equal(confirmations[0].direction, "receive");
    assert.ok(confirmations[0].operation > failures[0].operation);
    client.disconnect();
    socket.emit("message", JSON.stringify({ type: "awareness-state", document_id: "fresh", awareness: [] }));
    assert.equal(confirmations.length, 1);
  } finally {
    globalThis.WebSocket = originalWebSocket;
    globalThis.RTCPeerConnection = originalRTCPeerConnection;
    globalThis.window = originalWindow;
  }
});

test("awareness polling reports ordered confirmations for only the successful path", async () => {
  const originalWindow = globalThis.window;
  const originalWebSocket = globalThis.WebSocket;
  const originalFetch = globalThis.fetch;
  const intervals = new Map();
  let receiveRequests = [];
  let sendStatus = 200;
  globalThis.window = {
    __GRID_BROWSER_TRANSPORT__: "polling",
    setInterval(callback, interval) {
      intervals.set(interval, callback);
      return interval;
    },
    clearInterval: (interval) => intervals.delete(interval),
  };
  globalThis.WebSocket = class { static OPEN = 1; };
  const snapshot = (documentID) => Response.json({ document_id: documentID, awareness: [] });
  globalThis.fetch = async (_url, options) => {
    if (options.method === "POST") {
      return new Response(null, { status: sendStatus });
    }
    return receiveRequests.length === 0 ? snapshot("demo") : receiveRequests.shift();
  };
  const client = new RelayAwarenessClient({ basePath: "/api/local/documents/demo", participantID: "observer", documentID: "demo" });
  const events = [];
  client.on("error", (_error, details) => events.push({ event: "error", ...details }));
  client.on("transport-recovered", (details) => events.push({ event: "recovered", ...details }));
  try {
    await client.connect();
    let completeOlderRead;
    receiveRequests = [
      new Promise((resolve) => { completeOlderRead = resolve; }),
      new Response(null, { status: 503 }),
    ];
    const olderRead = intervals.get(350)();
    await intervals.get(350)();
    assert.deepEqual(events, [{ event: "error", direction: "receive", operation: 2 }]);

    sendStatus = 403;
    await intervals.get(5000)();
    completeOlderRead(snapshot("demo"));
    await olderRead;
    assert.deepEqual(events.slice(1), [
      { event: "error", direction: "send", operation: 3 },
      { event: "recovered", direction: "receive", operation: 1 },
    ]);

    receiveRequests = [snapshot("other"), snapshot("demo")];
    await intervals.get(350)();
    assert.equal(events.length, 3);
    await intervals.get(350)();
    assert.deepEqual(events.at(-1), { event: "recovered", direction: "receive", operation: 5 });
    sendStatus = 200;
    await intervals.get(5000)();
    assert.deepEqual(events.at(-1), { event: "recovered", direction: "send", operation: 6 });
  } finally {
    client.disconnect();
    globalThis.window = originalWindow;
    globalThis.WebSocket = originalWebSocket;
    globalThis.fetch = originalFetch;
  }
});
