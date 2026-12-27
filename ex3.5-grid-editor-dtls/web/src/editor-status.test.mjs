import assert from "node:assert/strict";
import { test } from "node:test";
import { resolveEditorStatus } from "./editor-status.js";

const connectedRelay = { phase: "ready", connected: true };
const failedDelivery = [{ failed: 2, pending: 5 }, { failed: 1, pending: 2 }, { failed: 0, pending: 4 }];
const healthyEditor = {
  relayStatus: connectedRelay,
  transportError: "",
  pendingChanges: 0,
  peerDelivery: [],
  replicasDiverged: false,
};

test("awareness changes retain the highest-priority active status", () => {
  const cases = [
    {
      input: {
        relayStatus: { phase: "disconnected", connected: false, message: "channel closed" },
        transportError: "sync failed",
        pendingChanges: 1,
        peerDelivery: failedDelivery,
      },
      expected: { phase: "disconnected", text: "channel closed", autosave: "auto-save paused" },
    },
    {
      input: { transportError: "sync failed", pendingChanges: 1, peerDelivery: failedDelivery },
      expected: { phase: "error", text: "sync failed", autosave: "auto-save error" },
    },
    {
      input: { relayStatus: { phase: "error", connected: false, message: "transport failed" } },
      expected: { phase: "error", text: "transport failed", autosave: "auto-save error" },
    },
    {
      input: { relayStatus: { phase: "unsynced", connected: true }, pendingChanges: 1, peerDelivery: failedDelivery },
      expected: { phase: "unsynced", text: "unsynced local changes", autosave: "auto-save pending" },
    },
    {
      input: { relayStatus: { phase: "syncing", connected: true }, pendingChanges: 1, peerDelivery: failedDelivery },
      expected: { phase: "syncing", text: "syncing…", autosave: "auto-save syncing" },
    },
    {
      input: { relayStatus: { phase: "connecting", connected: false }, pendingChanges: 1 },
      expected: { phase: "unsynced", text: "unsynced local changes", autosave: "auto-save pending" },
    },
    {
      input: { relayStatus: { phase: "connecting", connected: false }, peerDelivery: failedDelivery },
      expected: { phase: "connecting", text: "connecting…", autosave: "auto-save connecting" },
    },
    {
      input: { peerDelivery: failedDelivery },
      expected: { phase: "error", text: "direct DTLS retry: 7 pending", autosave: "peer delivery pending" },
    },
  ];
  for (const { input, expected } of cases) {
    for (const replicasDiverged of [false, true, false]) {
      assert.deepEqual(resolveEditorStatus({ ...healthyEditor, ...input, replicasDiverged }), expected);
    }
  }
});

test("matching clears only the replica warning when the relay is ready", () => {
  const ready = { phase: "ready", text: "ready", autosave: "auto-save synced" };
  assert.deepEqual(resolveEditorStatus(healthyEditor), ready);
  assert.deepEqual(resolveEditorStatus({ ...healthyEditor, replicasDiverged: true }), {
    phase: "error", text: "not converged", autosave: "peer replica differs",
  });
  assert.deepEqual(resolveEditorStatus(healthyEditor), ready);
  assert.equal(resolveEditorStatus({ ...healthyEditor, pendingChanges: 1 }).phase, "unsynced");
  assert.equal(resolveEditorStatus({
    ...healthyEditor, relayStatus: { phase: "ready", connected: false },
  }).phase, "disconnected");
});
