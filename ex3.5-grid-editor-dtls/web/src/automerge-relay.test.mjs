import test from "node:test";
import assert from "node:assert/strict";
import * as Automerge from "@automerge/automerge";

if (!globalThis.window) {
  globalThis.window = globalThis;
}
if (!globalThis.window.btoa) {
  globalThis.window.btoa = (value) => Buffer.from(value, "binary").toString("base64");
}
if (!globalThis.window.atob) {
  globalThis.window.atob = (value) => Buffer.from(value, "base64").toString("binary");
}

test("failed writes remain pending and drain in creation order after reconciliation", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const client = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "alice", documentID: "demo" });
  client.initialSyncReady = true;
  const requests = [];
  const feed = [];
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_url, init) => {
    if (init.method !== "POST") {
      return { ok: true, json: async () => ({ messages: feed, next_offset: feed.length }) };
    }
    const payload = JSON.parse(init.body);
    requests.push(payload);
    if (requests.length === 1) {
      throw new TypeError("network failed before append");
    }
    const record = { participant_id: payload.participant_id, message_base64: payload.message_base64, envelope_cid: `receipt-${requests.length}` };
    feed.push(record);
    return { ok: true, json: async () => record };
  };
  try {
    client.replaceText("first");
    await new Promise(setImmediate);
    client.replaceText("first and second");
    assert.equal(client.pendingChanges, 2);
    assert.equal(feed.length, 0);
    const [first, second] = client.pendingSyncChanges;
    assert.equal(client.acknowledgeSyncChange({ participant_id: "alice", message_base64: second.messageBase64, envelope_cid: "unrelated" }), false);
    first.retryAt = Date.now() - 1;
    await client.reconcile();
    await client.reconcile();
    assert.deepEqual(requests.map((request) => request.message_base64), [first.messageBase64, first.messageBase64, second.messageBase64]);
    assert.equal(client.pendingChanges, 0);
    for (const retry of requests.slice(1)) {
      assert.equal("replica_base64" in retry, false);
      assert.equal("text_base64" in retry, false);
    }
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("a matching feed receipt recovers a lost acknowledgment without a second send", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const client = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "alice", documentID: "demo" });
  client.initialSyncReady = true;
  let record;
  let writes = 0;
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_url, init) => {
    if (init.method === "POST") {
      writes++;
      const payload = JSON.parse(init.body);
      record = { participant_id: "alice", message_base64: payload.message_base64, envelope_cid: "first-receipt" };
      throw new TypeError("response lost after append");
    }
    return { ok: true, json: async () => ({ messages: [record], next_offset: 1 }) };
  };
  try {
    client.replaceText("already accepted");
    await new Promise(setImmediate);
    assert.equal(client.pendingChanges, 1);
    await client.reconcile();
    assert.equal(client.pendingChanges, 0);
    assert.equal(writes, 1);
    assert.equal(client.getText(), "already accepted");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("an expired grant pauses sends and preserves the pending edit", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const client = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "alice", documentID: "demo" });
  client.initialSyncReady = true;
  let writes = 0;
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async (_url, init) => {
    if (init.method === "POST") {
      writes++;
      return { ok: false, status: 403 };
    }
    return { ok: true, json: async () => ({ messages: [] }) };
  };
  try {
    client.replaceText("still pending");
    await new Promise(setImmediate);
    await client.reconcile();
    assert.equal(writes, 1);
    assert.equal(client.pendingChanges, 1);
    assert.equal(client.getText(), "still pending");
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("primeFromRelayState hydrates browser replica from relay snapshot", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const source = new AutomergeRelayClient({
    basePath: "/api/local/documents/demo",
    participantID: "browser-source",
    documentID: "demo",
    awareness: { on() {} },
    capabilities: {},
  });
  source.postChange = async () => {};
  source.initialSyncReady = true;
  source.replaceText("# Live Demo Script\n\nShared manual");
  await Promise.resolve();

  const target = new AutomergeRelayClient({
    basePath: "/api/local/documents/demo",
    participantID: "browser-target",
    documentID: "demo",
    awareness: { on() {} },
    capabilities: {},
  });
  const replicaBase64 = Buffer.from(source.getReplicaBytes()).toString("base64");
  const didPrime = target.primeFromRelayState({
    snapshot_present: true,
    replica_base64: replicaBase64,
    snapshot_offset: 42,
  });

  assert.equal(didPrime, true);
  assert.equal(target.getText(), "# Live Demo Script\n\nShared manual");
  assert.equal(target.offset, 42);
});

