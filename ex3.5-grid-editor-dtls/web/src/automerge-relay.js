import * as Automerge from "@automerge/automerge";
import { bearerHeaders, canUseWebRTC, canUseWebSocket, isLiveConnectionOpen, openWebRTCChannel, preferredBrowserTransport, toWebSocketURL } from "./live-transport.js";

const AutomergeNext = Automerge.next;
const EMPTY_DOCUMENT_BYTES = base64ToBytes("hW9Kg8HDZmEAdQEQUDnUuZsuTLOKK6EtAqSUwAF91ThR16b5XY1P61eTHXkwnJNTicqZ35V+jMImBQWmigYBAgMCEwIjBkACVgIHFQkhAiMCNAFCAlYCgAECfwB/AX8Bf8660dIGfwB/B38HY29udGVudH8AfwEBfwR/AH8AAA==");

export class AutomergeRelayClient {
  constructor(options) {
    this.basePath = options.basePath;
    this.participantID = options.participantID;
    this.documentID = options.documentID;
    this.awareness = options.awareness;
    this.doc = ensureDocument(null);
    this.listeners = new Map();
    this.offset = 0;
    this.pollTimer = null;
    this.socket = null;
    this.seenEnvelopes = new Set();
    this.connected = false;
    // Intent: Keep each exact local change until the relay accepts it, even
    // when the current transport fails. The queue lives in this tab. Source: DI-mafan.
    this.pendingSyncChanges = [];
    this.syncInFlight = false;
    this.syncRecovering = false;
    this.syncRetryBlocked = false;
    this.syncReconciliation = null;
    this.snapshotRefreshPending = false;
    this.snapshotRefreshInFlight = false;
    this.transport = "polling";
    this.capabilities = options.capabilities || {};
    this.initialSyncReady = false;
    this.queuedUpdate = null;
  }

  on(event, callback) {
    if (!this.listeners.has(event)) {
      this.listeners.set(event, new Set());
    }
    this.listeners.get(event).add(callback);
  }

  emit(event, value) {
    this.listeners.get(event)?.forEach((callback) => callback(value));
  }

  getText() {
    return this.doc.content?.toString() || "";
  }

  get pendingChanges() {
    return this.pendingSyncChanges.length;
  }

  getReplicaCID() {
    return bytesToBase64(Automerge.save(this.doc)).slice(0, 16);
  }

  getReplicaBytes() {
    return Automerge.save(this.doc);
  }

  transportMode() {
    return this.transport;
  }

  primeFromRelayState(state) {
    if (!state?.snapshot_present || !state.replica_base64) {
      return false;
    }
    // Intent: Bootstrap the browser replica from the relay's current snapshot
    // before live websocket replay starts so an old local seed or empty startup
    // buffer cannot masquerade as the shared document. Source: DI-ramuv;
    // DI-lumek; DI-gafit
    this.setDoc(Automerge.load(base64ToBytes(state.replica_base64)));
    if (state.snapshot_offset && state.snapshot_offset > this.offset) {
      this.offset = state.snapshot_offset;
    }
    return true;
  }

  async connect() {
    this.emitStatus("connecting");
    this.initialSyncReady = false;
    this.queuedUpdate = null;
    const preferredTransport = preferredBrowserTransport();
    if (preferredTransport === "webrtc" && canUseWebRTC()) {
      await this.connectWebRTC();
      return;
    }
    if (preferredTransport !== "polling" && canUseWebSocket()) {
      await this.connectWebSocket();
      return;
    }
    this.transport = "polling";
    await this.poll();
    this.initialSyncReady = true;
    this.flushQueuedUpdate();
    this.emitStatus(this.pendingChanges > 0 ? "syncing" : "ready");
    this.pollTimer = window.setInterval(() => {
      this.poll().catch((error) => {
        this.connected = false;
        this.emitStatus("disconnected", error.message);
        this.emit("error", error);
      });
    }, 250);
  }

