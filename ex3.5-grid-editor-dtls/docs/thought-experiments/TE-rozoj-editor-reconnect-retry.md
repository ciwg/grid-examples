# Retry unaccepted browser edits after reconnect

TE ID: TE-rozoj
## Status

decided

Alternative 2 is locked in [DI-mafan](../../TODO/TODO-gofup-scriptable-collaborative-document-lifecycle.md#di-mafan). Implementation authorization is pending.

## Decision under test

How should Ex3.5 carry a disconnected browser's edits into the relay's
accepted change feed, while preserving causal order and keeping snapshots
consistent with accepted changes?

This follows 26-09 TODO 167 and the editor comparison in
[the Stream B report](../coordination-169/editor-comparison-status.md). The
regression in `service/browser_startup_test.go` was committed in `3633a67`.
It reproduced both failures: Alice did not receive Bob's offline edits, and
replaying all five accepted changes did not recover them. Bob still saw the
edits locally. The comparison also found a saved replica that included edits
absent from the accepted feed.

The proposal keeps exact replayable Automerge changes as the unit of delivery
and keeps the relay independent of document text (DI-ramuv, DI-larok). The
existing authority and host handoff boundaries apply (DI-rabod, DI-mukuf).
Review snapshots and publication remain separate operations (DI-gofup).

## Assumptions and trust model

- Alice and Bob edit the same fictional document through separate authorized
  browser sessions connected to one Ex3.5 relay. Their browsers may lose
  transport and continue independently. The relay may restart with its
  accepted state intact.
- The first slice covers recovery **while the editing tab remains open**. A
  reload, tab close, or browser restart may lose unaccepted edits. A durable
  browser queue would need decisions on storage, identity binding, and expiry.
- The relay checks existing mutation authorization before looking up a retry
  or appending a change. A rejected or expired grant pauses the queue visibly.
  Any resumed send requires valid authority for the same document and
  participant. Datatracker keeps its existing authorization and handoff.
- A snapshot is a bootstrap prefix, and the accepted feed supplies remaining
  changes. Browser text, a stored replica, and a successful snapshot write are
  insufficient evidence that a change was accepted for replay.
- Scope is browser-to-local-relay retry. The design uses the existing signed
  live-document messages, HTTP sync route, and live transport acknowledgments.
  It introduces no new wire action or protocol profile.

## Alternatives

1. **Browser queue and feed check.** Keep the exact changes in creation order
   in the open tab. Check the feed before resending an ambiguous submission.
   This addresses common lost replies with browser-only changes. It leaves a
   race when the first request completes after the check, which can append
   two accepted records for one change.
2. **Browser queue and atomic local relay deduplication.** Use the same queue
   and feed check. After authorization, the local relay locates or appends a
   submission as one operation, keyed by document, authenticated participant,
   recipient scope, and exact change bytes. A repeated submission returns its
   prior accepted record. This adds relay-local state and restart obligations
   while reusing existing request and reply fields.
3. **Recover disconnected work through snapshots.** Save a browser replica
   and let peers reopen from it. This exposes some recovered text but leaves
   accepted history incomplete and can pair the replica with an incorrect
   replay cursor. Reject this as a convergence or delivery mechanism.

## Scenario analysis

| Scenario | Browser queue and feed check | Queue with atomic relay deduplication |
| --- | --- | --- |
| Normal operation | Submit the oldest queued change and clear it on a matching accepted receipt or feed record. | Same client behavior. The relay returns the existing receipt for a repeated submission. |
| Send fails before append | Keep the exact change pending and visibly unsynced. Retry once the transport and grant permit it. | Same behavior. The first successful submission creates the record. |
| Relay appends, acknowledgment is lost | A visible feed record for the exact submission resolves the uncertainty. A slow first request can race the feed check and retry. | A matching feed record resolves the uncertainty. If the browser retries first, either request can win the append and the other gets that same record. |
| Dependent edits and a concurrent peer | Bob sends one unresolved change at a time in creation order. Alice's incoming edits still merge through Automerge. | Same causal submission rule. The relay deduplicates submissions, while Automerge merges the concurrent edits. |
| Interrupted write or relay restart | A durable accepted record can be found after restart. Failed or interrupted attempts remain pending. | Rebuild duplicate lookup from accepted history. A durable accepted record wins on retry after restart. A partial snapshot write does not erase the accepted change or justify a second append. |
| Snapshot races a concurrent append | Submit queued changes without an optimistic snapshot. Keep the last valid snapshot and replay its suffix. Resuming snapshot uploads requires proof of the accepted cursor they cover. | Same rule. Returning an older receipt must leave a newer snapshot and cursor intact. |
| Mixed versions and longer outages | Existing clients and message shapes remain usable. Only upgraded browsers retain the retry queue. Queue memory grows with unaccepted changes. | Adds relay lookup cost and rebuild work. Existing historical duplicates and independently received peer envelopes keep their current semantics. Bound pending queue growth and make saturation visible. |
| Expired grant or changed participant | Pause submission. Any resumed route must still authorize the queued document and participant. | Check authorization before receipt lookup and append. A mismatched caller receives no prior receipt or accepted data through this operation. |

## Recommended design

Use alternative 2 to meet the one-record requirement even when a retry races
the original submission. Keep one change in flight, retain its original bytes,
and count it as pending until a matching accepted record or receipt is seen.
Reconcile an ambiguous send against the existing feed. Retry through the
existing sync route when the feed has no matching record and the grant is valid.
The relay should make receipt lookup and append atomic within its existing
serialization boundary and recover the lookup from accepted history.

Retry submissions should carry the change bytes without snapshot fields.
Suppress automatic snapshot writes from that recovery path while any local
change is unaccepted. After draining, keep the last valid snapshot and replay
its suffix unless a snapshot update can verify its exact accepted cursor. A
late peer append can invalidate a separate catch-up check. A checked-cursor
upload contract would require its own approval if proposed. Keep existing
reviewed and published snapshots immutable.

## Acceptance tests

- The opt-in two-browser regression passes for same-paragraph and
  separate-section edits. Both browser documents agree exactly, contain all
  online and offline markers, and match replay of the relay's accepted feed.
- Fail the first send before append. Verify the edit stays visibly pending
  and reaches the accepted feed after transport recovery.
- Drop a reply after append, retry during a race with the first submission,
  and retry again after relay restart. Each case returns the same accepted
  record and leaves one accepted record for that exact submission.
- Queue two dependent edits while another browser edits the same document.
  Verify submission order, accepted replay, and agreement between the clients.
- Attempt snapshot publication with unaccepted edits and exercise a concurrent
  append while a snapshot is being prepared. A retry leaves newer valid
  snapshots intact, accepted changes remain replayable from the saved prefix,
  and the reviewed snapshot retains its original bytes.
- Reject retries under an expired grant or a changed document or participant.
  The queue remains visibly pending and the relay appends no change for the
  rejected attempt.

## Decision status

JJ approved Alternative 2 and the remaining decision intake. [DI-mafan](../../TODO/TODO-gofup-scriptable-collaborative-document-lifecycle.md#di-mafan)
locks open-tab, local-relay scope, causal retry, atomic deduplication,
snapshot-plus-feed recovery, implementation names and paths, and the
verification runtime. The acceptance tests remain requirements.
Implementation authorization is pending. Reliable reconnect remains open
under 26-09 TODO 167.

## Refinements

### 2026-12-25 — Local deduplication and restart from an older snapshot

JJ recommends one accepted record per retried submission on the local relay
path. This favors alternative 2 because an initial request can complete
between a browser's feed check and its retry. The recommendation is design
review input. Status remains `needs DF`.

Add an acceptance test for a valid snapshot that predates accepted edits:

1. Save an accepted snapshot at cursor S and record its bytes and cursor.
   Disconnect Bob, make offline edits, reconnect, and let the relay accept
   the retried changes without saving a replacement snapshot. Include a
   concurrent edit from Alice. Check that the stored snapshot is still the
   one at S and that the accepted feed extends beyond it.
2. Before restarting, require Alice and Bob to show exactly the same text.
   Replay the accepted feed from the initial seed, independently of the
   snapshot, and require the same text and exactly one record per retried
   submission.
3. Restart the relay on the same state and confirm it still serves the older
   snapshot and cursor before opening any browser. Reopen Alice's editor and
   open Bob's editor in a fresh profile with no stored replica or cache.
   Require both browsers to agree exactly with a new accepted-feed replay
   from the initial seed. Every edit accepted after S must be visible in
   both browsers. Verify the snapshot-plus-suffix path was exercised so a
   replacement snapshot cannot satisfy the test on its own.
