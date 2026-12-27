# TODO ditaz - Ex3.5 DTLS Grid Editor

## Decision Intent Log

### DI-ditaz

- Date: 2026-11-18 17:06:17
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Build the experimental `ex3.5-grid-editor-dtls` as a copy of Ex3
  in which the browser uses a loopback WebSocket bridge and the bridge plus
  Neovim sidecar carry remote live document and awareness traffic to the relay
  with raw DTLS/UDP.
- Intent: Exercise observable raw DTLS/UDP on every remote live link while
  preserving Ex3 browser and Neovim behavior without claiming that browser
  JavaScript can open a raw DTLS socket.
- Constraints: This is implementation-local experimental carriage, not a
  PromiseGrid transport standard. HTTP retains bootstrap, metadata, and
  publish responsibilities. Existing signed envelopes and pCID-selected
  `live-document`/`live-awareness` semantics remain unchanged. Durable
  document recovery must not rely on DTLS application-data reliability.
- Affects: `ex3.5-grid-editor-dtls/`, its runtime transport configuration,
  tests, documentation, and this TODO record.

### DI-logob

- Date: 2026-11-18 17:10:43
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Use a pinned, patched `github.com/pion/dtls/v3` dependency as the
  in-process Go implementation of raw DTLS/UDP for the experimental relay,
  bridge, and Neovim sidecar.
- Intent: Keep DTLS lifecycle, certificate verification, MTU configuration,
  error handling, and deterministic test control within the copied Go
  application instead of introducing an external-process and IPC boundary.
- Constraints: The selected version must be v3.1.4 or later. This dependency
  is an implementation choice, not a PromiseGrid transport standard. DTLS
  must not be configured to skip certificate verification outside tests.
- Affects: `ex3.5-grid-editor-dtls/go.mod`, `go.sum`, live-transport code,
  tests, documentation, and this TODO record.

### DI-higom

- Date: 2026-11-18 17:11:40
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Deliver `live-document` over raw DTLS/UDP with application
  acknowledgements, bounded retransmission, deduplication, and replay/recovery;
  carry `live-awareness` as latest-state traffic that may be dropped when
  superseded.
- Intent: Preserve Ex3’s eventually shared document state while keeping
  ephemeral cursor/presence traffic lightweight and compatible with DTLS’s
  unordered, unreliable application-data behavior.
- Constraints: The relay’s signed envelope and admission checks remain in
  force. Retransmission must be bounded, idempotent, and observable. A stale
  awareness update must not overwrite a newer local view.
- Affects: `ex3.5-grid-editor-dtls/` live transport, recovery tests,
  diagnostics, documentation, and this TODO record.

### DI-puzoj

- Date: 2026-11-18 17:12:10
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Persist a self-signed DTLS relay certificate under the relay data
  root and distribute its fingerprint through the existing authenticated
  bootstrap response; the browser bridge and Neovim sidecar pin that
  fingerprint for their DTLS sessions.
- Intent: Keep the experimental transport self-contained while making relay
  transport identity verifiable, without relying on an operator-managed CA or
  disabling certificate verification.
- Constraints: The certificate private key remains local to the relay data
  root. Bootstrap must not expose it. Certificate verification may be skipped
  only in explicitly isolated tests. Signed envelope identity remains the
  application-level identity.
- Affects: `ex3.5-grid-editor-dtls/` bootstrap, DTLS configuration, runtime
  data, tests, documentation, and this TODO record.

### DI-tizal

- Date: 2026-11-18 17:12:49
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Name the local browser executable `grid-dtls-bridge`; place new
  Go transport code in package `transport`; prefix transport-specific exported
  identifiers with `DTLS`; and use descriptive role-based local identifiers
  such as `relayCertificate`, `deliveryReceipt`, and `retransmitDeadline`.
- Intent: Make the experimental DTLS scope evident at executable and API
  boundaries while keeping names legible beside copied Ex3 code.
