# Admit direct-DTLS queue entries between bounded sends

TE ID: TE-lorad

## Status

decided

## Decision under test

For TODO ditaz.2 and ditaz.3 under [DR-rubaj](../../../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md), decide whether the sender should scan the accepted log between bounded sends so it can durably enqueue work accepted during a long retry pass. The [CID trace](../coordination-169/editor-comparison-status.md#cid-diagnostic-for-the-missing-browser-restart-edit) at `4796aa05` captured a document edit accepted at offset 9 while the send of offset 5 was in flight. The sender's durable scan cursor remained at 9 throughout attempts on earlier entries. The target edit never entered the per-peer ledger or reached a send attempt before the fixture ended.

## Assumptions and scope

- Alice's node runs one serial sender per configured peer, with offset-ordered pending entries. The eligible profile set, order within a pass, when a failed record can be retried, and the existing ability to proceed to later eligible work are unchanged. A scan advances admission only. It does not authorize a send or change causal eligibility.
- Preserve DI-pirov exact envelopes and durable retry history, DI-bulur handshake and exchange bounds and shutdown, and DI-dirav receiver-close behavior. Preserve the existing browser and recovery assertions. Use the existing ledger schema, signed admission, and accepted-receipt semantics.
- `scan_offset` is the next raw log offset to inspect. Capture one immutable prefix view, apply the same eligible-profile filter and page limit, and derive the cursor from that view. An append outside it belongs to a later scan. For a nonempty page, advance to the first unqueued eligible offset when capped, otherwise to one past the last admitted offset. Keep the cursor unchanged for an empty eligible page. The existing public `PeerEntriesSince` behavior stays in force.

## Alternatives

1. **Scan at the next pass only.** Preserves admission and scheduling, but a new accepted edit can remain outside the durable peer queue for the duration of an entire batch.
2. **Rescan for admission between sends and preserve the original batch.** Saves new entries sooner and makes them available across restart. It adds a bounded page admission per completed attempt and keeps the existing next-pass delivery schedule. Recommend this option.
3. **Rescan and add new records to the active batch or prioritize them.** May reduce wait time in some cases, but changes when new or retried entries enter the send order and requires an explicit fairness and causal-eligibility decision. Defer under DR-rubaj.

## Scenario analysis

| Scenario | Next-pass scan only | Admission-only rescan | Change active scheduling |
| --- | --- | --- | --- |
| Alice accepts a new edit during Bob's earlier stalled send | The edit stays in the durable accepted log until the pass ends. | After the attempt completes, the next scan can persist the new edit while the original batch continues. | May try the new edit sooner. The causal ordering and handling of older retryable entries require a separate rule. |
| An append races the scan | The next pass can recover the record only if the scan cursor did not skip it. | Compute the page and next cursor from the captured view. A racing append cannot be skipped by sampling a newer log head. | A dynamic batch still needs the same stable cursor and may also repeat work. |
| Queue write fails | The scan must remain retryable from the last durable cursor. | Stage the queue and cursor together. If the write or replacement fails, leave the live ledger and the committed file unchanged. Clean up the failed staging file where applicable. | A newly selected attempt could escape before durable admission unless admission and selection are synchronized. |
| Alice shuts down after admitting the new record | A record not yet queued must be rediscovered from the accepted log. | After confirmed shutdown, the restarted worker loads the exact pending record, cursor, and retry history and uses the existing eligibility rules. | Restart still requires the same durable handoff, even when the send order changes. |
| Sustained edits, slow peers, or mixed versions | Long passes delay queue admission. | One bounded admission page per attempt boundary limits new ledger work. Old peers and existing ledgers remain compatible. | Continually extending a pass can delay its next retry tick and affect fairness. |

## Recommended behavior

At pass start, scan and capture the fixed send batch as today. After each bounded attempt completes, handle its existing result before one additional scan if the worker has not begun shutdown. A rescan never extends the current batch or changes its order, retry cadence, or transport deadlines. Existing records are deduplicated by CID without overwriting their exact envelope bytes, offset, attempts, last error, or last attempt. Persist the staged queue and cursor together using the existing ledger replacement before publishing the staged state in memory. A complete existing accepted receipt remains the only success that removes the matching pending entry.

In the traced case, the worker could have enqueued offset 9 after offset 5 timed out. At the original assertion deadline it was still sending an earlier batch entry. Earlier durable admission by itself does not establish that delivery would complete by the browser-restart fixture deadline. The fixture should still be reported as an independent check.

## Final decision intake

1. **Worker behavior.** In `service/dtls_peer.go`, add `scanPeerDeliveryQueue` and call it from `deliverDTLSPeer` at the start of the pass and after each completed attempt while active. Preserve the fixed batch, retry cadence, eligibility, and shutdown rules described above.
2. **Stable scan and atomic ledger.** In `service/app.go`, add `peerDeliveryPage` for the captured log view and share the existing eligibility check through `isPeerDeliveryEntry`, preserving the public feed behavior. In `service/dtls_delivery_state.go`, update `dtlsDeliveryLedger.add` to stage entries and cursor and use `saveStateLocked` to persist them before replacing memory. Preserve the on-disk format and prior retry history.
3. **Regression paths and names.** Add `TestDirectDTLSQueuesNewEnvelopeBetweenAttemptsAndDeliversAfterRestart` in `service/dtls_peer_test.go`. Hold an earlier bounded send, accept a new edit while it is in flight, and hold a later original-batch entry long enough to observe the exact new CID and envelope on disk before the pass ends. Confirm the new record is not attempted in that batch. Shut down and confirm release, restart with the same roots and ledger, verify the stored cursor and retry history, and require exact receiver acceptance once when eligible. Add `TestPeerDeliveryPagePreservesRacingAppend` and `TestDTLSDeliveryLedgerAddPreservesStateOnWriteFailure` in a new `service/dtls_delivery_state_test.go`. Verify the next scan sees the append that raced the captured view. Force a persistence failure and compare the committed file and in-memory state to their prior values, including retry history.
4. **Runtime and verification.** One private `/tmp/jj169b-dtls-admission.*` directory for this run. Create, read, write, and remove test artifacts only in that root, including `source/`, `runs/`, `cache/`, and `logs/`. Use fictional content, pinned dependencies, OS-assigned loopback ports, and verified cleanup. Run the three regressions and the unchanged loss/restart and shutdown controls individually. Report any browser-restart result separately and record exact evidence in `docs/coordination-169/editor-comparison-status.md`. Keep production files outside the approved list unchanged and leave the diff for review before commit.
5. **Decision lock.** After intake approval, reserve a separate DI through `tools/mint-handle` and append it to `TODO/TODO-ditaz-ex3-dtls-grid-editor.md` with the approved scope and constraints before editing code.

## Decision status

Locked under DI-hufif. JJ approved intake items 1–5 and the admission-only scope. Browser-restart delivery qualification and DR-rubaj remain open.
