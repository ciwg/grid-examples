import test from "node:test";
import assert from "node:assert/strict";

import { consumeBrowserHandoff } from "./live-transport.js";

test("browser handoff exchange sends only opaque handoff data and does not touch storage", async () => {
  const bootstrap = "datatracker-bootstrap-secret";
  const originalWindow = globalThis.window;
  const originalFetch = globalThis.fetch;
  const storageWrites = [];
  globalThis.window = {
    location: { origin: "https://editor.example" },
    localStorage: { setItem(...args) { storageWrites.push(args); } },
    sessionStorage: { setItem(...args) { storageWrites.push(args); } },
  };
  globalThis.fetch = async (url, options) => {
    assert.equal(url, "https://editor.example/api/local/documents/minutes/browser-handoff");
    assert.equal(options.headers["X-Grid-Access-Token"], undefined);
    assert.equal(options.headers.Authorization, undefined);
    assert.equal(JSON.stringify(options).includes(bootstrap), false);
    assert.deepEqual(JSON.parse(options.body), { handoff: "opaque-once", participant_id: "datatracker-alice" });
    return { ok: true, json: async () => ({ document_id: "minutes", participant_id: "datatracker-alice", capabilities: {} }) };
  };
  try {
    const session = await consumeBrowserHandoff("/api/local/documents/minutes", "datatracker-alice", "opaque-once");
    assert.equal(session.document_id, "minutes");
    assert.deepEqual(storageWrites, []);
  } finally {
    globalThis.window = originalWindow;
    globalThis.fetch = originalFetch;
  }
});