- Constraints: Existing copied identifiers remain unchanged unless a transport
  behavior change requires a new identifier. New identifiers must follow this
  convention.
- Affects: `ex3.5-grid-editor-dtls/` Go sources, scripts, tests,
  documentation, and this TODO record.

### DI-halij

- Date: 2026-11-18 17:16:48
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Make `ex3.5-grid-editor-dtls` a genuinely runnable PromiseGrid
  development example: browser and Neovim participants on separate hosts must
  collaborate through the bridge, raw DTLS/UDP relay transport, persistence,
  delivery recovery, and verified proof tests.
- Intent: Ensure that experimental DTLS carriage means evaluated working
  behavior rather than a mock, documentation-only prototype, or incomplete
  feature slice.
- Constraints: The example must retain Ex3 feature parity within the selected
  transport architecture and document its deployment/verification procedure.
  This does not itself claim a production service or a frozen PromiseGrid
  transport standard.
- Affects: `ex3.5-grid-editor-dtls/`, tests, runnable scripts,
  documentation, and this TODO record.

### DI-badig

- Date: 2026-11-18 17:17:28
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Bind the Ex3.5 raw DTLS/UDP relay listener to `:7026` by default
  so the documented normal run supports collaboration from separate hosts.
- Intent: Make the PromiseGrid development example immediately runnable for
  the multi-host DTLS collaboration scenario it demonstrates.
- Constraints: Public UDP exposure does not remove the requirement for
  certificate pinning, authenticated bootstrap, bounded connection attempts,
  rate limiting, signed-envelope admission, and recovery tests. Operators may
  override the bind address with `--dtls-listen`.
- Affects: `ex3.5-grid-editor-dtls/` relay configuration, bridge/sidecar
  configuration, tests, documentation, and this TODO record.

### DI-pirov

- Date: 2026-11-18 17:21:33
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Replace the relay-oriented Ex3.5 topology with direct peer nodes.
  Each node owns its identity, durable state, and DTLS sessions; participants
  exchange signed peer-invite links containing direct endpoints and DTLS
  certificate fingerprints through out-of-band channels such as email, text,
  QR code, or copied links.
- Intent: Deliver a genuinely decentralized, working PromiseGrid development
  example without hiding peer discovery or collaboration behind a central
  service.
- Constraints: No central relay, discovery service, or mandatory hosted
  rendezvous component is permitted in the normal collaboration path. Nodes
  must persist outbound document changes and retry direct delivery to known
  peers. The documented initial deployment requires reachable peer UDP
  endpoints or an operator-provided private network.
- Affects: `ex3.5-grid-editor-dtls/` topology, persistence, transport,
  invitation flow, scripts, tests, documentation, and this TODO record.
- Supersedes: DI-ditaz, DI-puzoj, DI-badig

### DI-bulur

- ID: DI-bulur
- Date: 2026-12-26 15:32:35
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Lock TE-fufol Alternative 2 and intake items 1–6 under DR-rubaj for TODO ditaz.2 and ditaz.3. Bound direct-peer handshake at the existing five seconds and the complete post-handshake request write and receipt read at five seconds, subject to earlier caller cancellation. Require successful shutdown with confirmed UDP release before an in-process replacement starts on the same endpoint.
- Intent: Let the serial delivery worker make progress when an exchange stalls and make same-endpoint restart depend on actual socket release.
- Constraints: Preserve exact pending envelope bytes and CID, current causal eligibility and retry cadence, durable ledger format, wire framing, signed admission, and DI-mafan regression assertions. Only the full existing accepted receipt clears the matching pending entry. If release cannot be confirmed, report failure and do not start a replacement. Immediate receipt EOF remains open under DR-rubaj, and individual results must be recorded separately from the full suite.
- Affects: The exact paths, names, test requirements, and one private /tmp/jj169b-dtls-fufol.* runtime root specified by intake 1–6 in [TE-fufol](../ex3.5-grid-editor-dtls/docs/thought-experiments/TE-fufol-bounded-dtls-receipts-and-shutdown.md).

