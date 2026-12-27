# Testing Ex3.5 decentralized DTLS Grid Editor

This guide explains how to verify Ex3.5 and what each test layer proves. A
passing local suite, a single node's evidence, or a shared-host simulation is
not global PromiseGrid trust proof. Source: `DI-hosit`; `DI-hadil`; `DI-pazis`.

## Run the verification suite

From `ex3.5-grid-editor-dtls/`, run the Go checks:

```bash
go vet ./...
go test ./...
errcheck ./...
```

Run the browser checks from `web/`:

```bash
npm test
npm run build
```

Run the Neovim sidecar build from `cmd/grid-nvim-sidecar/`:

```bash
npm run build
```

The Charm terminal inspector is covered by the Go suite. Its tests exercise
the Bubble Tea model's deterministic relay-entry filters; `go test ./cmd/grid-charm`
is the focused command. It does not require a terminal, live relay, or Gum.

`go test ./tui` covers the terminal workspace's UTF-16 cursor mapping, remote
cursor rendering, menu navigation, relay HTTP dispatch, export confirmation,
Glow dependency guidance, stable typing-presence rendering, and the absence of
an idle animation tick. Those assertions keep
terminal awareness offsets compatible with the Automerge sidecar's JavaScript
string offsets. It also covers Bubbles Help key bindings, List/Table relay
results, File Picker import entry, scrollable Activity Viewport, and Spinner
activation only for real command work. Source: `DI-mutoh`; `DI-tubol`;
`DI-vujub`.

The checked-in VHS tape can be validated from the exercise root with:

```bash
"$(go env GOPATH)/bin/vhs" validate demos/grid-tui-collaboration.tape
```

Run `scripts/record-grid-tui-vhs.sh <tape>` to start an isolated relay and
record a Grid TUI flow. The Bubbles tapes are `grid-tui-help.tape`,
`grid-tui-document-results.tape`, `grid-tui-file-picker.tape`, and
`grid-tui-activity.tape`; each produces matching GIF and MP4 evidence under
`demos/`. VHS needs
its `ttyd` runtime dependency; the launcher reports a missing recorder before
it starts the relay. On this host the recorder uses its project-local
`scripts/ffmpeg` Docker wrapper because the system Snap ffmpeg cannot encode
VHS frame sequences. The GIFs are visual demonstration evidence, not protocol
conformance proof. Source: `DI-mutoh`; `DI-vujub`.

The Go checks cover static diagnostics, deterministic Go tests, and handled Go
errors. Browser tests cover embodiment-local JavaScript behavior; the browser
build verifies the checked-in browser bundle can be rebuilt. The sidecar build
verifies the Neovim helper bundle can be rebuilt. Source: `DI-hosit`.

### Direct DTLS peer transport

`go test ./transport ./service` includes deterministic two-node DTLS checks.
They prove a node can retain a stable certificate fingerprint across restarts,
reject an invite with no fingerprint, establish a real UDP DTLS session with a
pinned peer certificate, exchange an acknowledged message, and ingest a
signed document envelope from one independent node data root into another.
They do not prove Internet reachability through arbitrary NATs; use a LAN,
port forwarding, or a private network such as Tailscale for multi-host demos.
Source: `DI-higom`; `DI-pirov`.

### Direct-node acceptance suite

`service.TestBrowserNodesConvergeThroughDirectDTLS` proves two independent
browser harnesses converge through separate nodes after the nodes exchange
only direct DTLS envelopes. `service.TestBrowserAndNeovimNodesConvergeThroughDirectDTLS`
proves the same path from a browser on one node to the Neovim sidecar on the
other. `service.TestDirectDTLSRetriesAfterLossAndReceiverRestart` starts the
receiver after a sender has already attempted delivery, restarts that receiver,
and verifies persisted envelopes converge without duplication.

`service.TestHeadlessBrowserEditorEditPersistsDocument` uses a real headless
Chrome CodeMirror surface, inserts text only after its document client is
ready, and verifies that the application's persisted document state contains
that edit. `service.TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` uses
two independent app data roots and real Chrome editor surfaces in both
directions: browser A edits, node A sends the signed envelope directly over
DTLS to node B, browser B renders it; then browser B edits and browser A
renders the returned change. The browser-to-its-own-node hop remains the
current browser WebRTC DataChannel implementation. WebRTC is the
DTLS-backed browser transport; the browser does not expose raw-DTLS sockets.
The test proves the inter-node path is direct raw DTLS/UDP.

