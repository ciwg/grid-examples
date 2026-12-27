# Preserve deferred browser snapshot refreshes

TE ID: TE-sotoh

## Status

decided

## Decision under test

For TODO ditaz.3 under [DR-rubaj](../../../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md), decide how a browser retains a snapshot refresh requested before startup catch-up and how the server can save the replica with the correct replay cursor. The [single-session trace](../coordination-169/editor-comparison-status.md#single-session-snapshot-freshness-diagnostic-under-dr-rubaj) observed a forced refresh deferred before `sync-ready`, an ordinary startup refresh skipped because a snapshot existed, and zero snapshot POSTs. DI-pataz separately verified recovery from an older snapshot. Neither result approves a new endpoint contract.

## Assumptions and scope

- Alice is an authorized browser editing one document on its local Ex3.5 node. Bob can append another accepted change concurrently. Offsets are global and can include gaps in a document's feed from awareness, metadata, or other documents.
- A saved cursor `c` is the first offset eligible for replay. Its replica must cover the document's accepted prefix at offsets `< c`. The browser must establish that prefix through complete feed application and matching acceptance of local edits. Skipped or unresolved document records cannot justify moving it forward. The server can check the cursor, authorization, and append ordering. It cannot prove that an arbitrary submitted Automerge replica contains the claimed prefix without server-side reconstruction.
- DI-mafan keeps unacknowledged edits out of recovery snapshots and reserves checked-cursor upload for a separate decision. DI-bulur, DI-dirav, and DI-pataz remain in force. Scope is automatic browser refresh. Existing Neovim, import, reviewed snapshot, and Datatracker contracts remain in force.

## Alternatives

1. **Retry the browser refresh through the current endpoint.** This addresses the dropped request but leaves the endpoint stamping `app.log.NextOffset()`. An append between serialization and save can make the cursor skip a change absent from the submitted replica. Reject for automatic retry.
2. **Retain a pending browser refresh and add an opt-in checked-cursor POST.** The browser sends the captured replica, text, and applied cursor together. The node checks the prefix boundary and saves under the same lock used to accept changes. Conflict handling and mixed-version behavior must be specified. Recommend this option, with separate decisions for browser behavior and the endpoint.
3. **Reconstruct snapshots from the accepted feed on the server.** This could move verification of replica contents into the node, but requires a server-side Automerge runtime, replay costs, and new persistence decisions. Defer under DR-rubaj.

## Scenario analysis

| Scenario | Current endpoint plus retry | Checked-cursor proposal | Server reconstruction |
| --- | --- | --- | --- |
| Accepted edit arrives before readiness | Retrying can update text, with no guarantee that the cursor covers the same prefix. | Retain the request. After catch-up and reconciliation, capture the text, replica, and applied cursor as one publication. | Rebuild from a selected accepted boundary. Requires a separate trigger and runtime. |
| Alice has an unacknowledged edit | A retry could include local bytes unless the existing guard prevents it. | No POST while a local edit is unresolved. Recheck after matching acceptance and complete feed application. | A rebuild from accepted records excludes that edit but has the replay cost. |
| Bob's record is accepted before Alice's POST takes the lock | The server can stamp past Bob's unrepresented record. | Return `409` and leave the prior snapshot unchanged in memory and on disk. Catch up, capture a new pair, and retry. | Rebuild through Bob's record or select an older accurate prefix. |
| Bob's record is accepted after the save takes the lock | An older snapshot is safe only if the stored cursor matches its contents. | Save exactly the submitted cursor. Bob's record lands in the replayable suffix and requests a later refresh. | Store the rebuild's exact cursor and preserve later entries in the suffix. |
| Unrelated log entries advance the global head | The server advances the saved cursor based on unrelated traffic. | Validate against the global upper bound and check for later records in this document only. Save the submitted cursor and allow gaps. | Per-document filtering is still necessary. |
| Older server, disconnect, or authorization failure | A cursorless retry can write an unsafe pair. | An older server may reject the field. Retain the prior snapshot and never retry without the field. Denial or expiry follows the existing authorization behavior. | A versioned server capability and operational rollout would be required. |
| Overlapping tabs or sustained editing | Repeated POSTs can supersede one another. | Allow one request per relay instance. Coalesce later refreshes. Reject lower cursors and conflicting same-cursor replacements. Retry on reconciliation events or the existing bounded cadence. | Server replay could be coalesced, with additional queue, compute, and storage obligations. |

## Proposed decision intake

### A. Browser refresh behavior

Approve a refresh owned by each document's `AutomergeRelayClient`, with `requestSnapshotRefresh` and `flushSnapshotRefresh` and state named `snapshotRefreshPending` and `snapshotRefreshInFlight`. A document event marks work pending. Drain only after readiness and verified feed application, with no unresolved local edit or send, and re-evaluate on matching acceptance, catch-up, and completion of an existing publication. The `sync-ready` flag or a reported log head alone does not prove catch-up. Capture `appliedCursor` with the replica and text before posting. A response may clear only the pending work covered by that save. When switching documents, retire the old relay instance's pending work. On conflict, reconcile and retry the newly captured pair. Never fall back to a cursorless POST. If the checked endpoint is deferred, defer enabling this automatic retry.

Proposed production paths: `web/src/main.js`, `web/src/automerge-relay.js`, and the regenerated `web/app.js`. Keep ordinary edit delivery and acknowledgment semantics unchanged.

### B. Checked endpoint contract — separate decision

Approve adding optional JSON field `applied_cursor` to `POST /api/local/documents/{id}/snapshot`, using `handleSnapshot` and a new `UpdateSyncSnapshotAtCursor` service method. Use `errSnapshotCursorConflict` for the conflict path. The field's absence retains the current path for existing callers. A present field must be a non-negative JSON integer within the unsigned cursor range. Reject explicit `null`, strings, fractions, negative values, overflow, and authorized future cursors with `400`. The browser only submits exact integer values it can represent.

Apply existing document and participant mutation authorization before state-dependent cursor checks. After authorization and under the acceptance lock:

1. Reject `applied_cursor > app.log.NextOffset()`. Cursor 0 is valid where the current snapshot and feed permit it.
2. Reject regression below the stored snapshot cursor with `409`. For an equal cursor, exact replica and text are an idempotent success; a conflicting pair returns `409`.
3. Reject a new or advancing pair with `409` if this document has an accepted record at an offset `>= applied_cursor`. An exact idempotent repeat can leave the existing older snapshot intact. Other documents and non-document records do not conflict.
4. Save exactly `applied_cursor` with the submitted replica and text. A rejected request does not mutate the previous snapshot in memory or on disk. If an append occurs after the save, the inclusive replay boundary leaves it available in the suffix.

The checked path preserves the existing successful response shape and applies only to authorized callers supplying the new field. Proposed production paths: `service/server.go` and `service/app.go`. The old sidecar path is outside this decision. Separate approval is required before changing this endpoint or enabling the browser behavior in product code.

### C. Regression paths and isolated run

- `web/src/automerge-relay.test.mjs`: `retains a deferred snapshot refresh until catch-up and local acceptance`, `retries a conflicted snapshot after reconciling without dropping its cursor`, and `retains a newer refresh while a publication is in flight`. Include an unsupported or denied checked request and verify there is no cursorless POST.
- `service/browser_startup_test.go`: `TestHeadlessBrowserPublishesDeferredSnapshotAfterCatchUp`. Deliver an accepted suffix before readiness, observe no early POST, then require a refreshed durable snapshot with the correct cursor. In a concurrent subcase, hold the checked POST, accept a newer record, release the POST, and require `409`, the prior snapshot intact, and a reconciled retry saving the complete pair. Use a synchronization barrier for the race.
- `service/server_test.go`: `TestCheckedSnapshotCursor` with subtests `malformed_or_future`, `authorization`, `snapshot_regression`, `inclusive_conflict_preserves_snapshot`, `unrelated_log_gaps`, and `legacy_request`. Seed a record exactly on the submitted boundary for the conflict case. Verify the stored replica, text, and cursor immediately and on disk after `409`. Test valid authorization and denied or mismatched grants or participants. Check that an authorized cursorless legacy request follows its existing path. Assert equal-cursor exact retry and conflicting replacement behavior.
- One private `/tmp/jj169b-snapshot-refresh.*` root for verification. Read, create, write, and remove artifacts only inside it. Use `source/` for an isolated archive and patched bundle, `runs/` for fictional node roots and fresh Chrome profiles, `cache/` for pinned build inputs and caches, and `logs/` for sanitized results. Use OS-assigned loopback ports and verify removal. Run the focused JavaScript and Go regressions, the existing DI-mafan/DI-pataz acceptance assertions where applicable, and repository checks within the approved runtime. Record outcomes in `docs/coordination-169/editor-comparison-status.md`.

## Decision status

Locked under DI-tonad. JJ approved A–C, including separate endpoint-contract approval, explicit-zero handling, and exact replica and text equality for a same-cursor retry. DR-rubaj stays open pending verification and review.
