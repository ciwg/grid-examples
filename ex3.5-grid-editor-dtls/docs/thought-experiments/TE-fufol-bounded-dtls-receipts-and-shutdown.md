# Bound direct DTLS receipt exchanges and confirm UDP shutdown

TE ID: TE-fufol

## Status

decided

## Decision under test

For TODO ditaz.2 and ditaz.3, decide how a direct peer handles a receipt that never completes and how a node reports that its UDP endpoint can be rebound. The acceptance boundary and open receipt EOF follow [DR-rubaj](../../../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md). The [December 26 comparison](../coordination-169/editor-comparison-status.md#december-26-direct-dtls-investigation) reproduced stalled receipt reads, restart bind failures, and package-wide timeouts across both commits. The paired import diagnostic showed the edit accepted at its origin and an older exchange blocking the peer worker.

## Assumptions and scope

- Alice and Bob run independent Ex3.5 nodes. The peer endpoint and invited identity remain stable through the restart scenario. Each node has its own durable accepted log and per-peer delivery ledger. The trust and signed-envelope admission rules come from DI-higom and DI-pirov.
- The current framed request and complete `accepted` response remain the exchange. A transport success or a partial receipt does not by itself establish acceptance. The receiver can receive the same signed envelope more than once and uses its existing identity-based envelope deduplication.
- A peer can stall, drop traffic, restart, or accept an edit while its receipt is lost. No remote cooperation is required to bound the sender's local I/O wait.
- This proposal covers inter-relay direct DTLS and in-process shutdown before rebind. Browser and Neovim are acceptance fixtures. Datatracker and the open-tab local-relay behavior remain governed by their existing decisions, including DI-mafan.

## Alternatives

1. **Bound the receipt read and leave cancellation asynchronous.** This is a small change to the happy-path exchange. A blocked write can still occupy the serial worker, and a cancellation signal provides no evidence that the socket was released. A sleep before rebind still races a live session.
2. **Bound the entire post-handshake exchange and join shutdown before rebind.** Keep the existing handshake ceiling, time the write and complete receipt read together, retain the local ledger entry on failure, and establish local release before replacement. This requires tracking sessions and worker exit and reporting a confirmed shutdown outcome.
3. **Use concurrent sends or change the wire acknowledgment.** Either can address additional throughput or reliability concerns. Concurrent scheduling needs explicit causal rules and resource limits. A wire acknowledgment change requires mixed-version handling and separate evidence about the immediate EOF. The observed stalled exchange and rebind failure can be addressed with the current serial worker and wire format.

## Scenario analysis

| Scenario | Read-only deadline and asynchronous shutdown | Bounded exchange and confirmed shutdown | Concurrent sends or a wire change |
| --- | --- | --- | --- |
| Alice sends an edit and receives a complete acceptance | The ledger can mark the edit delivered. | The existing response clears only the matching ledger entry. The same endpoint can be reused after confirmed shutdown. | Normal delivery adds scheduling or compatibility work without establishing more for this case. |
| Bob accepts an edit and never completes the receipt. Another edit is queued | The read can expire, but a blocked write is still unbounded. Any later send still needs existing causal eligibility. | Alice retains the exact envelope after the deadline, records the failed attempt, and continues with later entries eligible under the existing causal rules. A later attempt sends the same envelope. Bob's accepted feed contains it once. | Parallel sends can finish out of order and require explicit dependency control. A new receipt protocol still requires a local timeout when the peer stops responding. |
| Bob restarts while a session is blocked and Alice has edits pending | The replacement can race the old UDP socket even after cancellation. | Bob stops admitting sessions, unblocks and joins active work, and reports success only after socket release. If release cannot be confirmed, the wait reports failure and Bob starts no replacement on that endpoint. Alice retains undelivered envelopes. | Additional connections make resource ownership and restart harder. A wire change does not release the local socket. |
| Alice stops mid-send or restarts after acceptance but before ledger update | Ambiguous work may stay blocked and delay shutdown. | Cancellation interrupts in-flight I/O. Pending entries survive a restart, and an exact retry is idempotent at Bob. A later successful receipt clears the sender's pending entry. | More in-flight edits increase retained state and ordering obligations during restart. |
| Alice and Bob run mixed builds or a peer stays slow over many passes | Existing wire compatibility holds, with an unbounded write or shutdown wait still possible. | Existing wire compatibility holds. A single stalled attempt is bounded. Each pass still executes serially and may take longer with a large backlog, so this bounds per-attempt blocking rather than queue latency. The existing tick and ledger limit remain in force. | A new acknowledgment requires version negotiation. Parallel sends increase sockets, scheduling costs, and pending state. |

## Proposed conclusion

JJ approved the behavior of Alternative 2 for this thought experiment. Implementation remains pending final decision framing and the Decision Intent record.

- Keep the existing five-second handshake ceiling. Use a separate five-second ceiling for writing the entire existing frame and reading the complete receipt. The earlier of the caller's cancellation and the phase deadline ends the attempt. Record the reason for timeout. Use the existing per-peer retry pass, without an inline retry loop or new concurrency.
- Retain the exact bytes and envelope CID on timeout, interruption, or missing acceptance. Only the complete existing `accepted` response clears the matching ledger entry. Reuse existing offset ordering and causal eligibility. End a stalled attempt so independent eligible entries can proceed, while preserving existing eligibility for dependencies. Keep the accepted log and ledger format.
- On stop, stop admitting new sessions and starting new sends, cancel outbound exchanges, and close or unblock accepted sessions. Wait for the accept loop, handlers, and delivery workers to exit. Confirm release through the existing Pion listener lifecycle: close admission, join connections that can hold the underlying socket, and wait for the pinned library's close completion. Cancellation or a successful early listener close alone does not establish release. Propagate failure if release cannot be established. A caller whose wait times out may wait again, but may start no replacement until successful completion. The rebind fixture must start its replacement on the exact same endpoint.
- Keep the immediate receipt EOF unresolved under DR-rubaj. Preserve current framing and report the isolated EOF result separately from bounded-stall evidence and the full-suite result.

## Required acceptance tests

1. Drive an actual framed exchange with a peer that reads the message, accepts it, and withholds or leaves an incomplete receipt while keeping the connection open. Verify that the attempt terminates within its test budget and that cancellation can interrupt it. An immediate EOF fixture does not exercise the bounded-stall path.
2. Queue fictional changes at the sender. Stall a receipt for an earlier accepted envelope. Require progress for a later independent eligible edit and preservation of the existing causal eligibility of dependent edits. After timeout and sender restart, compare the retained envelope CID and exact bytes. Allow the receipt on retry, require one accepted record per change on the receiver, and verify the delivered entries clear the ledger.
3. Stop a receiver with an active accepted session and an additional established client or in-flight work. Await confirmed shutdown and immediately start a fresh instance on the same UDP address, using the same durable receiver state. Verify queued changes arrive and are accepted once. In the failure case with controlled incomplete shutdown, require a deadline or release error and prove that no replacement starts. Use explicit readiness and completion barriers rather than sleep-based ordering.
4. Rerun individually the browser import, browser-to-browser, browser/Neovim, direct-DTLS restart and loss, and receipt EOF checks. Record fixture exits and evidence separately from `go test ./...` and any package timeout.
5. Keep the DI-mafan controls passing: `TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed`, `TestHeadlessBrowsersRecoverFromOlderSnapshotAfterRelayRestart`, and `TestPostSyncReturnsFirstLocalReceiptAcrossRetryAndRestart`. The browser controls still require exact agreement with independent accepted-feed replay and recovery from the older snapshot cursor. No DI-mafan assertions are weakened.

## Final decision intake

Proposed exact paths are relative to `/home/jj/lab/cswg/grid-examples`.

| Item | Proposed choice |
| --- | --- |
| 1. Transport timeout and compatibility | Edit `ex3.5-grid-editor-dtls/transport/dtls.go` to make the existing dial cancellation-aware with private `dtlsDialContext`. Edit `ex3.5-grid-editor-dtls/transport/session.go` to add `DTLSSendContext` and `dtlsExchangeTimeout`, and route the existing `DTLSSend` wrapper through the bounded behavior. Use the existing 5-second handshake and a 5-second post-handshake exchange. |
| 2. Connection ownership and restart completion | In `transport/session.go` make the service's serve lifecycle join accepted sessions. In `ex3.5-grid-editor-dtls/service/dtls_peer.go` expose `DTLSPeerNode.WaitForShutdown(ctx context.Context) error`, with completion tracked by `shutdownDone` and the shutdown result. Callers can put a deadline on the wait. Maintain existing `StartDTLSPeerDelivery` signature and one worker per peer. Leave command-level process lifecycle outside this change. |
| 3. Retry and causal behavior | Use the cancellation-aware send in `ex3.5-grid-editor-dtls/service/dtls_peer.go`. Preserve the exact accepted envelope, existing eligibility, per-peer serial scheduling, existing retry tick, and durable ledger format. No change to admission, framing, or DI-mafan. Approve existing Go naming conventions for incidental local variables. |
| 4. Tests | Edit `ex3.5-grid-editor-dtls/transport/dtls_test.go` for `TestDTLSSendTimesOutWaitingForReceipt` and `TestDTLSSendCancelsWaitingForReceipt`. Edit `ex3.5-grid-editor-dtls/service/dtls_peer_test.go` for `TestDirectDTLSReceiptTimeoutPreservesQueuedEnvelope` and `TestDirectDTLSShutdownWaitsForUDPRelease`, and make `TestDirectDTLSRetriesAfterLossAndReceiverRestart` wait for shutdown. Edit `ex3.5-grid-editor-dtls/service/browser_startup_test.go` only to replace the receiver restart race in `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart`. Keep the existing receipt EOF test and DI-mafan regression assertions. |
| 5. Decision and evidence | Reserve one DI handle by appending to `TODO/handle-namespace.tsv`. Append the locked choice to `TODO/TODO-ditaz-ex3-dtls-grid-editor.md`. Update the status of `ex3.5-grid-editor-dtls/docs/thought-experiments/TE-fufol-bounded-dtls-receipts-and-shutdown.md` when locked. Append separately verified individual, full-suite, and DI-mafan results to `ex3.5-grid-editor-dtls/docs/coordination-169/editor-comparison-status.md`. Link the open DR-rubaj without changing its state. |
| 6. Runtime and cleanup | Use one private directory matching `/tmp/jj169b-dtls-fufol.*` for the verification run. Create, read, write, and delete test artifacts only below it, including short `t/` for Go and Chrome temp files, `state/` for fictional relay stores and per-run profiles, `cache/` for build and XDG caches, and `logs/` for recorded outputs. Use installed dependencies as read-only inputs, OS-assigned loopback ports, and the same assigned UDP endpoint for each restart test. Use no external hosts. After recording results, stop test children and remove the private root. |

## Decision status

Locked by DI-bulur. JJ approved intake items 1–6 and authorized implementation in the approved paths and runtime scope. DR-rubaj stays open.
