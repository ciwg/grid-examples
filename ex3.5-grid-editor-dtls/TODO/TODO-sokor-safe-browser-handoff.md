# Safe DataTracker browser handoff

## Decision Intent Log

### DI-sokor

- Date: 2026-12-13 22:15:00 America/Los_Angeles
- Status: active
- Author: jj@thesalleys.com (JJ)
- Decision: Grid Editor will accept a server-to-server bootstrap-authenticated
  request for a one-time browser handoff bound to one document and one stable
  participant. The browser consumes only an opaque, short-lived handoff token
  and receives document-scoped short-lived capabilities.
- Intent: Let DataTracker open an authorized live document without exposing the
  long-lived Grid Editor bootstrap credential to browser URLs, HTML,
  JavaScript, storage, logs, or diagnostics.
- Constraints: Persist only a token hash; bind document, participant, expiry,
  and single-use consumption; preserve the legacy access-token flow unchanged;
  do not add DataTracker concepts to document records.
- Affects: handoff HTTP API, browser bootstrap, lifecycle persistence, tests,
  README, testing guide, and DataTracker contract documentation.

## Acceptance

- [x] Create one-time browser handoffs through bootstrap-authenticated server
  requests.
- [x] Consume handoffs into document-scoped short-lived browser capabilities.
- [x] Reject replay, expiry, document mismatch, and participant mismatch.
- [x] Prove the bootstrap credential is absent from browser-facing responses,
  URLs, storage, logs, and diagnostics.
- [x] Preserve lifecycle import, snapshot, and export behavior.