`service.TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` uses Chrome's
real CodeMirror surface and the real Neovim sidecar in both directions across
two direct-DTLS nodes. `service.TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart`
routes the direct path through a test-only UDP proxy that drops a datagram,
starts the receiver only after the first browser edit, restarts that receiver,
and verifies the browser's persisted envelopes converge without duplication.

The real-browser tests use Chrome DevTools automation with wall-clock ICE
and DTLS timers. The harness waits for both WebRTC channels and the editable
CodeMirror surface. It reports action and teardown errors separately. Chrome
cleanup allows two seconds for graceful close and up to three seconds for
the owned allocator to join within the fixture budget. Sources: `DI-zogub`,
`DI-fozut`.
Run the exact browser/direct-node acceptance group with:

```bash
go test ./service -run 'TestHeadlessBrowser(EditorsConvergeThroughDirectDTLS|AndNeovimConvergeThroughDirectDTLS|DirectDTLSRetriesAfterReceiverRestart)' -count=1
```

### Current reconnect and restart regressions

Run the local-relay reconnect proofs with Chrome installed. These two tests
are opt-in and use fictional content. They require both browser texts to
match independent accepted-feed replay, including after restarting from an
older snapshot. Pending edits are scoped to an open tab. The Go receipt and
browser JavaScript tests also cover duplicate retries, lost acknowledgments,
and preserving pending edits when sending fails or authorization expires.
Source: `DI-mafan`.

```bash
GRID_EDITOR_RECONNECT_PROOF=1 go test ./service -run '^TestHeadlessBrowsers(ReplayOfflineEditsIntoAcceptedFeed|RecoverFromOlderSnapshotAfterRelayRestart)$' -count=1 -v
go test ./service -run '^TestPostSyncReturnsFirstLocalReceiptAcrossRetryAndRestart$' -count=1
(cd web && npm test)
```

For live snapshot freshness, the HTTP and browser checks cover startup
deferral, acknowledgment gating, in-flight publication conflicts, cursor
validation and idempotency, and preservation of the prior snapshot on
conflict. The cold-restart test compares the exact accepted Neovim record
and its inclusive replay boundary, then checks fresh-browser rendering with
the old browser closed and the other node offline. A deliberately stale
snapshot and successful recovery are reported separately. Sources:
`DI-tonad`, `DI-pataz`.

```bash
go test ./service -run '^(TestCheckedSnapshotCursor|TestHeadlessBrowserPublishesDeferredSnapshotAfterCatchUp)$' -count=1 -v
go test ./service -run '^TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart$' -count=1 -v
```

Run the direct-DTLS transport, durable queue, and test harness checks from
the exercise root. The packet-loss proxy tests cover retiring a failed flow,
preserving a replacement, surfacing shared-listener errors, and accepting
the exact envelope once after same-endpoint and same-identity restart. The
browser-restart fixture checks persistence, the receiving node's accepted
feed, and final rendering. Sources: `DI-bulur`, `DI-dirav`, `DI-hufif`,
`DI-parul`.

```bash
go test ./transport -run '^Test(DTLSSend(ReturnsPeerReceipt|TimesOutWaitingForReceipt|CancelsWaitingForReceipt)|DTLSReceiver(WaitsForSenderClose|SkipsWaitAfterReceiptWriteFailure))$' -count=1 -v
go test ./service -run '^Test(DirectDTLS(ReceiptTimeoutPreservesQueuedEnvelope|ShutdownWaitsForUDPRelease|QueuesNewEnvelopeBetweenAttemptsAndDeliversAfterRestart)|PeerDeliveryPagePreservesRacingAppend|DTLSDeliveryLedgerAddPreservesStateOnWriteFailure)$' -count=1 -v
go test ./service -run '^Test(PacketLossProxy(ContinuesAfterUpstreamWriteFailure|PreservesReplacement|ReportsSharedListenerFailure|DeliversAfterReceiverRestart)|CloseHeadlessBrowser)$' -count=1 -v -timeout=90s
go test ./service -run '^TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart$' -count=1 -v -timeout=90s
```

