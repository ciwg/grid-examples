import { bearerHeaders, canUseWebRTC, canUseWebSocket, isLiveConnectionOpen, openWebRTCChannel, preferredBrowserTransport, toWebSocketURL } from "./live-transport.js";

export class RelayAwarenessClient {
  constructor(options) {
    this.basePath = options.basePath;
    this.participantID = options.participantID;
    this.documentID = options.documentID;
    this.user = {
      name: options.displayName,
      color: options.color,
    };
    this.selection = { anchor: 0, head: 0 };
    this.typing = false;
    this.replicaCID = "";
    this.remoteStates = new Map();
    this.listeners = new Map();
    this.pollTimer = null;
    this.heartbeatTimer = null;
    this.socket = null;
    this.transport = "polling";
    this.transportOperation = 0;
    this.capabilities = options.capabilities || {};
  }

  on(event, callback) {
    if (!this.listeners.has(event)) {
      this.listeners.set(event, new Set());
    }
    this.listeners.get(event).add(callback);
  }

  off(event, callback) {
    this.listeners.get(event)?.delete(callback);
  }

  emit(event, value, details) {
    this.listeners.get(event)?.forEach((callback) => callback(value, details));
  }

  async observeTransport(direction, perform) {
    // Intent: Order errors and confirmations by operation start so a late
    // success cannot clear a more recent failure. Source: DI-jofol.
    const operation = ++this.transportOperation;
    try {
      if (await perform()) {
        this.emit("transport-recovered", { direction, operation });
      }
    } catch (error) {
      this.emit("error", error, { direction, operation });
    }
  }

  getStates() {
    const states = new Map(this.remoteStates);
    states.set(this.participantID, {
      user: { ...this.user },
      selection: { ...this.selection },
      typing: this.typing,
      replicaCID: this.replicaCID,
      lastSeenAt: new Date().toISOString(),
    });
    return states;
  }

  transportMode() {
    return this.transport;
  }

  async connect() {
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
    await this.broadcast();
    await this.poll();
    this.startHeartbeat();
    this.pollTimer = window.setInterval(() => this.observeTransport("receive", () => this.poll()), 350);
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
    if (this.heartbeatTimer !== null) {
      window.clearInterval(this.heartbeatTimer);
      this.heartbeatTimer = null;
    }
  }

  async connectWebSocket() {
    this.transport = "websocket";
    const url = toWebSocketURL(this.basePath, "awareness-socket");
    await new Promise((resolve, reject) => {
      let settled = false;
      const socket = new WebSocket(url);
      this.socket = socket;
      socket.addEventListener("open", () => {
        if (this.capabilities.awareness) {
          socket.send(JSON.stringify({
            type: "auth",
            capability: this.capabilities.awareness,
          }));
        }
        // Intent: A freshly created document has no prior awareness state, so
        // opening its editor must not wait for a remote snapshot before the
        // document-sync connection can start. Source: DI-gafit.
        Promise.resolve(this.broadcast()).then(() => {
          if (!settled) {
            settled = true;
            resolve();
          }
        }).catch((error) => {
          if (!settled) {
            settled = true;
            reject(error);
          }
        });
      });
      socket.addEventListener("message", (event) => {
        if (this.socket !== socket) {
          return;
        }
        try {
          this.handleSocketMessage(event.data, settled);
          if (!settled) {
            settled = true;
            resolve();
          }
        } catch (error) {
          if (!settled) {
            settled = true;
            reject(error);
            return;
          }
        }
      });
      socket.addEventListener("error", () => {
        if (this.socket !== socket) {
          return;
        }
        const error = new Error("awareness websocket failed");
        if (!settled) {
          settled = true;
          reject(error);
          return;
        }
        this.emit("error", error, { direction: "receive", operation: ++this.transportOperation });
      });
      socket.addEventListener("close", () => {
        if (this.socket === socket) {
          this.socket = null;
        }
      });
    });
    this.startHeartbeat();
  }

  async connectWebRTC() {
    this.transport = "webrtc";
    const live = await openWebRTCChannel(this.basePath, "awareness", {}, this.capabilities.awareness);
    const socket = live.channel;
    this.socket = socket;
    const ready = new Promise((resolve, reject) => {
      let settled = false;
      socket.addEventListener("message", (event) => {
        if (this.socket !== socket) {
          return;
        }
        try {
          this.handleSocketMessage(event.data, settled);
          settled = true;
          resolve();
        } catch (error) {
          reject(error);
        }
      });
      socket.addEventListener("error", () => {
        if (this.socket !== socket) {
          return;
        }
        const error = new Error("awareness webrtc channel failed");
        if (!settled) {
          reject(error);
          return;
        }
        this.emit("error", error, { direction: "receive", operation: ++this.transportOperation });
      });
      socket.addEventListener("close", () => {
        if (this.socket === socket) {
          this.socket = null;
        }
      });
    });
    await live.ready;
    await this.broadcast();
    await ready;
    this.startHeartbeat();
  }