### DI-dirav

- ID: DI-dirav
- Date: 2026-12-26 16:19:46
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Lock TE-zamot Alternative 2 and intake items 1–6 under DR-rubaj for TODO ditaz.2 and ditaz.3. After a complete receipt write, the receiver waits for the sender to close, for at most one second and subject to earlier node cancellation. A failed receipt write skips the wait.
- Intent: Mitigate the observed close-ordering race without changing the receipt or requiring a new wire acknowledgment.
- Constraints: Preserve the one-request session, signed-envelope admission, DI-bulur sender deadlines, retry ordering and shutdown barrier, and DI-mafan assertions. Extra application data is not processed as a new request. Immediate EOF remains open until the comparison is reviewed. Report focused, paired, and full-suite outcomes separately under DR-rubaj.
- Affects: Paths, names, acceptance tests and the one private /tmp/jj169b-dtls-zamot.* verification root approved in [TE-zamot](../ex3.5-grid-editor-dtls/docs/thought-experiments/TE-zamot-bounded-dtls-receiver-close.md).


### DI-pataz

- ID: DI-pataz
- Date: 2026-12-27 01:19:43 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Add the test-only `TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart` and `runNeovimRecoveryNode` in `ex3.5-grid-editor-dtls/service/browser_startup_test.go` under DR-rubaj and TODO ditaz.3.
- Intent: Establish whether a stale node A snapshot and its durable accepted suffix recover the complete mixed-editor document after a cold restart.
- Constraints: Match the Neovim acceptance by envelope CID and exact change bytes and preserve its node A offset on restart. Replay from the saved snapshot cursor inclusive and compare the reconstructed text and Automerge heads against full-feed replay. Keep node B offline and old browsers closed. Report snapshot freshness, durable replay, and fresh-profile rendering separately. Preserve the existing acceptance assertions and DI-mafan, DI-bulur, and DI-dirav. No product-code or dependency changes.
- Affects: The approved test file and one private `/tmp/jj169b-nvim-browser-recovery.*` runtime root for a single isolated test run with fictional content, OS-assigned loopback ports, and verified cleanup. Evidence belongs in `ex3.5-grid-editor-dtls/docs/coordination-169/editor-comparison-status.md`.


### DI-tonad

- ID: DI-tonad
- Date: 2026-12-27 01:46:04 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Lock intake A–C in [TE-sotoh](../ex3.5-grid-editor-dtls/docs/thought-experiments/TE-sotoh-deferred-snapshot-refresh.md) under DR-rubaj and TODO ditaz.3. Retain a pending browser refresh per document and separately approve the optional checked `applied_cursor` endpoint field. Use the implementation and test names in the intake and existing descriptive conventions for local variables.
- Intent: Publish a deferred snapshot only when its replica and inclusive replay cursor cover the same accepted document prefix.
- Constraints: Gate on matching local acceptance and verified catch-up. Allow one publication at a time, keep later work pending, and never fall back to cursorless publication. Distinguish omission from explicit zero. Validate authorization, reject malformed or future cursors, reject regression and conflicting same-cursor retries, and require byte-for-byte replica and text identity for equal-cursor success. A newer accepted document record conflicts without changing the saved snapshot; unrelated gaps are allowed. Preserve legacy callers, DI-mafan, DI-pataz, and direct DTLS behavior.
- Affects: `web/src/main.js`, `web/src/automerge-relay.js`, `web/app.js`, `service/server.go`, `service/app.go`, and the three approved regression files in TE-sotoh. Verify within one `/tmp/jj169b-snapshot-refresh.*` root and record results in the coordination report. No commit before review.


### DI-hufif

