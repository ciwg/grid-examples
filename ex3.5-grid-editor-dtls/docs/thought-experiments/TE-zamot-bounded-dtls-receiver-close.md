# Wait for sender close after a complete direct-DTLS receipt

TE ID: TE-zamot

## Status

decided

## Decision under test

For TODO ditaz.2 and ditaz.3 under [DR-rubaj](../../../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md), decide whether the receiver should defer closing a one-shot direct-DTLS session until the sender closes after reading its receipt. The [isolated investigation](../coordination-169/editor-comparison-status.md#immediate-direct-dtls-receipt-eof-investigation) at `c43574f3` traced six immediate EOFs after both receipt datagrams arrived. A test-only one-second receiver wait had 32 passes. The trace supports a close-ordering race as the likely cause. The sample does not establish elimination or explain the separate request-body stalls and full-suite failures.

## Assumptions and scope

- Alice sends one signed envelope per direct-DTLS session and expects the existing length-prefixed receipt. After reading the complete receipt, the existing sender closes the session. Bob's receipt retains its current contents and acceptance semantics. DI-higom, DI-pirov, and DI-bulur remain in force.
- The receiver's writes completing means the frame was handed to its transport. Sender receipt data may still be in flight or buffered. A peer can disappear, stay connected, or send data inconsistent with the one-request session.
- The proposed change is receiver-side session teardown in Ex3.5. Keep the existing five-second sender handshake and five-second post-handshake exchange deadlines, cancellation behavior, signed-envelope admission, ledger, causal eligibility, replay, and DI-mafan assertions.

## Alternatives

1. **Close immediately after writing the receipt.** Retains the current short lifetime but allows close to overtake the sender's application reads, as observed.
2. **Wait for sender closure under a fixed one-second bound.** Uses the existing sender behavior with no wire change. It gives a responsive sender time to drain the receipt and limits the extra lifetime of a silent peer. It requires the receiver wait to participate in the existing cancellation and shutdown lifecycle.
3. **Sleep before close, or add another message.** A sleep pays the full delay even after the peer closes and still races slower reads. A new message would require changes to the framing or exchange plus mixed-version decisions. The evidence supports testing existing close ordering first.

## Scenario analysis

| Scenario | Immediate close | Bounded wait for sender close | Fixed sleep or another message |
| --- | --- | --- | --- |
| Normal receipt | Bob closes after writing both parts. Alice may finish reading first. | Bob starts the wait after both writes succeed. Alice reads the complete receipt, closes, and wakes Bob promptly. | A sleep adds delay. A new message adds another step even when the existing exchange works. |
| Sender delayed after reading the header | Alice may get EOF while reading buffered body bytes. | Alice can finish reading until Bob's fixed deadline. A delay beyond the bound can still cause failure and follows the existing retry path. | A fixed delay can reduce exposure under sampled timing. An additional message still needs its own failure and timeout rules. |
| Request incomplete, or a receipt write fails | The session closes through the current error path. | The receiver skips the wait and follows the same error path. The request-body stall seen in the investigation has no complete receipt to trigger this change. | An unconditional sleep adds time to failed requests. More framing cannot fix a request the receiver never finished reading. |
| Sender goes silent or sends extra application data | The receiver closes promptly. | Silence reaches the one-second fallback. Unexpected data is a violation of the one-exchange session and may terminate the wait as an abnormal result. It is never treated as a second request or used to renew the deadline. | An unbounded wait accumulates connections. Per-byte renewal can extend the total lifetime beyond the intended limit. |
| Bob cancels and restarts | DI-bulur must join sessions and confirm socket release. | The existing cancellation path closes the accepted session and unblocks the wait. Shutdown completion still joins the handler and confirms release before the same address is rebound. | Waiting out a sleep on shutdown would delay reuse. A new exchange gives shutdown another in-flight state to handle. |
| Mixed versions and many simultaneous peers | Both directions retain the current risk. | An upgraded receiver works with a current sender because it already closes after reading. An upgraded sender still depends on the older receiver's close timing. Active post-receipt sessions can last up to one extra second. | A fixed sleep charges that cost even in healthy exchanges. New wire semantics add compatibility and rollout obligations. |

## Proposed conclusion

Recommend Alternative 2. In `transport/session.go`, let `handleDTLSConnection` report whether it wrote the complete existing receipt, including both the length header and body. Only on success, `serveDTLSSession` sets a receiver-local read deadline once, at most one second out, and waits for sender closure. If the node is already canceled, skip the wait. If cancellation arrives during the wait, use the existing accepted-session close path to interrupt it. Sender EOF ends the wait, and the receiver closes on the one-second fallback. A deadline setup failure, terminal read error, or unexpected application data ends the session with diagnostics as appropriate. Never process or acknowledge extra data. The wait has no effect on the sender's decision to clear a pending envelope. Normal EOF, timeout fallback, and cancellation do not imply that the receipt write failed.

Keep the existing `serveDTLSSession` close ownership and DI-bulur shutdown barrier. Do not add a configured sleep, new wire message, peer option, retry rule, or new sender deadline. The hypothesis remains scoped to immediate receipt EOF after a completed receiver write.

## Required acceptance tests

1. **Complete receipt and sender-first ordering.** On real loopback DTLS, receive the request, deliver the exact complete receipt, and have the sender close after reading it. Assert that the receiver enters the wait after the full write, that sender closure wakes the receiver before the fallback, and that the session completes. Add a negative write test for a failed receipt body write and verify the wait is skipped.
2. **Silent sender.** Read the complete receipt and leave the sender session open. Assert the receiver uses a deadline at most one second after the complete write, reaches its fallback, and closes. Use a scheduling margin for measuring test completion while asserting the assigned deadline independently.
3. **Cancellation.** Observe a receiver entering its wait after delivering the receipt. Keep the sender open and cancel the receiver. Assert that shutdown interrupts the wait and completes before the one-second fallback, with the caller receiving no successful shutdown result before the sessions have exited. Use barriers rather than sleeps to put the test in the wait state.
4. **Same-port restart.** Keep a sender connected after it reads the complete receipt, cancel the receiver, and await `WaitForShutdown`. Rebind the exact UDP endpoint with the same receiver store and verify the replacement accepts a subsequent fictional envelope exactly once. Preserve all existing DI-bulur restart and stalled-exchange assertions.
5. **Paired isolated series.** Run the unchanged receipt assertion 32 times each in fresh processes on `c43574f3` and on the candidate using matching dependencies and loopback conditions. Repeat the close and receipt observations in 32 traced attempts per version with a temporary test-only observer. Keep counts for complete receipts, immediate EOF, five-second request/receipt-read deadlines, and other failures. Preserve at least one event sequence per observed outcome. A series with zero immediate EOF is evidence for that series only.
6. **Separate qualification.** Rerun DI-bulur focused checks and the three DI-mafan controls with their existing assertions. Run `go test ./... -count=1 -v -timeout=120s` separately and record its exit, failures, and any timed-out test. Record `go vet ./...`, `errcheck ./...`, and the diff check. Keep the request-body deadline failure separate from the receipt EOF analysis.

## Final decision intake

Paths are relative to `/home/jj/lab/cswg/grid-examples`.

| Item | Proposed choice |
| --- | --- |
| 1. Receiver behavior | Edit `ex3.5-grid-editor-dtls/transport/session.go`. Keep `serveDTLSSession` as the close owner, make `handleDTLSConnection` return receipt-write success, and use private `waitForDTLSSenderClose` and `dtlsReceiverCloseWait`. Use a one-second maximum and use cancellation to end it sooner. Preserve DI-bulur sender deadlines and wire format. Approve Go conventions for incidental local names. |
| 2. Transport tests | Edit `ex3.5-grid-editor-dtls/transport/dtls_test.go` for `TestDTLSReceiverWaitsForSenderClose`, `TestDTLSReceiverClosesAfterSilentSender`, `TestDTLSReceiverWaitEndsOnCancellation`, and `TestDTLSReceiverSkipsWaitAfterReceiptWriteFailure`. Test-only synchronization and bounded cleanup. |
| 3. Restart test | Edit `ex3.5-grid-editor-dtls/service/dtls_peer_test.go` to add the `receiver waiting after receipt` case under `TestDirectDTLSShutdownWaitsForUDPRelease`. Retain the existing cases and run the DI-mafan browser and relay tests as checked in. |
| 4. Decisions and evidence | Reserve one DI by appending to `TODO/handle-namespace.tsv`; append its lock to `TODO/TODO-ditaz-ex3-dtls-grid-editor.md`; set the decision status in `ex3.5-grid-editor-dtls/docs/thought-experiments/TE-zamot-bounded-dtls-receiver-close.md`; append measured results to `ex3.5-grid-editor-dtls/docs/coordination-169/editor-comparison-status.md`. DR-rubaj stays open during verification. |
| 5. Runtime | Use one private directory matching `/tmp/jj169b-dtls-zamot.*`. Create, read, write, and delete test artifacts only inside it. Use `base/` and `candidate/` for paired copies, `t/` for short Go and Chrome temporary paths, `state/` for fictional relay and browser state, `cache/` for build and XDG caches, `bin/` for test binaries, and `logs/` for results. Add an optional temporary `transport/receipt_close_trace_test.go` inside each archived copy only. Reuse installed dependencies read-only. Use OS-assigned loopback endpoints and the same assigned endpoint within each restart test. Stop the test processes and remove the root after recording results. |
| 6. Evidence and hold points | Run the acceptance checklist above. Report focused and paired results independently of the full suite. Return remaining EOF, request stalls, and package timeout evidence for review. Keep production edits pending a locked DI. |

## Decision status

Locked by DI-dirav. JJ approved intake items 1–6 for verification of the receiver wait as a mitigation. Immediate receipt EOF and DR-rubaj remain open pending review.