  async poll() {
    // Intent: Hosted presence polls need the same document-scoped permission
    // as the live presence transport. Source: DI-mukuf.
    const response = await fetch(`${this.basePath}/awareness`, {
      headers: bearerHeaders(this.capabilities.awareness),
    });
    if (!response.ok) {
      throw new Error(`awareness GET failed: ${response.status}`);
    }
    const payload = await response.json();
    this.remoteStates.clear();
    for (const peer of payload.awareness || []) {
      this.remoteStates.set(peer.participant_id, {
        user: {
          name: peer.display_name || peer.author,
          color: peer.color || "#999999",
        },
        selection: {
          anchor: peer.cursor || 0,
          head: peer.head || peer.cursor || 0,
        },
        typing: Boolean(peer.typing),
        lastSeenAt: peer.last_seen_at || null,
        embodiment: peer.embodiment || "",
        replicaCID: peer.replica_cid || "",
      });
    }
    this.emit("change");
    return payload.document_id === this.documentID && Array.isArray(payload.awareness);
  }

  async broadcast() {
    if (isLiveConnectionOpen(this.socket)) {
      this.socket.send(JSON.stringify({
        type: "post-awareness",
        participant_id: this.participantID,
        cursor: this.selection.anchor,
        head: this.selection.head,
        typing: this.typing,
        display_name: this.user.name,
        color: this.user.color,
        embodiment: "browser",
        replica_cid: this.replicaCID,
      }));
      return;
    }
    if (this.transport === "webrtc") {
      return;
    }
    // Intent: Keep awareness rooted in the old collab-awareness state shape
    // while swapping the transport to the new relay HTTP surface. Source:
    // DI-zegov
    const response = await fetch(`${this.basePath}/awareness`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...bearerHeaders(this.capabilities.awareness),
      },
      body: JSON.stringify({
        participant_id: this.participantID,
        cursor: this.selection.anchor,
        head: this.selection.head,
        typing: this.typing,
        display_name: this.user.name,
        color: this.user.color,
        embodiment: "browser",
        replica_cid: this.replicaCID,
      }),
    });
    if (!response.ok) {
      // Intent: Make rejected awareness writes visible to the browser instead
      // of leaving users with stale peer labels or cursor state. Source:
      // DI-rabod
      throw new Error(`awareness POST failed: ${response.status}`);
    }
    return true;
  }

  startHeartbeat() {
    if (this.heartbeatTimer !== null) {
      window.clearInterval(this.heartbeatTimer);
    }
    // Intent: Refresh active browser presence periodically so current
    // collaborators remain visible while abandoned sessions age out quickly.
    // Source: DI-gafit
    this.heartbeatTimer = window.setInterval(() => this.observeTransport("send", () => this.broadcast()), 5000);
  }

  updateSelection(anchor, head) {
    this.selection = { anchor, head };
    void this.observeTransport("send", () => this.broadcast());
    this.emit("change");
  }

  updateCursor(anchor) {
    this.updateSelection(anchor, anchor);
  }

  setTyping(typing) {
    this.typing = typing;
    void this.observeTransport("send", () => this.broadcast());
    this.emit("change");
  }

  setName(name) {
    this.user.name = name;
    void this.observeTransport("send", () => this.broadcast());
    this.emit("change");
  }

  setColor(color) {
    this.user.color = color;
    void this.observeTransport("send", () => this.broadcast());
    this.emit("change");
  }

  setReplicaCID(replicaCID) {
    if (this.replicaCID === replicaCID) {
      return;
    }
    this.replicaCID = replicaCID;
    void this.observeTransport("send", () => this.broadcast());
    this.emit("change");
  }

  handleSocketMessage(raw, established) {
    const operation = ++this.transportOperation;
    let direction = "receive";
    try {
      const payload = JSON.parse(raw);
      if (payload.type === "error") {
        direction = "send";
        throw new Error(payload.message || "awareness websocket error");
      }
      if (payload.type === "awareness-state") {
        this.remoteStates.clear();
        for (const peer of payload.awareness || []) {
          this.remoteStates.set(peer.participant_id, {
            user: {
              name: peer.display_name || peer.author,
              color: peer.color || "#999999",
            },
            selection: {
              anchor: peer.cursor || 0,
              head: peer.head || peer.cursor || 0,
            },
            typing: Boolean(peer.typing),
            lastSeenAt: peer.last_seen_at || null,
            embodiment: peer.embodiment || "",
            replicaCID: peer.replica_cid || "",
          });
        }
        this.emit("change");
        // Intent: A peer snapshot confirms receive health only. Queuing a
        // socket send never confirms that the relay accepted it. Source: DI-jofol.
        if (established && payload.document_id === this.documentID && Array.isArray(payload.awareness)) {
          this.emit("transport-recovered", { direction, operation });
        }
      }
    } catch (error) {
      if (!established) {
        throw error;
      }
      this.emit("error", error, { direction, operation });
    }
  }
}