test("buildReplacementChange produces a replayable restore change without mutating the source", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const source = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "a", documentID: "demo", awareness: { on() {} }, capabilities: {} });
  source.postChange = async () => {};
  source.initialSyncReady = true;
  source.replaceText("before");
  await Promise.resolve();
  const changeBase64 = source.buildReplacementChange("after");
  assert.equal(source.getText(), "before");
  const target = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "b", documentID: "demo", awareness: { on() {} }, capabilities: {} });
  await target.receive({ message_base64: Buffer.from(Automerge.getLastLocalChange(source.doc)).toString("base64") });
  await target.receive({ message_base64: changeBase64 });
  assert.equal(target.getText(), "after");
});

test("recoverFromRelayHistory replays sync feed when startup stayed empty", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const source = new AutomergeRelayClient({
    basePath: "/api/local/documents/demo",
    participantID: "browser-source",
    documentID: "demo",
    awareness: { on() {} },
    capabilities: {},
  });
  source.postChange = async () => {};
  source.initialSyncReady = true;
  source.replaceText("# Live Demo Script\n\nRecovered over HTTP fallback");
  await Promise.resolve();

  const record = {
    participant_id: "browser-source",
    recipient_id: "",
    envelope_cid: "cid-1",
    message_base64: Buffer.from(Automerge.getLastLocalChange(source.doc)).toString("base64"),
  };

  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => ({
    ok: true,
    async json() {
      return {
        document_id: "demo",
        messages: [record],
        next_offset: 1,
      };
    },
  });

  try {
    const target = new AutomergeRelayClient({
      basePath: "/api/local/documents/demo",
      participantID: "browser-target",
      documentID: "demo",
      awareness: { on() {} },
      capabilities: {},
    });
    await target.recoverFromRelayHistory({ snapshot_present: false, message_count: 1 });
    assert.equal(target.getText(), "# Live Demo Script\n\nRecovered over HTTP fallback");
    assert.equal(target.offset, 1);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

test("reconcile replays a direct-node record that arrived after browser startup", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const source = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "framework", documentID: "demo", awareness: { on() {} }, capabilities: {} });
  source.postChange = async () => {};
  source.initialSyncReady = true;
  source.replaceText("direct node replay");
  await Promise.resolve();

  const record = {
    participant_id: "framework",
    recipient_id: "",
    envelope_cid: "direct-node-cid",
    message_base64: Buffer.from(Automerge.getLastLocalChange(source.doc)).toString("base64"),
  };
  const originalFetch = globalThis.fetch;
  globalThis.fetch = async () => ({
    ok: true,
    async json() {
      return { document_id: "demo", messages: [record], next_offset: 7 };
    },
  });
  try {
    const target = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "cdint", documentID: "demo", awareness: { on() {} }, capabilities: {} });
    await target.reconcile();
    assert.equal(target.getText(), "direct node replay");
    assert.equal(target.offset, 7);
  } finally {
    globalThis.fetch = originalFetch;
  }
});