  // Intent: Give startup one explicit HTTP replay escape hatch when a browser
  // still opens with blank text even though the relay already reports shared
  // history, so private/incognito sessions are not forced to rely on perfect
  // websocket catch-up on first load. Source: DI-sulor
  async recoverFromRelayHistory(state) {
    const startOffset = this.getText() === "" ? 0 : (state?.snapshot_present && state?.snapshot_offset ? state.snapshot_offset : 0);
    if (startOffset === 0) {
      // Intent: Treat a blank startup snapshot as untrustworthy for offset
      // recovery so a stale empty snapshot cannot make private/incognito
      // browsers skip the real relay history forever. Source: DI-vobek
      this.setDoc(ensureDocument(null));
      this.offset = 0;
    }
    await this.fetchSyncFeed(startOffset);
  }

  disconnect() {
    if (this.pollTimer !== null) {
      window.clearInterval(this.pollTimer);
      this.pollTimer = null;
    }
    if (this.socket) {
      this.socket.close();
      this.socket = null;
    }
    this.connected = false;
    this.initialSyncReady = false;
    this.queuedUpdate = null;
    this.emitStatus("disconnected");
  }

  async connectWebSocket() {
    this.transport = "websocket";
    const url = toWebSocketURL(this.basePath, "sync-socket", { since: this.offset });
    await new Promise((resolve, reject) => {
      let settled = false;
      let socketWork = Promise.resolve();
      const socket = new WebSocket(url);
      this.socket = socket;
      socket.addEventListener("open", () => {
        this.connected = true;
        if (this.capabilities.sync) {
          socket.send(JSON.stringify({
            type: "auth",
            capability: this.capabilities.sync,
          }));
        }
      });
      socket.addEventListener("message", (event) => {
        // Intent: Process websocket sync frames in arrival order so browser
        // startup cannot mark the replica ready before earlier replay batches
        // are applied. Source: DI-gafit
        socketWork = socketWork.then(() => this.handleSocketMessage(event.data));
        socketWork
          .then(() => {
            if (!settled) {
              settled = true;
              resolve();
            }
          })
          .catch((error) => {
            if (!settled) {
              settled = true;
              reject(error);
              return;
            }
            this.emitStatus("error", error.message);
            this.emit("error", error);
          });
      });
      socket.addEventListener("error", () => {
        const error = new Error("sync websocket failed");
        if (!settled) {
          settled = true;
          reject(error);
          return;
        }
        this.connected = false;
        this.emitStatus("error", error.message);
        this.emit("error", error);
      });
      socket.addEventListener("close", () => {
        this.connected = false;
        this.socket = null;
        this.syncRecovering = true;
        this.emitStatus("disconnected", "sync websocket closed");
      });
    });
    this.emitStatus(this.pendingChanges > 0 ? "syncing" : "ready");
  }

  async connectWebRTC() {
    this.transport = "webrtc";
    const live = await openWebRTCChannel(this.basePath, "sync", { since: this.offset }, this.capabilities.sync);
    const socket = live.channel;
    this.socket = socket;
    let settled = false;
    let socketWork = Promise.resolve();
    const ready = new Promise((resolve, reject) => {
      socket.addEventListener("message", (event) => {
        socketWork = socketWork.then(() => this.handleSocketMessage(event.data));
        socketWork.then(() => {
          if (!settled) {
            settled = true;
            resolve();
          }
        }).catch((error) => {
          if (!settled) {
            settled = true;
            reject(error);
            return;
          }
          this.emitStatus("error", error.message);
          this.emit("error", error);
        });
      });
      socket.addEventListener("error", () => reject(new Error("sync webrtc channel failed")));
      socket.addEventListener("close", () => {
        this.connected = false;
        this.socket = null;
        this.syncRecovering = true;
        this.emitStatus("disconnected", "sync webrtc channel closed");
      });
    });
    await live.ready;
    this.connected = true;
    const receivedSyncReady = await Promise.race([
      ready.then(() => true),
      new Promise((resolve) => window.setTimeout(() => resolve(false), 1500)),
    ]);
    if (!receivedSyncReady) {
      // Intent: An open browser DataChannel is usable even if a delayed node
      // misses its advisory sync-ready control frame. Continue startup and let
      // signed local-feed reconciliation recover direct-DTLS peer envelopes.
      // Source: DI-pirov.
      this.initialSyncReady = true;
      this.flushQueuedUpdate();
    }
    this.emitStatus(this.pendingChanges > 0 ? "syncing" : "ready");
  }

