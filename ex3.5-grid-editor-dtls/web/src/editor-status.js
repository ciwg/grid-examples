// Intent: Resolve main status from active blockers before displaying replica
// agreement. A matching observation cannot make an unhealthy relay ready.
// Source: DI-donoh.
export function resolveEditorStatus({ relayStatus, transportError, pendingChanges, peerDelivery, replicasDiverged }) {
  const { phase, connected, message } = relayStatus;
  if (phase === "disconnected" || (phase === "ready" && connected !== true)) {
    return { phase: "disconnected", text: message || "relay disconnected", autosave: "auto-save paused" };
  }
  if (transportError || phase === "error") {
    return { phase: "error", text: transportError || message || "sync error", autosave: "auto-save error" };
  }
  if (phase === "syncing") {
    return { phase: "syncing", text: "syncing…", autosave: "auto-save syncing" };
  }
  if (phase === "unsynced" || pendingChanges > 0) {
    return { phase: "unsynced", text: "unsynced local changes", autosave: "auto-save pending" };
  }
  if (phase !== "ready") {
    return { phase: "connecting", text: "connecting…", autosave: "auto-save connecting" };
  }
  const blocked = peerDelivery.filter((peer) => Number(peer.failed || 0) > 0);
  if (blocked.length > 0) {
    const pending = blocked.reduce((total, peer) => total + Number(peer.pending || 0), 0);
    // Intent: Never present a direct-DTLS session as ready while its durable
    // peer queue still has failed envelopes awaiting retry. Source: DI-pirov.
    return { phase: "error", text: "direct DTLS retry: " + pending + " pending", autosave: "peer delivery pending" };
  }
  if (replicasDiverged) {
    return { phase: "error", text: "not converged", autosave: "peer replica differs" };
  }
  return { phase: "ready", text: "ready", autosave: "auto-save synced" };
}