- ID: DI-hufif
- Date: 2026-12-27 02:14:22 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Lock intake items 1–5 in [TE-lorad](../ex3.5-grid-editor-dtls/docs/thought-experiments/TE-lorad-dtls-queue-admission-between-sends.md) under DR-rubaj and TODO ditaz.2 and ditaz.3. Rescan for durable admission between bounded sends without expanding the fixed send batch. Use the implementation and test names in the intake and existing descriptive conventions for local variables.
- Intent: Admit an accepted edit to the durable peer queue before the current serial send pass ends, while preserving the conditions under which it may be sent.
- Constraints: Preserve fixed batch, offset order and eligibility, retry cadence and history, exact envelope bytes and CID, accepted-receipt semantics, wire format, and DI-bulur and DI-dirav deadlines and shutdown. Derive the scan cursor from the same log view as the staged entries and commit the queue and cursor together. Failed persistence must leave both committed disk state and memory unchanged. This is an admission improvement and does not establish browser-restart delivery within its existing deadline.
- Affects: `service/dtls_peer.go`, `service/app.go`, `service/dtls_delivery_state.go`, `service/dtls_peer_test.go`, and new `service/dtls_delivery_state_test.go`. Verify within one private `/tmp/jj169b-dtls-admission.*` runtime root, record results in the coordination report, and leave changes uncommitted for review. DR-rubaj stays open.


### DI-zogub

- ID: DI-zogub
- Date: 2026-12-27 02:29:47 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Bound teardown in the approved headless browser test harness under DR-rubaj and TODO ditaz.3. Use `closeHeadlessBrowser`, `headlessBrowserGracefulCloseTimeout` (two seconds), `headlessBrowserAllocatorWaitTimeout` (three seconds), and `TestCloseHeadlessBrowser` in `service/browser_startup_test.go`.
- Intent: Surface an unanswered Browser.close operation without letting it consume the remaining acceptance-fixture budget or obscure the functional result.
- Constraints: Supervise graceful close and the owned allocator wait separately inside the existing package deadline. Preserve browser actions and acceptance assertions, the 90-second browser-restart fixture budget, and browser-action errors alongside teardown errors. Forced cleanup cannot erase the graceful failure. Report process exit only after it is confirmed by the owned allocator. Preserve DI-hufif and production behavior; keep the prior delivery failure separate.
- Affects: The single test file above and one private `/tmp/jj169b-browser-teardown.*` runtime root for pinned inputs, fictional node state, isolated Chrome profiles, caches, and logs. Run the deterministic helper tests and unchanged browser-restart fixture, verify cleanup, and record results separately in the coordination report before commit review.


### DI-fozut

- ID: DI-fozut
- Date: 2026-12-27 02:39:39 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Refine DI-zogub in `service/browser_startup_test.go` under DR-rubaj and TODO ditaz.3. Use an independent supervisor timer in `closeHeadlessBrowser` and use the actual graceful-close result when the call completes. Add the successful-close/parent-cancellation subtest to `TestCloseHeadlessBrowser`.
- Intent: Keep chromedp's normal parent cancellation after an acknowledged Browser.close from replacing its successful return with a misleading error.
- Constraints: Preserve real close cancellation, graceful timeout, allocator-exit uncertainty, profile-cleanup failures, and existing action errors. Preserve the existing 2-second graceful window, 3-second owned allocator wait, and the browser-restart fixture's 90-second budget and assertions. No production or DTLS scheduling change.
- Affects: The approved harness test file and one private `/tmp/jj169b-chrome-close-correction.*` verification directory. Run the helper tests, a real blank-page Chrome comparison, and the unchanged browser-restart fixture separately. Record the evidence in the coordination report and return the uncommitted diff for review.


### DI-parul