  async poll() {
    await this.reconcile();
  }

  async reconcile() {
    // Intent: A browser DataChannel is the primary local embodiment path, but
    // a direct-DTLS node can ingest a peer envelope after that channel's last
    // push. Replay the node's signed local feed from the browser cursor so a
    // missed push cannot leave a visible editor permanently stale. Source: DI-pirov.
    if (!this.syncReconciliation) {
      // Intent: Reconcile acceptance before retrying an ambiguous submission.
      // Share that work across overlapping refresh ticks. Source: DI-mafan.
      this.syncReconciliation = this.fetchSyncFeed(this.offset).then(async () => {
        if (!this.syncRetryBlocked) {
          this.emitStatus(this.pendingChanges > 0 ? "syncing" : "ready");
          await this.drainPendingSyncChanges(true);
        }
      }).finally(() => {
        this.syncReconciliation = null;
      });
    }
    await this.syncReconciliation;
  }

  async fetchSyncFeed(startOffset) {
    // Intent: Drain bounded relay pages until caught up so late joiners do not
    // silently skip older changes when the server applies feed-size limits.
    // Source: DI-rabod
    let cursor = startOffset;
    while (true) {
      // Intent: Recovery reads for hosted drafts use the same document
      // capability as the live transport. Source: DI-mukuf.
      const response = await fetch(`${this.basePath}/sync?since=${cursor}&limit=256`, {
        headers: bearerHeaders(this.capabilities.sync),
      });
      if (!response.ok) {
        if (response.status === 401 || response.status === 403) {
          this.syncRetryBlocked = true;
        }
        throw new Error(`sync GET failed: ${response.status}`);
      }
      this.connected = true;
      const payload = await response.json();
      for (const record of payload.messages || []) {
        this.seenEnvelopes.add(record.envelope_cid);
        // Intent: Skip a matched local change already in this replica. Replay
        // other accepted changes even for this participant because a reopened
        // tab may have loaded an older snapshot. Source: DI-mafan; DI-ramuv; DI-zegov.
        if (this.acknowledgeSyncChange(record)) {
          continue;
        }
        if (record.recipient_id && record.recipient_id !== this.participantID) {
          continue;
        }
        await this.receive(record);
      }
      const nextOffset = payload.next_offset || cursor;
      if (nextOffset <= cursor) {
        break;
      }
      cursor = nextOffset;
      if ((payload.messages || []).length < 256) {
        break;
      }
    }
    if (cursor > this.offset) {
      this.offset = cursor;
    }
  }

  observePeers(_peers) {}

  applyLocalUpdate(update) {
    if (!this.initialSyncReady) {
      // Intent: Keep browser-side local edits from overwriting relay content
      // with an empty startup buffer before the initial sync catch-up has
      // completed. Source: DI-gafit
      this.queuedUpdate = update;
      return;
    }
    const nextDoc = Automerge.change(Automerge.clone(this.doc), (draft) => {
      update.changes.iterChanges((fromA, toA, _fromB, _toB, inserted) => {
        const deleteCount = toA - fromA;
        const insertText = inserted.toString();
        AutomergeNext.splice(draft, ["content"], fromA, deleteCount, insertText);
      });
    });
    // Intent: Publish durable Automerge change packets so relay history is
    // replayable for late joiners instead of depending on per-peer sync
    // sessions. Source: DI-zegov; DI-larok
    this.setDoc(nextDoc);
    const change = Automerge.getLastLocalChange(nextDoc);
    if (change) {
      this.pendingSyncChanges.push({ messageBase64: bytesToBase64(change), retryAt: 0 });
      this.emitStatus("unsynced");
      void this.drainPendingSyncChanges();
    }
  }