for (const name of [
  "retains a deferred snapshot refresh until catch-up and local acceptance",
  "retries a conflicted snapshot after reconciling without dropping its cursor",
  "retains a newer refresh while a publication is in flight",
]) {
  test(name, async () => {
    const { AutomergeRelayClient } = await import("./automerge-relay.js");
    const client = new AutomergeRelayClient({ basePath: "/api/local/documents/demo", participantID: "alice", documentID: "demo" });
    const makeChange = (doc, text) => Automerge.change(Automerge.clone(doc), (draft) => {
      Automerge.next.splice(draft, ["content"], 0, doc.content.toString().length, text);
    });
    const encode = (bytes) => Buffer.from(bytes).toString("base64");
    const original = makeChange(client.doc, "original");
    const relayState = { snapshot_present: true, replica_base64: encode(Automerge.save(original)), snapshot_offset: 1 };
    const first = makeChange(original, "first accepted");
    const second = makeChange(first, "second accepted");
    const record = (doc, offset, participant_id = "bob") => ({
      participant_id, offset, envelope_cid: `accepted-${offset}`, message_base64: encode(Automerge.getLastLocalChange(doc)),
    });
    const messages = [record(first, 1)];
    const posts = [];
    const originalFetch = globalThis.fetch;
    const posting = Promise.withResolvers();
    const release = Promise.withResolvers();
    let postStatus = 200;
    let holdPublication = false;
    globalThis.fetch = async (_url, init) => {
      if (init.method === "POST") {
        posts.push(JSON.parse(init.body));
        if (holdPublication) {
          posting.resolve();
          await release.promise;
        }
        return { ok: postStatus === 200, status: postStatus };
      }
      return { ok: true, json: async () => ({ messages: [...messages], next_offset: messages.at(-1).offset + 1 }) };
    };
    try {
      client.connected = true;
      client.primeFromRelayState(relayState);
      await client.receive(messages[0]);
      client.requestSnapshotRefresh();
      if (name.startsWith("retains a deferred")) {
        await client.flushSnapshotRefresh(relayState);
        assert.equal(posts.length, 0);
        assert.equal(client.snapshotRefreshPending, true);
        client.initialSyncReady = true;
        client.postChange = async () => null;
        client.replaceText("local accepted");
        await new Promise(setImmediate);
        await client.flushSnapshotRefresh(relayState);
        assert.equal(posts.length, 0);
        const localRecord = record(client.doc, 2, "alice");
        messages.push(localRecord);
        assert.equal(client.acknowledgeSyncChange(localRecord), true);
        await client.flushSnapshotRefresh(relayState);
        assert.equal(posts.length, 1);
        assert.equal(posts[0].applied_cursor, 3);
        assert.equal(Buffer.from(posts[0].text_base64, "base64").toString(), "local accepted");
      } else if (name.startsWith("retries")) {
        client.initialSyncReady = true;
        postStatus = 409;
        await client.flushSnapshotRefresh(relayState);
        assert.equal(client.snapshotRefreshPending, true);
        messages.push(record(second, 2));
        await client.receive(messages[1]);
        postStatus = 400;
        await assert.rejects(client.flushSnapshotRefresh(relayState), /snapshot POST failed: 400/);
        assert.equal(client.snapshotRefreshPending, true);
        assert.deepEqual(posts.map((post) => post.applied_cursor), [2, 3]);
        postStatus = 200;
        await client.flushSnapshotRefresh(relayState);
        assert.deepEqual(posts.map((post) => post.applied_cursor), [2, 3, 3]);
        assert.equal(Buffer.from(posts.at(-1).text_base64, "base64").toString(), "second accepted");
      } else {
        client.initialSyncReady = true;
        holdPublication = true;
        const inFlight = client.flushSnapshotRefresh(relayState);
        await posting.promise;
        messages.push(record(second, 2));
        await client.receive(messages[1]);
        client.requestSnapshotRefresh();
        await client.flushSnapshotRefresh(relayState);
        assert.equal(posts.length, 1);
        release.resolve();
        await inFlight;
        assert.equal(client.snapshotRefreshPending, true);
        holdPublication = false;
        await client.flushSnapshotRefresh(relayState);
        assert.deepEqual(posts.map((post) => post.applied_cursor), [2, 3]);
      }
      assert.equal(client.snapshotRefreshPending, false);
    } finally {
      release.resolve();
      globalThis.fetch = originalFetch;
    }
  });
}

test("recoverFromRelayHistory replays from offset zero when a primed snapshot is blank", async () => {
  const { AutomergeRelayClient } = await import("./automerge-relay.js");
  const source = new AutomergeRelayClient({
    basePath: "/api/local/documents/demo",
    participantID: "browser-source",
    documentID: "demo",
    awareness: { on() {} },
    capabilities: {},
  });
  source.postChange = async () => {};
  source.initialSyncReady = true;
  source.replaceText("# Live Demo Script\n\nRecovered after stale snapshot");
  await Promise.resolve();

  const record = {
    participant_id: "browser-source",
    recipient_id: "",
    envelope_cid: "cid-stale",
    message_base64: Buffer.from(Automerge.getLastLocalChange(source.doc)).toString("base64"),
  };

  const originalFetch = globalThis.fetch;
  const seenQueries = [];
  globalThis.fetch = async (url) => {
    const parsed = new URL(url, "http://example.test");
    seenQueries.push(parsed.searchParams.get("since"));
    return {
      ok: true,
      async json() {
        return {
          document_id: "demo",
          messages: [record],
          next_offset: 1,
        };
      },
    };
  };

  try {
    const target = new AutomergeRelayClient({
      basePath: "/api/local/documents/demo",
      participantID: "browser-target",
      documentID: "demo",
      awareness: { on() {} },
      capabilities: {},
    });
    const blankReplicaBase64 = Buffer.from(target.getReplicaBytes()).toString("base64");
    target.primeFromRelayState({
      snapshot_present: true,
      replica_base64: blankReplicaBase64,
      snapshot_offset: 99,
    });
    await target.recoverFromRelayHistory({ snapshot_present: true, snapshot_offset: 99, message_count: 1 });
    assert.deepEqual(seenQueries, ["0"]);
    assert.equal(target.getText(), "# Live Demo Script\n\nRecovered after stale snapshot");
    assert.equal(target.offset, 1);
  } finally {
    globalThis.fetch = originalFetch;
  }
});