- ID: DI-parul
- Date: 2026-12-27 03:19:30 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Lock the approved fixture-only packet-loss proxy intake items 1–5 under DR-rubaj and TODO ditaz.3. In `service/browser_startup_test.go`, retire an upstream flow after a local dial, write, or read failure without terminating the shared forward loop. Only the exact map owner can remove a flow. Keep unexpected shared-listener errors visible through `Close` and join proxy-owned workers during teardown.
- Intent: Keep the fixture's proxy available across deliberate receiver downtime so a refused write on one UDP flow cannot prevent the browser restart proof from reaching a rebound receiver.
- Constraints: Preserve packet drop behavior, the existing fixture and delivery assertions, the five-second DTLS limits and 90-second browser fixture budget. Preserve production DTLS, dependencies, and browser readiness. The original full check remains failed, the Pion comparison remains not run, and DR-rubaj remains open.
- Affects: `packetLossProxy`, including `retireFlow`, `recordProxyError`, `closing`, `workers`, and `proxyErr`, and the four approved regressions `TestPacketLossProxyContinuesAfterUpstreamWriteFailure`, `TestPacketLossProxyPreservesReplacement`, `TestPacketLossProxyReportsSharedListenerFailure`, and `TestPacketLossProxyDeliversAfterReceiverRestart` in the same test file. Verify the original helper then the candidate in one private `/tmp/jj169b-proxy-retirement.*` runtime. Run the unchanged browser-restart fixture once only after the focused checks pass, record separate outcomes and verified cleanup in the coordination report, and return the diff before committing.



### DI-hubis

- ID: DI-hubis
- Date: 2026-12-27 04:09:18 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Under DR-rubaj and TODO ditaz.3, keep the physical-host recovery proof's network, loss, restart, and exactly-once assertions and explicitly establish its two awareness/UI input states. Re-publish Framework's actual captured older and current replica observations in order through the normal awareness endpoint, using a single fixture publisher. Require the expected local and peer IDs and accepted awareness observation around each capture before judging red or green.
- Intent: Distinguish failure to establish the intended observation from a UI failure after that observation is established. Report network recovery plus controlled stale-to-matching awareness/UI verification. Preserve the earlier failed proof as historical evidence.
- Constraints: Preserve full saved-replica equality, packet-loss behavior, delivery assertions, existing deadlines, and other bridge callers' default readiness gate. No app status injection, product, dependency, or deployment changes. Keep DR-rubaj and the incomplete-frame issue open.
- Affects: `scripts/test-two-host-dtls-recovery.sh`, including `read_local_replica_id`, `publish_recovery_awareness`, `wait_for_recovery_awareness`, `assert_recovery_replica_pair`, and `start_remote_browser`. Add the opt-in `-expect-local-replica-id` and `-expect-peer-replica-id` flags, `ExpectLocalReplicaID`, `ExpectPeerReplicaID`, `browserTransportReadyExpression`, `replicaPairExpression`, and `browserProofSnapshot.matchesReplicaPair` in `cmd/grid-dtls-bridge/main.go`. Add the three approved regressions in `cmd/grid-dtls-bridge/main_test.go`.
- Verification: Run the focused bridge tests and Bash syntax check, then one `DTLS_REMOTE_SSH=cdint make dtls-two-host-recovery-proof`. Use one private `/tmp/jj169b-controlled-recovery.*` root on Framework, the existing `/tmp/ex3.5-dtls-recovery-runtime.*` directories on both hosts, and `/tmp/grid-dtls-bridge-profile-*` profiles on cdint. Record separate results in the coordination report, verify transient cleanup, and retain proof evidence.



### DI-nison

- ID: DI-nison
- Date: 2026-12-27 04:24:27 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Add only `TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges` in `service/browser_startup_test.go` under DR-rubaj and TODO ditaz.3. Drive matching, stale, and matching peer observations through normal local relay awareness. Record both browser indicators before a held document-state refresh completes, after releasing one refresh while stale, and after matching again. Record all phases before judging the indicators.
- Intent: Establish whether awareness alone updates the convergence pill and main status together and whether a later relay-state refresh corrects a mismatch.
- Constraints: Run the original bundle first with fictional content, isolated Chrome, bounded held responses, and explicit release during cleanup. Preserve all existing tests and assertions, the recovery runner and bridge, and the failed physical-host result. Product code, status precedence, and candidate verification require a separate decision.
- Affects: The named Go regression, the coordination report, and one private `/tmp/jj169b-replica-ui-status.*` runtime for pinned inputs and logs. Verify cleanup and preserve DR-rubaj and the incomplete-frame issue.