  flushQueuedUpdate() {
    if (!this.initialSyncReady || this.queuedUpdate === null) {
      return;
    }
    const update = this.queuedUpdate;
    this.queuedUpdate = null;
    this.applyLocalUpdate(update);
  }

  replaceText(text) {
    const previous = this.getText();
    if (text === previous) {
      return;
    }
    const prefix = commonPrefix(previous, text);
    const suffix = commonSuffix(previous, text, prefix);
    const deleteCount = previous.length - prefix - suffix;
    const insertText = text.slice(prefix, text.length - suffix);
    this.applyLocalUpdate({
      changes: {
        iterChanges(callback) {
          callback(prefix, prefix + deleteCount, 0, 0, {
            toString() {
              return insertText;
            },
          });
        },
      },
    });
  }

  // Intent: Construct the exact local Automerge change carried by one atomic
  // restore promise without mutating this replica before relay acceptance.
  // Source: DI-tibum; DI-nogat
  buildReplacementChange(text) {
    const previous = this.getText();
    const prefix = commonPrefix(previous, text);
    const suffix = commonSuffix(previous, text, prefix);
    const deleteCount = previous.length - prefix - suffix;
    const insertText = text.slice(prefix, text.length - suffix);
    const nextDoc = Automerge.change(Automerge.clone(this.doc), (draft) => {
      AutomergeNext.splice(draft, ["content"], prefix, deleteCount, insertText);
    });
    const change = Automerge.getLastLocalChange(nextDoc);
    if (!change) {
      throw new Error("restore did not produce a CRDT change");
    }
    return bytesToBase64(change);
  }

  requestSnapshotRefresh() {
    this.snapshotRefreshPending = true;
  }

  async flushSnapshotRefresh(relayState) {
    if (!this.snapshotRefreshPending || this.snapshotRefreshInFlight || !this.initialSyncReady ||
        !this.connected || this.pendingChanges > 0 || this.syncInFlight || this.syncRetryBlocked || this.getText() === "") {
      return;
    }
    this.snapshotRefreshInFlight = true;
    this.snapshotRefreshPending = false;
    let saved = false;
    try {
      // Intent: Rebuild a verified accepted prefix from the relay snapshot and
      // feed, even after recovery. A visible replica can contain unaccepted
      // local edits or be missing accepted changes. Source: DI-mafan; DI-tonad.
      let replica = relayState.snapshot_present
        ? Automerge.load(base64ToBytes(relayState.replica_base64))
        : ensureDocument(null);
      let appliedCursor = relayState.snapshot_present ? (relayState.snapshot_offset ?? 0) : 0;
      const acceptedHashes = [];
      while (true) {
        const response = await fetch(`${this.basePath}/sync?since=${appliedCursor}&limit=256`, {
          headers: bearerHeaders(this.capabilities.sync),
        });
        if (!response.ok) {
          throw new Error(`snapshot feed read failed: ${response.status}`);
        }
        const { messages, next_offset: nextCursor } = await response.json();
        if (!Number.isSafeInteger(nextCursor) || nextCursor < appliedCursor ||
            (messages.length > 0 && nextCursor === appliedCursor)) {
          throw new Error("invalid snapshot feed cursor");
        }
        const changes = [];
        for (const record of messages) {
          if (record.recipient_id && record.recipient_id !== this.participantID) {
            return;
          }
          const change = base64ToBytes(record.message_base64);
          changes.push(change);
          acceptedHashes.push(Automerge.decodeChange(change).hash);
        }
        [replica] = Automerge.applyChanges(replica, changes);
        appliedCursor = nextCursor;
        if (messages.length < 256) {
          break;
        }
      }
      if (!this.connected || !this.initialSyncReady || this.pendingChanges > 0 || this.syncInFlight || this.syncRetryBlocked ||
          Automerge.getMissingDeps(replica, acceptedHashes).length > 0 ||
          JSON.stringify(Automerge.getHeads(replica).sort()) !== JSON.stringify(Automerge.getHeads(this.doc).sort())) {
        return;
      }
      // Intent: Refresh a late joiner's older snapshot after accepted peer
      // changes reach the local replica. Keep its replay cursor attached to
      // the reconstructed prefix, including when another edit arrives during
      // the save. Source: DI-ribaf; DI-pirov; DI-tonad.
      if (relayState.snapshot_present && acceptedHashes.length === 0) {
        saved = true;
        return;
      }
      const response = await this.publishSnapshot(appliedCursor, replica);
      saved = response.ok;
      if (!saved && response.status !== 409) {
        throw new Error(`snapshot POST failed: ${response.status}`);
      }
    } finally {
      this.snapshotRefreshInFlight = false;
      this.snapshotRefreshPending ||= !saved;
    }
  }