The [coordination report](coordination-169/editor-comparison-status.md)
records the original proxy failure, candidate regression passes, the
individual browser-restart pass, and full-check outcomes separately. The
[full check at 71b4c8c](coordination-169/editor-comparison-status.md#full-make-check-at-71b4c8c)
passed. The earlier failed runs remain recorded.
[DR-rubaj](../../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md) remains
open. The incomplete-frame issue remains open, and the Pion version
comparison has not run.

### Scriptable meeting-document lifecycle

`service.TestDocumentCreatePersistsEditableReplicaAndReviewSnapshot` proves a
Markdown import creates an ordinary durable Automerge replica, retries safely
with an idempotency key, survives node restart, and retains an immutable review
snapshot after the live document changes. It also proves snapshot export is
the original reviewed text, not a publication or replacement of the live
document. `service.TestDocumentLifecycleRemoteCapabilityCreatesAndSnapshots`
proves a remote DataTracker-authorized actor must first obtain a short-lived
capability and can then create a document, freeze a snapshot, discover the
document, and export the snapshot. An unauthenticated remote caller is
rejected without creating a document or snapshot.

`service.TestHeadlessBrowserOpensImportedDocumentFromFreshProfile` creates an
import through the lifecycle API and opens it in a real clean Chrome profile.
`service.TestHeadlessBrowserEditsImportedDocumentAfterReviewSnapshot` freezes
the imported document, edits it through that Chrome editor, and proves the
reviewed snapshot still exports the original text.
`service.TestHeadlessBrowserOpensImportedDocumentAfterDirectDTLSDelivery` and
`service.TestNeovimSidecarOpensImportedDocumentAfterDirectDTLSDelivery` create
the import on node A, deliver its initial signed change only over direct
DTLS/UDP to node B, then require a fresh browser and the real Neovim sidecar
on node B to read the exact Markdown source. The browser/direct-DTLS test
then edits from node B after node A freezes a reviewed snapshot and verifies
the snapshot still exports the original Markdown.

### Safe DataTracker browser handoff

`service.TestBrowserHandoffIsOneTimeBoundAndDocumentScoped` is the endpoint
acceptance proof for the server-to-server handoff contract. It requires the
bootstrap credential in `X-Grid-Access-Token` (and rejects the legacy query
shape), proves one successful exchange, replay rejection, expiry rejection,
participant and document mismatch rejection, and document-scoped capability
enforcement. It also inspects browser-facing HTML, the generated URL, durable
lifecycle state, admission diagnostics, message logs, and observation logs to
prove neither the bootstrap value nor an opaque handoff value leaks there.
The browser JavaScript companion test,
`web/src/live-transport.test.mjs`, verifies the exchange sends only the opaque
handoff and participant ID, sends no bootstrap header, and performs no browser
storage write. Existing lifecycle create/snapshot/export preservation remains
covered by `service.TestDocumentLifecycleRemoteCapabilityCreatesAndSnapshots`.

Run the focused contract suite from the exercise root:

```bash
go test ./service -run 'Test(BrowserHandoffIsOneTimeBoundAndDocumentScoped|EmbeddedBrowserHandoffProtectsDraftReads|DocumentLifecycleRemoteCapabilityCreatesAndSnapshots)' -count=1
(cd web && npm test)
```

The exact provider request/response contract is in
[browser-handoff-api.md](browser-handoff-api.md). Source: `DI-sokor`.

`service.TestEmbeddedBrowserHandoffProtectsDraftReads` checks the compact
handoff URL, configured frame policy, restricted permission set, and remote
draft reads, including a loopback request and a token for another document.
A browser deployment check should also start at an actual Datatracker
session page, open the workspace, type in the compact frame, and verify that
an edit from another relay arrives through direct DTLS. Freeze a snapshot
before the peer edit, compare the exported bytes afterward, and reload the
frame to check handoff renewal. Use fictional minutes. Source: `DI-mukuf`.

#### HTTPS staging with Datatracker

Record the Git revisions of Datatracker and Grid Editor before testing.
Prepare a separate Datatracker deployment and database. Build Datatracker's
legacy static assets with `npm run legacy:build` so the collaborative-minutes
workspace script is served with the rest of the site. Build the relay from
the selected Ex3.5 revision. Use fictional Markdown minutes linked to a
session and two fictional accounts with the same test role in different
groups. Source: `DI-gofup`; `DI-vogun`; `DI-mukuf`.

Use HTTPS on both the Datatracker and editor origins. Configure the relay's
`--embed-parent-origin` flag with the Datatracker origin, including the port
when it is nonstandard. Configure `GRID_EDITOR_BASE_URL` with the browser-
reachable HTTPS editor origin, and configure the existing server-only
bootstrap credential resolver and per-action roles. If a reverse proxy
terminates TLS, it needs to convey the public host and HTTPS scheme to the
relay so the handoff URL names the expected editor origin. The Datatracker
server and the test browser must trust the editor certificate. Use a staging
CA or a trusted certificate for the selected origins. Source: `DI-sokor`;
`DI-bonub`; `DI-mukuf`.

1. Sign in normally to Datatracker as the chair of the group that owns the
   minutes. Open **Collaborative minutes** from the session's minutes row.
2. Start collaboration. Confirm the browser stays on the Datatracker HTTPS
   page and the compact editor loads on the configured HTTPS origin.
3. Freeze a snapshot and download its Markdown. Record the SHA-256 of those
   bytes locally.
4. Open the live document on a separate Ex3.5 relay connected over direct
   DTLS and enter an edit. Confirm it reaches the embedded editor. Bypass
   the browser cache for the second download, require HTTP 200, and compare
   its hash with the first download.
5. Reload the iframe. Confirm the host authorizes a fresh handoff and the
   live draft includes the peer edit. Preserve only sanitized results.
6. Sign in as the chair of an unrelated group and verify that the session
   page omits the workspace link. Its workspace and reviewed-export requests
   should return HTTP 403. Check unauthorized draft reads separately with
   the focused Ex3.5 contract test above.

Record which migration and static build commands ran, whether the browsers
and relays shared a physical host, and whether any fixture settings differed
from the deployed configuration. Remove temporary credentials, browser
profiles, and fixture data after verification. Source: `DI-vogun`;
`DI-mukuf`.

**Recorded run, 2026-12-21.** Grid Examples `b7a8dfa72fe7` and the
`computerscienceiscool/datatracker` fork at `f10339df9dbb` passed with Chrome,
Caddy, PostgreSQL 17, and two Ex3.5 relays on one physical host. Datatracker
and the editor used separate HTTPS origins with a local staging CA. The
owning-group chair signed in through Datatracker, imported the minutes, and
opened the compact editor. An edit from a standalone browser on the second
relay reached the iframe over direct relay-to-relay DTLS. Both reviewed-export
requests returned HTTP 200 with identical bytes, and the live draft reopened
after an iframe reload. The unrelated chair saw no workspace link and got
HTTP 403 from the workspace and reviewed-export endpoints.

Datatracker's `manage.py check` passed with configured checks silenced. On
the empty fixture database, `manage.py migrate --noinput` stopped at
`name.0006_feedbacktypename_data`, which expects seeded reference rows. The
browser run used Django's test-style migration override with
`manage.py migrate --noinput --run-syncdb` and fictional fixtures. It rebuilt
the workspace JavaScript with Datatracker's Parcel configuration and reused
the other static assets from an existing build. The scope was the local
HTTPS collaboration workflow. A standard database migration, public
publication, and deployment to a remote host remain outside that run.
Source: `DI-vogun`; `DI-bonub`; `DI-mukuf`.

#### Datatracker profile names in presence

Update the relay before enabling Datatracker's optional `display_name` handoff
field. Sign in as two distinct authorized Datatracker users with different
preferred profile names. Open the same draft in separate browser profiles.
Check that each editor shows the signed-in person's name on the **you** badge
and the other person's name on a **live** badge. Reload one iframe and check
the names again. A host that omits the field can still open the editor and
uses the generic label. Source: `DI-lifir`.

**Recorded run, 2026-12-21.** Two fictional owning-group chairs in separate
Chrome profiles saw each other's names and live status on the same local
Datatracker draft. After one iframe reloaded, both names appeared again.

Run the focused lifecycle proof with:

```bash
go test ./service -run 'Test(Document(CreatePersistsEditableReplicaAndReviewSnapshot|HTTPCreateAndSnapshotExport|LifecycleRemoteCapabilityCreatesAndSnapshots)|HeadlessBrowser(EditsImportedDocumentAfterReviewSnapshot|OpensImportedDocument(FromFreshProfile|AfterDirectDTLSDelivery))|NeovimSidecarOpensImportedDocumentAfterDirectDTLSDelivery)' -count=1
go test ./cmd/grid-editor -count=1
```

The command tests prove `.md` source-format selection, source preservation,
stdin create with one-JSON-object stdout, explicit format requirements for
extensionless input, snapshot-ID/URL export construction, atomic export
output, content-only stdout export, and dry-run validation without an HTTP
mutation. They do not claim HTML or Word import conversion support. Source:
`DI-gofup`.

Run `make dtls-docker-proof` (or `scripts/test-two-host-dtls.sh docker`) to automate a reproducible,
internal-Docker-network proof with two separate node containers, independent
data roots, and direct DTLS/UDP as their only inter-node route. This is a
network-namespace deployment proof, not a claim that two physical hosts or
Tailscale have been exercised.

Run `scripts/test-two-host-dtls.sh ssh` with `DTLS_REMOTE_SSH` and
`DTLS_REMOTE_ROOT` to exercise the documented Tailscale/private-network path
against a reachable second host. This real-host proof passed on 2026-12-12.
The script is intentionally not silently skipped, so every different
private-network deployment has reproducible evidence rather than an
assumption that Docker simulation covers it.

### Physical-host acceptance proofs

The following commands require `DTLS_REMOTE_SSH` to identify a reachable
second Tailscale host. Each creates fresh relay data roots and browser profiles,
uses direct raw DTLS/UDP as its only inter-node route, stores evidence below a
new `/tmp/ex3.5-dtls-*-proof.*` directory, and removes only the temporary
processes it launched:

```bash
DTLS_REMOTE_SSH=cdint make dtls-two-host-acceptance-proof
```

The aggregate target runs the three focused commands in order. To investigate
one failure without rerunning the others, use `dtls-two-host-browser-proof`,
`dtls-two-host-neovim-browser-proof`, or `dtls-two-host-recovery-proof`
directly.

`dtls-two-host-browser-proof` starts headed Chrome on Framework and cdint,
applies browser edits in both directions, then requires equal rendered-text
and Automerge-replica hashes. Its DOM and screenshot artifacts also require
Framework's `#1d6fd6` and cdint's `#d66f1d` name/color presence evidence.
Each captured browser must show a local replica identifier, a peer-observed
replica identifier equal to it, a green `converged with 1 peer` pill, and a
green main status; the harness rejects a stale `not converged` status even if
the document text has already matched.

`dtls-two-host-neovim-browser-proof` drives the actual Grid Editor Neovim
plugin on Framework with `nvim --headless` and a headed Chrome session on
cdint. It requires bidirectional text and replica convergence plus the
browser's Framework/cdint color-aware presence evidence. This proves the
plugin integration but is not a normal visible Neovim-window usability test.

`dtls-two-host-recovery-proof` routes Framework's direct DTLS packets through
a test-only UDP loss-and-duplicate proxy. It requires the proxy to record
dropped and duplicated packets, then replays the exact accepted signed
document envelope through a fresh direct-DTLS session and requires cdint's
document count to remain one,
then stops cdint's relay while Framework writes again. Before restart, it
captures and asserts a persisted delivery ledger with a failed retry and a
pending envelope. After restart, it requires equal text and replica bytes,
exactly two durable document messages at each node (deduplication after the
injected duplicate), and two fresh headed cdint browser sessions that render
the restarted text. Before each browser capture, the fixture publishes a
controlled Framework awareness observation using the older, then the current,
replica ID captured in Framework's browser. It verifies the exact observation
and expected IDs before judging each capture. Both status indicators must
show red for the stale pair and green for the matching pair. The proof covers
network recovery and the UI's response to those controlled observations on
the documented two-host/Tailscale path. Natural restart timing, arbitrary NAT
traversal, and public-Internet reachability are outside its coverage.
Sources: `DI-pirov`, `DI-hubis`, and `DI-donoh`.

Run the awareness transport tests and the two local Chrome status regressions
after changing awareness or status behavior:

```bash
node --test web/src/relay-awareness.test.mjs web/src/editor-status.test.mjs
make web-build
go test ./service -run '^TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges$' -count=1 -v -timeout=90s
go test ./service -run '^TestHeadlessBrowserClearsAwarenessErrorAfterConfirmedRecovery$' -count=1 -v -timeout=90s
```

The first Chrome regression verifies both indicators through matching, stale,
and matching replica observations, including while periodic state responses
are held. The second verifies that an older successful awareness read cannot
clear a newer receive failure, that a newer successful read clears only
receive, and that an accepted awareness POST clears the outstanding send
failure. Local selection and timer rerenders leave the transport errors
latched. Sources: `DI-nison`, `DI-donoh`, and `DI-jofol`.

## Test layers and their claims

### Source-derived protocol publication

`protocol.TestProfileInventoryMatchesPublishedDocuments` derives every pCID
from the exact five `protocols/*.md` source files and checks both
`docs/architecture.md` and `CHANGELOG.md`. It proves those documents match the
current local drafts; it does not claim frozen upstream specifications or
automatic independent-peer interoperability. Source: `DI-dilav`; `DI-hadil`.

### Relay-local evidence and admission boundaries

Focused service/store tests verify that a bounded malformed or otherwise
rejected peer envelope is retained in the observing relay's CAS, produces one
`observations.jsonl` record per receipt, and stays out of accepted message
replay and peer feed. They also verify that remote-admission denials produce
non-secret `admission-diagnostics.jsonl` records without accepted messages or
bearer/bootstrap retention.

These are relay-local facts. They do not prove another participant's intent or
globally invalidate a pCID. Source: `DI-pazis`; `DI-darif`; `DI-lozut`.

### Published-version restore

Restore tests require an exact published manifest for the same document and
one accepted `restore-published-version` envelope carrying the exact Automerge
change projected into the sync feed. They cover malformed input, capability
denial, restart replay, and the fact that concurrent changes can merge with a
restore-derived state. They do not claim owner/admin authority, destructive
rollback, byte-identical output under concurrency, or frozen-spec
interoperability. Source: `DI-hihok`; `DI-tibum`; `DI-nihiz`.

### Decentralized collaboration and embodiments

Existing `service/interoperability_test.go`, WebRTC/browser tests, WebSocket
sidecar tests, and
headless browser startup tests cover browser/Neovim behavior, relay exchange,
late join, live carriage, and private-session hardening. Browser JavaScript
tests cover storage fallback and startup recovery; the sidecar build covers its
embodiment-local helper.

The browser startup proof records a WebRTC offer plus DataChannel readiness
separately from the rendered transport label. Its normal late-join and
injected stale-blank-snapshot cases both require the document to render from
the live DataChannel after the initial relay state is prepared. These are
observations from an isolated test browser and relay; they neither change
pCID-selected payload meaning nor establish a network-wide transport
guarantee. Source: `DI-gofut`; `DI-raron`.

The fresh-document regression opens a previously unknown, empty document ID in
an isolated real browser and requires the document-sync WebRTC DataChannel plus a ready,
editable CodeMirror surface. A separate unit test proves the awareness client
does not wait for a first remote-awareness snapshot before it reports its
socket connection established.

`tui/integration_test.go` extends that proof through the actual Grid TUI
sidecar process. `TestBrowserAndGridTUIConvergeOnFreshDocument` requires a
browser-written document update plus browser name, color, typing state, and
cursor to reach the Grid TUI model and rendered terminal surface.
`TestGridTUIClientsConvergeOnFreshDocument` requires the same document and
awareness convergence between two independent Grid TUI sidecars. Both tests
use an isolated relay root and only loopback test processes. Run the focused
proof with:

```bash
go test ./tui -run 'Test(BrowserAndGridTUI|GridTUIClients)ConvergeOnFreshDocument' -count=1
```

These tests prove Ex3's current browser and terminal embodiments honor the
same local-draft relay path in the isolated test topology. They do not claim
frozen-spec interoperability, a network-wide transport guarantee, or identity
authority beyond the tested presentation fields. Source: `DI-gufuj`.

Together these tests cover Ex3's current decentralized collaboration paths.
They do not define general key rotation, delegation, cross-relay role
recognition, or person identity. Source: `DI-dilav`; `DI-hadil`.

## Test data, topology, and private-browser boundary

Go tests use `t.TempDir()` for relay roots, identities, CAS directories,
observations, and admission diagnostics. Each root is isolated and
automatically removed by the Go test framework. It is test data, not shared
production evidence.

One host can run one logical relay node or simulate several decentralized nodes
with separate relay processes, keys, and data roots. Separate roots preserve
each relay's local evidence and identity even when a test host is shared.

Automated browser storage fallback, late-join, and blank-snapshot recovery are
covered. Browser-level verification has also passed with isolated normal and
incognito Chrome sessions using one isolated relay, including convergence in
both directions. The check used local DevTools and native browser input rather
than a human-driven usability review; its exact evidence is in the completed
[TODO tamuk](../TODO/TODO-tamuk-grid-editor-private-browser-document-sync.md).
Source: `DI-hosit`; `DI-figak`; `DI-hadil`; `DI-sodoj`.

## Related documents

- [Implementation scope declaration](../CHANGELOG.md)
- [Architecture overview](architecture.md)
- [README](../README.md)
- [Private-browser TODO](../TODO/TODO-tamuk-grid-editor-private-browser-document-sync.md)