### DI-donoh

- ID: DI-donoh
- Date: 2026-12-27 04:28:52 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Under DR-rubaj and TODO ditaz.3, use `refreshEditorStatus` and `resolveEditorStatus` to render the browser's convergence evidence and main status from the current inputs. Main status precedence is disconnected, transport error, unsynced or syncing, connecting, failed delivery, replica mismatch, then ready.
- Intent: Resolve the awareness-driven split reproduced under DI-nison without allowing a matching peer observation or a routine status repaint to make an unhealthy connection appear ready.
- Constraints: Ready requires a connected relay reporting ready with no pending edit or higher-priority blocker. Keep active transport errors until an explicit valid recovery transition from the relevant transport. Recomputing awareness or timer-driven state must preserve the higher-priority inputs. Keep all recovery assertions and the failed physical-host result. No physical-host rerun under this decision.
- Affects: `web/src/main.js`, new `web/src/editor-status.js`, new `web/src/editor-status.test.mjs`, and rebuilt `web/app.js`. Run the status unit tests, existing browser build, and candidate `TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges` under the separately approved isolated runtime. Record results before committing. DR-rubaj and the incomplete-frame issue remain open.



### DI-jofol

- ID: DI-jofol
- Date: 2026-12-27 04:35:31 UTC
- Author: jj@thesalleys.com (JJ)
- Status: active
- Decision: Amend DI-donoh under DR-rubaj with client-local awareness transport recovery. Tag the existing error notifications with direction and operation order. Emit `transport-recovered` for a validated same-document HTTP or active-channel awareness snapshot on the receive path, or an accepted HTTP awareness write on the send path. In `web/src/main.js`, update only the corresponding latch for the active client and ignore older completions.
- Intent: Clear a post-startup awareness error on confirmed recovery of the failed path without making selection changes, peer agreement, timer repaint, or socket send masquerade as recovery.
- Constraints: Preserve disconnected, transport error, unsynced/syncing, connecting, failed delivery, replica mismatch, and ready precedence. No wire format or acknowledgment changes. Preserve the DI-nison stale/matching regression and the failed physical-host result. No physical-host rerun.
- Affects: `web/src/relay-awareness.js`, `web/src/main.js`, `web/src/relay-awareness.test.mjs`, `service/browser_startup_test.go`, and rebuilt `web/app.js`. Verify transport recovery tests, both local Chrome regressions, and the existing build, then record results and cleanup before commit review.


## Work items

- [x] ditaz.1 Copy Ex3 into the approved experimental directory.
  Evidence: `14ee434` introduced the Ex3.5 tree under DI-ditaz.
- [ ] ditaz.2 Replace remote WebSocket live carriage with raw DTLS/UDP while
  preserving loopback browser bridge behavior. DI-pirov defines the current
  topology. [DR-rubaj](../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md)
  tracks the remaining acceptance evidence.
- [ ] ditaz.3 Add deterministic DTLS transport and full-feature parity tests.
  The DI-hubis, DI-nison, DI-donoh, and DI-jofol candidate passed the full
  local check, both DI-mafan opt-in reconnect proofs, and all three physical
  two-host proofs. The intermittent incomplete-frame issue remains open
  under DR-rubaj. See the
  [coordination report](../ex3.5-grid-editor-dtls/docs/coordination-169/editor-comparison-status.md).
- [x] ditaz.4 Document configuration, trust boundaries, recovery behavior, and
  verification commands. See the
  [README](../ex3.5-grid-editor-dtls/README.md),
  [architecture guide](../ex3.5-grid-editor-dtls/docs/architecture.md), and
  [test guide](../ex3.5-grid-editor-dtls/docs/testing.md) for DI-pirov.