  async publishSnapshot(appliedCursor, replica) {
    return fetch(`${this.basePath}/snapshot`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...bearerHeaders(this.capabilities.sync),
      },
      body: JSON.stringify({
        participant_id: this.participantID,
        text_base64: bytesToBase64(new TextEncoder().encode(replica.content?.toString() || "")),
        replica_base64: bytesToBase64(Automerge.save(replica)),
        applied_cursor: appliedCursor,
      }),
    });
  }

  async receive(record) {
    const previous = Automerge.clone(this.doc);
    const [nextDoc] = Automerge.applyChanges(previous, [base64ToBytes(record.message_base64)]);
    if (!Automerge.equals(previous, nextDoc)) {
      this.setDoc(nextDoc);
      this.emit("document", this.getText());
    }
  }

  acknowledgeSyncChange(record) {
    const pending = this.pendingSyncChanges[0];
    if (!pending || record?.participant_id !== this.participantID || record.recipient_id ||
        !record.envelope_cid || record.message_base64 !== pending.messageBase64) {
      return false;
    }
    this.pendingSyncChanges.shift();
    this.emitStatus(this.pendingChanges > 0 ? "syncing" : "ready");
    return true;
  }

  async drainPendingSyncChanges(feedChecked = false) {
    const pending = this.pendingSyncChanges[0];
    if (!pending || !this.initialSyncReady || this.syncInFlight || this.syncRetryBlocked) {
      return;
    }
    const live = isLiveConnectionOpen(this.socket);
    const recovery = this.syncRecovering || pending.retryAt !== 0 || (!live && this.transport !== "polling");
    if (recovery && (!feedChecked || Date.now() < pending.retryAt)) {
      return;
    }
    // Intent: Serialize local changes until acceptance. When live delivery is
    // uncertain, retry through HTTP after a feed check. Source: DI-mafan.
    this.syncRecovering = recovery;
    this.syncInFlight = true;
    pending.retryAt = Date.now() + 1500;
    try {
      const record = await this.postChange(pending.messageBase64, recovery);
      if (record && this.pendingSyncChanges[0] === pending && !this.acknowledgeSyncChange(record)) {
        throw new Error("sync response did not acknowledge the pending change");
      }
    } catch (error) {
      // Intent: Surface relay write failures while retaining the edit for
      // reconciliation or a valid retry. Source: DI-rabod; DI-mafan.
      this.syncRecovering = true;
      this.emitStatus("error", error.message);
      this.emit("error", error);
    } finally {
      this.syncInFlight = false;
    }
    if (this.pendingSyncChanges[0] !== pending) {
      await this.drainPendingSyncChanges();
    }
  }

  async postChange(messageBase64, recovery) {
    const payload = {
      participant_id: this.participantID,
      recipient_id: "",
      message_base64: messageBase64,
      embodiment: "browser",
    };
    // Intent: Recovery only submits change bytes. Ordinary sends cannot
    // publish a replica containing later queued edits. Source: DI-mafan.
    if (!recovery && this.pendingChanges === 1) {
      payload.text_base64 = bytesToBase64(new TextEncoder().encode(this.getText()));
      payload.replica_base64 = bytesToBase64(this.getReplicaBytes());
    }
    if (!recovery && isLiveConnectionOpen(this.socket)) {
      this.socket.send(JSON.stringify({ type: "post-sync", ...payload }));
      return null;
    }
    const response = await fetch(`${this.basePath}/sync`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...bearerHeaders(this.capabilities.sync),
      },
      body: JSON.stringify(payload),
      signal: AbortSignal.timeout(5000),
    });
    if (!response.ok) {
      // Intent: Surface rejected relay writes to the browser UI instead of
      // failing silently after a local editor update. Source: DI-rabod
      if (response.status === 401 || response.status === 403) {
        this.syncRetryBlocked = true;
      }
      throw new Error(`sync POST failed: ${response.status}`);
    }
    return response.json();
  }

  setDoc(nextDoc) {
    this.doc = ensureDocument(nextDoc);
  }

  async handleSocketMessage(raw) {
    const message = JSON.parse(raw);
    if (message.type === "sync-feed") {
      for (const record of message.messages || []) {
        this.seenEnvelopes.add(record.envelope_cid);
        if (this.acknowledgeSyncChange(record)) {
          continue;
        }
        if (record.recipient_id && record.recipient_id !== this.participantID) {
          continue;
        }
        await this.receive(record);
      }
      const nextOffset = message.next_offset || this.offset;
      if (nextOffset > this.offset) {
        this.offset = nextOffset;
      }
      this.emitStatus(this.pendingChanges > 0 ? "syncing" : "ready");
      void this.drainPendingSyncChanges();
      return;
    }
    if (message.type === "sync-posted") {
      if (this.acknowledgeSyncChange(message.record)) {
        void this.drainPendingSyncChanges();
      }
      return;
    }
    if (message.type === "sync-ready") {
      const nextOffset = message.next_offset || this.offset;
      if (nextOffset > this.offset) {
        this.offset = nextOffset;
      }
      this.initialSyncReady = true;
      this.flushQueuedUpdate();
      this.emitStatus(this.pendingChanges > 0 ? "syncing" : "ready");
      return;
    }
    if (message.type === "error") {
      throw new Error(message.message || "sync websocket error");
    }
  }

  emitStatus(phase, message = "") {
    this.emit("status", {
      connected: this.connected,
      pendingChanges: this.pendingChanges,
      phase,
      message,
    });
  }
}

function ensureDocument(doc) {
  if (doc?.content !== undefined) {
    return doc;
  }
  // Intent: Give every replica the same canonical serialized Automerge base,
  // including the same initial actor/object identities, so relayed change
  // packets replay identically across browser and Neovim embodiments.
  // Source: DI-zegov; DI-larok
  return Automerge.load(EMPTY_DOCUMENT_BYTES);
}

function bytesToBase64(bytes) {
  let text = "";
  bytes.forEach((value) => {
    text += String.fromCharCode(value);
  });
  return window.btoa(text);
}

function base64ToBytes(value) {
  return Uint8Array.from(window.atob(value), (char) => char.charCodeAt(0));
}

function commonPrefix(left, right) {
  const size = Math.min(left.length, right.length);
  let index = 0;
  while (index < size && left[index] === right[index]) {
    index += 1;
  }
  return index;
}

function commonSuffix(left, right, prefix) {
  const leftRemain = left.length - prefix;
  const rightRemain = right.length - prefix;
  const size = Math.min(leftRemain, rightRemain);
  let index = 0;
  while (index < size && left[left.length - 1 - index] === right[right.length - 1 - index]) {
    index += 1;
  }
  return index;
}
