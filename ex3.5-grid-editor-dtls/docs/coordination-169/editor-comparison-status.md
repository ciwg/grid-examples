# Stream B editor comparison

**Status:** DI-mafan implemented and verified for open-tab reconnect to the local relay. Full-suite direct-DTLS qualification remains open. This report covers 26-09 TODO 169 Stream B and 26-09 TODO 167. The findings are from automated experiments in isolated services.

## Baseline

- Git root is `/home/jj/lab/cswg/grid-examples`. The working directory is its `ex3.5-grid-editor-dtls` subdirectory.
- Branch `jj/collab-editor-scriptable-lifecycle` started at `9364d0694291fadbc32176533ff76e5d69d94f7f`. The local branch tracks the same branch on `git@github.com:ciwg/grid-examples.git`.
- The initial working-tree inventory showed only the existing untracked `TEMP-HANDOFF.md`.
- The Stream B handoff, 26-09 TODOs 169 and 167, parent repository guidelines, Ex3.5 README, and test guide define the scope. Existing decisions distinguish Markdown import, frozen review snapshots, publication, and restore as a new change in the existing document (DI-gofup, DI-hihok, DI-tibum, DI-nihiz).
- Docker inventory identified the shared HedgeDoc application image tag as `quay.io/hedgedoc/hedgedoc:1.12.3` with a PostgreSQL 17 Alpine companion. The comparison will use separate state.
- The local HedgeDoc image digest is `sha256:9e5b57ef05b476d2e849042d7915872410a667380c1c29231ff17456e78897a2`. The cached PostgreSQL image digest is `sha256:526f86d93c6ea08fd3f1fe5605650cacc781b2c6013169a0ad8f42c7d3d84f32`. A listener check found no TCP listeners in the Stream B range 18120–18129 at inventory time.

## First experiment

Use one fictional UTF-8 Markdown document with headings, a table, task boxes, Unicode, a link, and two slide references. Keep source ID and export time in a sidecar. Compare the input and exported bytes, then check each element and link target. Use separate browser profiles to test collaboration and disconnection. Record reopening and retained history, then compare importing a publication into a new document with restoring it in the same document.

Read-only inspection confirmed that Ex3.5 has a headless import-and-review-snapshot test, separate publication and restore tests, and browser-local saved versions. The existing checks inform the experiment.

The first import check passed in both isolated instances. Ex3.5 `POST /api/documents` and review snapshot creation returned 201, and its Markdown export returned 200. HedgeDoc `POST /new` returned 302 to the created note and `GET /{note}/download` returned 200. Both exports were identical to the 422-byte input, with SHA-256 `2079ae9db2ec166123a1e410d72725b09aec210c0946c7b1a73c4274fbc60fc1`. Headings, three table rows, both task boxes, Unicode, link query and fragment, and both slide fragment targets therefore survived. This check records Markdown preservation. The fictional source ID and export time were supplied only in the separate sidecar.

The isolated HedgeDoc package reports version 1.12.3 and Socket.IO 4.8.4. Its `lib/realtime.js` instantiates `ot.EditorSocketIOServer` and its CodeMirror 5 browser code uses `ot.EditorClient`. The browser disconnect handler sets the editor read-only. Ex3.5 uses CodeMirror and Automerge, per the checked-in browser dependencies and README.

## Results by editor

| Feature | Ex3.5 standalone at `9364d06` | HedgeDoc 1.12.3 |
| --- | --- | --- |
| Markdown import and export | Exact UTF-8 bytes preserved through import and frozen Markdown export. | Exact UTF-8 bytes preserved through `/new` and `/download`. |
| Online collaboration | Both Chromium profiles received the other profile's edit. | Both Chromium profiles received the other profile's edit. |
| Separate sections while B is disconnected | A and B each edited locally. B eventually received A's edit. A did not receive B's edit during the 14-second reconnection check or the 9-second comparison after B reloaded. | B became read-only and its attempted edit did not enter the note. After reconnection both profiles showed A's edit. |
| Same paragraph while B is disconnected | Both edits appeared on B after reconnect. A still lacked B's edit at the end of both checks. This was partial reconciliation rather than convergence. | B was read-only again. Both profiles showed A's edit after reconnection. This establishes catch-up, with no pair of overlapping offline edits to merge. |
| Reopen, restart, and history | The restarted relay and a fresh profile showed all six markers, including both from B. The relay's saved replica contained eight Automerge changes. Replaying the five accepted sync records from the browser's initial seed gave six changes and neither offline B marker. The snapshot and replayable feed therefore retained different edit sets in this run. | An app-container restart kept the edited Markdown. `/revision` returned one saved revision whose `/revision/{time}` contained the original fixture, with patch and authorship fields. Source inspection confirmed Operational Transformation over Socket.IO rather than CRDT replication. |
| Named version | `Cedar reviewed` survived reload in the profile that saved it. A fresh profile showed no saved versions for the same document. The published version was available in the fresh profile. | The original saved revision could be fetched after app restart and selected in the editor's revision dialog. |
| Frozen review and published read | The explicit review snapshot and the named published exchange both retained the original hash after the later live edit and relay restart. The publication returned 200 and the manifest was readable from a fresh browser request context. The published replica had two Automerge changes, including initialization. | `/publish` redirected to a published URL whose Markdown download and a fresh rendered page reflected the later live edit. The same URL reflected the earlier text again after Revert. A saved revision provided the stable historical bytes. |
| Restore and import as new | Browser Restore returned 200 and kept the original document ID. Import Exchange produced a different ID with the published text. After restart the original sync feed had three records and the imported feed had one. | Browser Revision → Revert changed the original note to the earlier revision. Posting those same revision bytes to `/new` returned 302 to a distinct note with identical text and one initial revision of its own. |
| Upstream provenance and approval | Text import began an editor-local history. The fixture source ID and timestamp stayed in the sidecar. The tested frozen and published bytes establish a stable artifact for review workflows. | Text import began a HedgeDoc-local history. The sidecar retained the same provenance. Official Datatracker approval and public-site publication were outside both tests. |

## Reproduction and evidence

1. Use UTF-8 with LF line endings and a final newline. The 422-byte source appears below. The generated provenance sidecar used `source_id` `fictional-cedar-relay-169b`, `exported_at` `2026-12-25T00:00:00Z` as a fictional fixture field, and stated that source revisions were unavailable.
2. Start `grid-relay --listen 127.0.0.1:18120 --data-root <private-state>` and a separate HedgeDoc 1.12.3 instance at loopback 18121 with its own PostgreSQL database and anonymous editing enabled for the fictional notes. Import Ex3.5 through `POST /api/documents` with `format: markdown`, freeze through `POST /api/documents/{id}/snapshots`, and compare `GET /api/snapshots/{id}/export?format=markdown` with HedgeDoc's raw `text/markdown` POST to `/new` followed by `GET /{note}/download`.
3. Use two independent persistent Chromium profiles per editor. Apply `A-ONLINE` and `B-ONLINE` through CodeMirror and observe the remote editor text. Set B offline through Chromium network emulation and explicitly close its tracked WebSocket and WebRTC transports. Add `A-SEPARATE` and `B-SEPARATE` to different sections, then repeat with `A-SAME` and `B-SAME` on the same initial paragraph. Use the real CodeMirror edit APIs while editable, and try keyboard input during the HedgeDoc read-only state. Read back exact document state from the editor, since Ex3.5's rendered DOM includes presence decorations.
4. Restart the isolated Ex3.5 relay with the same state directory and restart only the isolated HedgeDoc app against its same PostgreSQL database. Reopen in a fresh profile. For Ex3.5 compare `/api/local/documents/{id}/state` against applying `/api/local/documents/{id}/sync?since=0&limit=256` from the same Automerge seed as `web/src/automerge-relay.js`. For HedgeDoc compare `/download`, `/revision`, and `/revision/{time}`.
5. In a separate Ex3.5 fixture freeze the original review, save a named browser version, and publish that version from Export / Exchange. Append `AFTER-REVIEW`, confirm it reaches a later live snapshot, then re-fetch the original snapshot and manifest. Verify Restore and Import Exchange via the browser actions. In HedgeDoc create a separate note, open `/publish`, append the same marker and re-fetch the public URL and `/download`. Revert a saved revision in the revision dialog and re-import the revision's Markdown into a new note.

Original source, initial Ex3.5 and HedgeDoc exports, original Ex3.5 review and publication before and after later edits, and the saved HedgeDoc revision all had SHA-256 `2079ae9db2ec166123a1e410d72725b09aec210c0946c7b1a73c4274fbc60fc1`. HedgeDoc's published Markdown with the later live edit had SHA-256 `7f9933263a5775f785bb60d87c85da4866e17036b41ab3006d1cb069470e9557`. Its Revert brought the public export back to the original hash.

The exploratory automation and raw evidence were temporary. This report retains the reproducible steps, fixture, hashes, observed limits, and test results. Existing regression checks also passed with exit 0:

```sh
go test ./service -run 'Test(DocumentHTTPCreateAndSnapshotExport|ServerPublishesAndResolvesExchangeManifest|RestorePublishedVersionAppendsOneReplayableSyncRecord|HeadlessBrowserEditsImportedDocumentAfterReviewSnapshot)$' -count=1
```

```markdown
# Cedar Relay workshop minutes

## Arrival

Initial shared paragraph.

| Name | Assignment |
| --- | --- |
| Zoë 李 | Samples |
| Iñaki | Notes |
| Αλκή | Review |

- [x] Room ready
- [ ] Review pending

[Project information](https://example.invalid/cedar?topic=minutes#intro)

## Review

[Slides 1–4](https://example.invalid/decks/cedar.pdf#page=1)
[Slides 5–8](https://example.invalid/decks/cedar.pdf#page=5)
```

## Implications and remaining work

For Datatracker minutes, use Markdown as the interchange artifact and retain the source ID, export time, and any available upstream revision identifiers in a sidecar. Freeze and verify the selected review export before any separate publication action (DI-gofup, DI-bonub). Treat Ex3.5 offline edits as unresolved until both browsers agree and the accepted relay history contains them. HedgeDoc's live published view is suitable for viewing the current note. Its revision download is the better comparison with a frozen export.

The smallest Ex3.5 follow-up is to keep an unsent Automerge change pending until the existing relay acknowledges it, resend it in causal order when transport returns, and make the unshared state visible until acknowledgment. Add a two-browser regression against both the rendered contents and accepted feed. The failed-send branch in `web/src/automerge-relay.js` currently decrements the pending count and emits an error. A recovering browser's later snapshot cannot be used as the acceptance check. This comparison makes no new offline behavior decision and has no product-code edits. Hosted iframe renewal, expired authorization, long outages, and cross-relay delivery were outside this local experiment. No request for a Datatracker contract change or Stream A action is needed from these results.

## Runtime and coordination

The approved temporary directory was `/tmp/jj169b.YUu10N`. The isolated Ex3.5 relay used port 18120 and HedgeDoc used 18121. The relay was stopped and both isolated containers, their anonymous volumes, the `jj169b-yuu10n` Docker network, and the temporary directory were removed. A subsequent check found both test ports free and the two shared HedgeDoc containers still running. Vesta, Datatracker, Workslides, mapper, and the central tracker stayed outside the experiment.

Git destination verified before publication: `git@github.com:ciwg/grid-examples.git`, branch `jj/collab-editor-scriptable-lifecycle`, upstream baseline `9364d06`. This comparison contributes only the report. The existing untracked `TEMP-HANDOFF.md` was left outside the staged paths.

The comparison evidence commit `85a1507db751a620fbb3f87bbf8bc4c5606ce647` was pushed successfully to that branch. Local HEAD and its upstream agreed at verification.

## Follow-up regression for 26-09 TODO 167

`TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed` in `service/browser_startup_test.go` uses two Chrome profiles and the actual WebRTC browser path. With Bob's profile offline and its peer connections closed, Alice and Bob independently edit the same paragraph and separate sections. After network recovery the test requires both browser documents and a replay of the relay's accepted change feed to contain every edit and agree exactly. Replay applies the accepted Automerge changes to the editor's initial seed. It reads neither the relay snapshot nor the browser cache.

```sh
GRID_EDITOR_RECONNECT_PROOF=1 go test ./service \
  -run '^TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed$' -count=1 -v
```

The final opt-in run exited 1 after 23.45 seconds. These are the exact two failing assertions, with `\n` denoting a line break:

```text
browser convergence failed: Alice="Shared paragraph A-ONLINE B-ONLINE A-SAME\nAlice section A-SEPARATE\nBob section\n" Bob="Shared paragraph A-ONLINE B-ONLINE A-SAME B-SAME\nAlice section A-SEPARATE\nBob section B-SEPARATE\n"
accepted feed replay failed (5 records): "Shared paragraph A-ONLINE B-ONLINE A-SAME\nAlice section A-SEPARATE\nBob section\n"
```

Both existing headless checks for startup and editing after a review snapshot passed. With the opt-in variable unset the reconnect regression is skipped. Its test workspace `/tmp/jj169b-reconnect.znXdZO` was removed. 26-09 TODO 167 remains open. Product implementation and Datatracker were outside the regression change.

The next step at that checkpoint was to record the reconnect retry and acknowledgment design for decision framing.

## DI-mafan implementation and verification

[DI-mafan](../../TODO/TODO-gofup-scriptable-collaborative-document-lifecycle.md#di-mafan) records the approved Alternative 2 from [TE-rozoj](../thought-experiments/TE-rozoj-editor-reconnect-retry.md). The browser retains exact Automerge changes in creation order for the open tab and clears a change when a matching accepted receipt or feed record arrives. The authorized local relay atomically returns the first receipt for an exact retry, including after restart. Recovery sends omit snapshots. A reopened browser loads the older accepted snapshot and replays the accepted suffix. This delivery covers Ex3.5's open-tab local-relay path. The 26-09 coordination update is recorded separately in `d4f35ad`.

### Passing checks

Run these commands from `ex3.5-grid-editor-dtls`. The isolated verification directory supplied temporary browser profiles, relay state, and caches. The commands below omit those machine-specific environment paths.

```sh
GRID_EDITOR_RECONNECT_PROOF=1 go test ./service \
  -run '^(TestHeadlessBrowsers(ReplayOfflineEditsIntoAcceptedFeed|RecoverFromOlderSnapshotAfterRelayRestart)|TestPostSyncReturnsFirstLocalReceiptAcrossRetryAndRestart)$' \
  -count=1 -v -timeout=90s
npm --prefix web test
npm --prefix web run build
go test ./... -skip 'DirectDTLS|TestDTLSSendReturnsPeerReceipt'
go vet ./...
errcheck ./...
git diff --check
```

- The reconnect regression passed. Both browsers and independent replay of seven accepted records returned exactly this text. Bob's two offline submissions each had one accepted record.

  ```text
  Shared paragraph A-ONLINE B-ONLINE A-SAME B-SAME
  Alice section A-SEPARATE
  Bob section B-SEPARATE
  ```

- The restart regression passed in a separate fixture. Both browsers and the full accepted-feed replay agreed before restart. Both reopened browsers started at snapshot cursor 17 and recovered four later accepted changes. One browser used a fresh profile.
- The relay test passed with eight concurrent submissions of the same change. A retry after restart returned the original receipt and preserved the newer snapshot. The 99 browser unit tests passed, including failed sends, lost acknowledgments, causal drain, and an expired grant.
- The scoped Go suite, browser bundle build, `go vet`, `errcheck`, and diff check exited 0. A three-iteration focused batch passed the first two iterations and reached its 90-second overall limit during the third. The final single-iteration command above then passed all three tests.
- Decision compliance, comment preservation, and DI provenance passed for the approved local-relay scope. The approved `/tmp/jj169b-retry.*` verification directory was removed after the run.

### Full Go suite remains failing

The initial `go test ./...` run failed in direct-DTLS checks. A full rerun with `go test ./... -count=1 -timeout=90s` reported:

| Test | Result |
| --- | --- |
| `TestHeadlessBrowserOpensImportedDocumentAfterDirectDTLSDelivery` | One direct-DTLS sync message received, at least two expected. |
| `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` | One direct-DTLS sync message received, at least two expected. |
| `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` | Chrome direct-DTLS session exceeded its context deadline. |
| `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` | Receiver restart could not bind its loopback UDP address because it was already in use. |
| `TestHeadlessBrowserLateJoinRendersSharedText` | Listed as running when the service test process hit the 90-second suite timeout. |

The initial run also reported a UDP bind failure in `TestDirectDTLSRetriesAfterLossAndReceiverRestart` and `send: read direct peer receipt: EOF` in `TestDTLSSendReturnsPeerReceipt`. Only the receipt EOF reproduced on the unchanged baseline `3633a67`. The isolated baseline rerun of the direct-DTLS import test passed. The baseline did not establish the cause or prior status of the other failures or the full-suite timeout.

The coordinator reviewed commit `6342197` and closed the approved local-relay checkpoint. The preceding baseline statement describes evidence available at that checkpoint.

## December 26 direct-DTLS investigation

Compared the pushed implementation `6342197d61a278b706caa510beb9ee30f9349977` and baseline `3633a67` without changing either revision. Direct-DTLS qualification remains open under [DR-rubaj](../../../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md), TODO ditaz.2/ditaz.3. This investigation covers the local direct-peer fixtures with fictional content. The DI-mafan checkpoint is separate.

### Reproduction

Both copies came from Git archives, with matching installed browser and sidecar dependencies, Go 1.24.13, Node 22.22.1, Chrome 158.0.8127.36, and Neovim 0.9.5. Tests used fresh relay state, isolated Chrome profiles and XDG directories, and OS-assigned loopback endpoints. The compared mixed-editor fixtures drive the Node sidecar used by Neovim. The private workspace was `/tmp/jj169b-dtls.Lw7POFgw`. The initial layout put full test names in `TMPDIR`; Chrome rejected its overlong Unix singleton socket. Those browser runs and the initial full suites using that layout were excluded. A short shared `TMPDIR` within the private root resolved the startup error. The corrected command ran one individual fixture at a time, alternating revisions, then one full suite per revision. The fast UDP repeat ran in separate processes during the investigation.

```sh
# From the Ex3.5 checkout. ROOT is an approved private workspace.
git -C .. archive "$REVISION" ex3.5-grid-editor-dtls |
  tar -xf - --strip-components=1 -C "$ROOT/$SLOT"
# Link the same checkout's web/node_modules and
# cmd/grid-nvim-sidecar/node_modules into both archives.
# From "$ROOT/$SLOT", with test-specific XDG directories inside ROOT.
env -u GRID_EDITOR_RECONNECT_PROOF TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" \
  go test ./service -run "^$TEST$" -count=1 -v -timeout=40s
env -u GRID_EDITOR_RECONNECT_PROOF TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" \
  go test ./... -run . -count=1 -v -timeout=90s
# For the three individually run non-Chrome cases, use -timeout=45s
# and use ./transport for TestDTLSSendReturnsPeerReceipt.
# From each archive, build once for the independent UDP restart repeats.
TMPDIR="$ROOT/t2" GOCACHE="$ROOT/cache" \
  go test -c -o "$ROOT/bin/$SLOT.service.test" ./service
# From "$ROOT/$SLOT/service", repeat 12 times as fresh processes.
TMPDIR="$ROOT/t2" "$ROOT/bin/$SLOT.service.test" \
  -test.run '^TestDirectDTLSRetriesAfterLossAndReceiverRestart$' \
  -test.count=1 -test.timeout=12s -test.v
```

### Individual outcomes

Counts below are the exact observed and expected accepted sync records. Each failure exited 1.

| Test | Baseline `3633a67` | Implementation `6342197` |
| --- | --- | --- |
| `TestDTLSSendReturnsPeerReceipt` | `send: read direct peer receipt: EOF` (0.02s) | Same EOF (0.01s) |
| `TestDirectDTLSRetriesAfterLossAndReceiverRestart` | Passed (0.29s) | Passed (0.55s) |
| `TestHeadlessBrowserOpensImportedDocumentAfterDirectDTLSDelivery` | 1 of 2 (20.04s) | 1 of 2 (20.08s) |
| `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` | 1 of 2 on the return leg (18.77s) | 0 of 1 on the outbound leg (15.84s) |
| `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` | 0 of 1 on the outbound leg (15.36s) | 1 of 2 on the return leg (25.41s) |
| `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` | Replacement bind to `127.0.0.1:40388` returned `address already in use` (30.74s) | 0 of 1 at the first receiver catch-up (24.33s) |
| `TestNeovimSidecarOpensImportedDocumentAfterDirectDTLSDelivery` | Passed (0.66s) | Passed (0.51s) |
| `TestHeadlessBrowserLateJoinRendersSharedText` | Passed (5.81s) | Passed (7.31s) |

In 12 fresh UDP restart processes per commit, the baseline had 10 replacement bind failures and 2 passes. The implementation had 9 replacement bind failures, 1 initial `timed out waiting for 1 synchronized messages`, and 2 passes. An additional six attempts per commit wrapped the same binary command in `strace -f -qq -tt -e trace=socket,bind,getsockname,close -o TRACE`. All 12 traced attempts passed. The failing syscall ordering was not captured under tracing.

### Full-suite and deadline outcomes

Both corrected full suites exited 1. The baseline reported import 1 of 2, browser-to-browser 0 of 1, browser/Neovim 0 of 1, and browser/loss/restart 0 of 1. It hit the 90-second service timeout at 90.060s while the late-join test was 3 seconds into a Chrome readiness poll. Its transport package passed in 0.060s.

The implementation reported import 1 of 2, browser-to-browser 1 of 2, and browser/Neovim 0 of 1. It hit the same service timeout at 90.136s while the browser/loss/restart test was 13 seconds in, during the browser helper's fixed 500 ms wait before capture. Its transport package failed with the receipt EOF. Both hard timeouts arrived during active test steps after earlier slow failures had consumed most of the package budget. Late join passing individually on both commits separates that fixture from the package timeout.

These runs separately reproduce missing records, the UDP restart bind class, and the package-wide timeout on the baseline. The earlier `chrome direct-DTLS browser session: context deadline exceeded` was not reproduced by the corrected individual mixed-editor runs or full suites. Those mixed-editor tests reached the accepted-feed wait instead. The 5-second inter-relay handshake deadline seen in the restart/loss fixture is a separate observation from the earlier 20-second browser action deadline.

### Diagnosis and smallest proposed changes

- **Missing records:** A read-only diagnostic reran the import fixture with `"$ROOT/bin/$SLOT.service.test" -test.run '^TestHeadlessBrowserOpensImportedDocumentAfterDirectDTLSDelivery$' -test.count=1 -test.v -test.timeout=13s`. It sampled accepted log offsets and peer ledger metadata every 150 ms. On both revisions the diagnostic exited 2 at the intentional timeout while waiting for the second record in node A. Node B had accepted document offsets 0 and 12 at its last sample. Node A had only its import at offset 0. Node B's ledger scan cursor held at 12 with older non-document entries pending at offsets 8 and 11. The stacks on both revisions show the delivery workers blocked in `DTLSSend → readDTLSFrame` while reading the four-byte receipt header. The handshake has a deadline, but the receipt read has none. The serial worker cannot reach later entries while that read waits. This explains the sampled import failure with the edit already accepted locally. The smallest proposed change is a bounded post-handshake exchange that returns on timeout so the existing durable ledger can record the failed attempt and the worker can continue. Require a test where an older send receives no receipt and a later document envelope still gets delivered (DI-pirov, DR-rubaj).
- **Receipt EOF:** Both revisions also return immediate EOF in the isolated receipt assertion. `handleDTLSConnection` sends the receipt and immediately closes. The framing writes the header and body separately. Early close or missing frame delivery is a hypothesis for this EOF. The blocked-read stacks and the immediate EOF do not identify the same failure path. A follow-up should isolate receipt write completion, close ordering, and sender reads before changing framing or adding a new acknowledgment (DI-higom, DI-pirov, DR-rubaj).
- **UDP rebind:** The restart fixture calls `cancelB()` and tries the same port again without a shutdown barrier. `StartDTLSPeerDelivery` closes the listener from a cancellation goroutine, and Pion's listener can leave already accepted sessions open on the underlying UDP socket. The repeated same-address failures on each commit show that invoking cancellation is insufficient to establish release. The smallest proposed change is to wait for explicit socket-release completion before rebinding, including closure of active accepted sessions when they retain the port. Keep the fixed endpoint in the restart test so it continues to prove reconnection to the same peer (DI-pirov, DR-rubaj).
- **Browser and suite deadlines:** The paired full-suite stacks identify budget exhaustion during two different browser actions. They do not show a Chrome shutdown hang in these runs. Keep per-fixture readiness, edit acceptance, peer delivery, and shutdown distinguishable when reporting errors, and give graceful Chrome cleanup a bounded context. Recheck the individual DTLS fixtures after bounding delivery and restart, then run the full suite with a recorded budget. Treat the earlier standalone browser-deadline mechanism as unresolved under DR-rubaj.

### Local-relay control and cleanup

```sh
# Use the same short TMPDIR and isolated XDG paths as the corrected runs.
GRID_EDITOR_RECONNECT_PROOF=1 go test ./service \
  -run '^(TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed)$' -count=1 -v -timeout=90s
GRID_EDITOR_RECONNECT_PROOF=1 go test ./service \
  -run '^(TestHeadlessBrowsers(ReplayOfflineEditsIntoAcceptedFeed|RecoverFromOlderSnapshotAfterRelayRestart)|TestPostSyncReturnsFirstLocalReceiptAcrossRetryAndRestart)$' \
  -count=1 -v -timeout=90s
```

The first command on `3633a67` exited 1, with the expected five-record accepted feed missing both offline edits. The second on `6342197` exited 0, with seven accepted records matching both browsers, an older snapshot at cursor 17 followed by four accepted changes after restart, and a passing original-receipt deduplication test. Investigation changes are confined to this report. Any product or protocol change requires the repository's thought experiment when alternatives remain, decision framing, and a recorded Decision Intent before implementation.

After recording the results, process inspection found no running test browser, sidecar, or tracer associated with the private root. The root, its Git archives, fixtures, logs, and caches were removed, and its absence was verified. Inspection of the original checkout found only this report edit and the pre-existing untracked `TEMP-HANDOFF.md`.

## DI-bulur direct-DTLS implementation

JJ approved [TE-fufol](../thought-experiments/TE-fufol-bounded-dtls-receipts-and-shutdown.md) and intake items 1–6 under DR-rubaj. [DI-bulur](../../../TODO/TODO-ditaz-ex3-dtls-grid-editor.md#di-bulur) locks the five-second handshake and five-second post-handshake exchange limits. The peer keeps the existing serial ledger, ordering, and wire format. A failed exchange leaves its original signed envelope pending. On shutdown, the worker leaves an interrupted entry in the durable ledger, and the node reports completion after the listener, sessions, and outbound workers have finished. The in-process restart fixtures wait for that result before binding the same endpoint.

### Verification commands

Commands were run from `ex3.5-grid-editor-dtls` with a short `TMPDIR`, isolated XDG data, state and profile directories, and a Go build cache inside the approved private `/tmp/jj169b-dtls-fufol.*` root. All traffic used loopback and fictional state.

```sh
go test ./transport ./service \
  -run '^(TestDTLSSend(TimesOut|Cancels)WaitingForReceipt|TestDirectDTLS(ReceiptTimeoutPreservesQueuedEnvelope|ShutdownWaitsForUDPRelease|RetriesAfterLossAndReceiverRestart))$' \
  -count=1 -v -timeout=80s
go test ./transport -run '^TestDTLSSendReturnsPeerReceipt$' -count=1 -v -timeout=15s
go test ./service -run "^$FIXTURE$" -count=1 -v -timeout=45s
GRID_EDITOR_RECONNECT_PROOF=1 go test ./service \
  -run '^(TestHeadlessBrowsers(ReplayOfflineEditsIntoAcceptedFeed|RecoverFromOlderSnapshotAfterRelayRestart)|TestPostSyncReturnsFirstLocalReceiptAcrossRetryAndRestart)$' \
  -count=1 -v -timeout=90s
go vet ./...
errcheck ./...
go test ./... -count=1 -v -timeout=120s
git diff --check
```

### First individual runs

| Individually run fixture | Result |
| --- | --- |
| `TestDTLSSendReturnsPeerReceipt` | Passed (0.01s). The cause of the earlier intermittent immediate EOF stays open under DR-rubaj. |
| `TestHeadlessBrowserOpensImportedDocumentAfterDirectDTLSDelivery` | Passed (23.27s). |
| `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` | Failed (43.18s). The returning edit rendered, but the originating node's persisted snapshot still contained Browser A's text. |
| `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` | Failed (19.91s). The test reported a temp-directory cleanup error, `node-a/dtls: directory not empty`. |
| `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` | Failed (27.52s). The receiver rebound the port and retained one accepted sync record, with two required. |
| `TestNeovimSidecarOpensImportedDocumentAfterDirectDTLSDelivery` | Passed (0.81s). |
| `TestHeadlessBrowserLateJoinRendersSharedText` | Passed (3.72s). |

After these runs, the peer worker was tightened to leave the already-durable entry untouched when cancellation interrupts the exchange. This avoids starting another ledger write once stop is observed. The three affected browser fixtures, focused transport and shutdown tests, DI-mafan controls, and full suite were selected for a follow-up run against that change.

The first full-suite run exited 1. It recorded a Chrome context deadline in `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS`, one of two expected sync records in `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart`, and a receipt-read deadline in `TestDirectDTLSPeerReplicationPersistsSignedEnvelope`. The service package hit its 120-second cap while the newly added queued-envelope fixture was two seconds into its run. The transport package passed. The queued-envelope fixture passed independently in the focused run.

### Final-code individual and focused results

- The focused deadline and shutdown command exited 0. The withheld receipt reached the five-second exchange deadline (5.02s), the caller-cancellation test passed (0.02s), and the original queued envelope survived timeout and restart while later eligible changes progressed (5.43s). The shutdown fixture passed four consecutive starts on the same UDP endpoint with two active sessions per start. The UDP loss-and-restart service check also passed (0.53s).
- `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` passed (15.69s). `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` passed (19.36s).
- `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` failed (27.61s), reporting `chrome direct-DTLS browser session: context deadline exceeded` at the final Browser A reopen. The final-code run still logged intermittent direct-peer receipt EOF. These results do not establish a cause for that EOF.
- All three DI-mafan controls passed with their existing assertions. The reconnect fixture matched both browser documents and independent replay of seven accepted records. The separate restart fixture reopened both browsers at snapshot cursor 17 and recovered four later accepted changes. Original-receipt deduplication also passed.
- `go vet ./...`, `errcheck ./...`, and `git diff --check` exited 0.

### Final-code full suite

`go test ./... -count=1 -v -timeout=120s` exited 1. This run reported the following before reaching its package limit:

| Test | Full-suite result |
| --- | --- |
| `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` | One of two expected sync messages (22.55s). |
| `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` | Chrome context deadline at the final browser reopen (33.82s). |
| `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` | One of two expected sync messages after restart (28.05s). |
| `TestDTLSSendReturnsPeerReceipt` | `send: read direct peer receipt: context deadline exceeded` (5.01s). The earlier isolated invocation had passed. |

The service package hit the 120-second timeout (120.063s), with `TestDirectDTLSReceiptTimeoutPreservesQueuedEnvelope` one second into its run. That fixture completed successfully when tested with the focused command. The transport package exited 1 in 10.052s. These per-fixture and package results are distinct. DR-rubaj remains open for direct-DTLS qualification and the immediate receipt EOF.

Process inspection found no remaining test processes associated with `/tmp/jj169b-dtls-fufol.mAEU8ASg`. The private root and all of its profiles, relay state, temporary binaries, caches, and logs were removed. Its absence was verified.

### Two additional focused regressions

The follow-up adds subtests under the existing DI-bulur test names and preserves their original assertions. Each case exercises the existing production interfaces.

| Subtest | Result |
| --- | --- |
| `TestDTLSSendTimesOutWaitingForReceipt/partial_receipt` | Passed in 5.01s. The peer sent a complete length header and four of eight receipt bytes, then held the connection open. The exchange returned a deadline error with no receipt. |
| `TestDirectDTLSShutdownWaitsForUDPRelease/deadline_during_shutdown` | Passed in 0.02s. An accepted handler remained in flight after cancellation, and the bounded shutdown wait expired. The client obtained no acceptance receipt. After releasing the handler and waiting for confirmed shutdown, the replacement bound the same UDP socket address. The accepted envelope remained present exactly once. Three repeat runs passed. |

```sh
go test ./transport ./service \
  -run '^(TestDTLSSend(TimesOut|Cancels)WaitingForReceipt|TestDirectDTLS(ReceiptTimeoutPreservesQueuedEnvelope|ShutdownWaitsForUDPRelease|RetriesAfterLossAndReceiverRestart))$' \
  -count=1 -v -timeout=90s
go test ./service \
  -run '^TestDirectDTLSShutdownWaitsForUDPRelease$/^deadline_during_shutdown$' \
  -count=3 -v -timeout=30s
errcheck ./...
git diff --check
```

The focused command and the repeat command exited 0. `errcheck` and the diff check also passed. The follow-up verification directory `/tmp/jj169b-dtls-fufol.67JNvkMs` was removed after its test processes exited. The full-suite failures and immediate receipt EOF remain open under DR-rubaj. This follow-up records focused evidence only.

### Stalled-write regression

The approved private `exchangeDTLSFrames` helper in `transport/session.go` holds the existing post-handshake exchange. `DTLSSendContext` uses it after establishing the DTLS connection. The public API, five-second exchange budget, and frame bytes are unchanged.

Both stalled-write subtests use a synchronous in-memory connection. The peer reads the complete four-byte header and leaves the payload unread, so the exchange cannot reach a receipt read. Both subtests assert a write-phase error and an empty receipt. The exchange-deadline case passed in 5.00s. The caller-cancellation case passed in under 0.01s and reported cancellation. The same invocation passed the original withheld-receipt and cancellation tests and the partial-receipt subtest.

```sh
go test ./transport -run '^TestDTLSSend(TimesOut|Cancels)WaitingForReceipt$' \
  -count=1 -v -timeout=45s
errcheck ./...
git diff --check
```

The focused command, `errcheck`, and diff check exited 0. The approved private workspace `/tmp/jj169b-dtls-fufol.YemEVNKj` was removed after verification. The full-suite failures and immediate receipt EOF remain open under DR-rubaj.

The reviewed DI-bulur delivery includes the passing focused transport, direct-peer lifecycle, and DI-mafan checks recorded above. The full-suite failures and immediate receipt EOF remain unresolved under DR-rubaj.

## Immediate direct-DTLS receipt EOF investigation

This follow-up starts from `c43574f3c30eaf4b5ef81c4bdad0166bb1642bad` under [DR-rubaj](../../../DR/DR-rubaj-ex3-5-dtls-acceptance-proof-gap.md), with Go 1.24.13 and Pion DTLS v3.1.15. It uses a private Git archive, fictional `signed-envelope` and `accepted` strings, and OS-assigned UDP loopback ports. The smallest reproduction is the existing `TestDTLSSendReturnsPeerReceipt` in `transport`. The full suite and the browser/Neovim fixtures were not part of this investigation. The recorded DI-bulur and DI-mafan implementations and assertions were preserved.

### Attempts and reproduction

Compile the archived transport tests, then run the existing assertion in a fresh process for each attempt. `ROOT` is the approved private workspace. The diagnostic binary adds only a temporary `*_test.go` file to that archive.

```sh
git -C .. archive c43574f3 ex3.5-grid-editor-dtls |
  tar -xf - --strip-components=1 -C "$ROOT/archive"
cd "$ROOT/archive"
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" go test -c -o "$ROOT/bin/original.test" ./transport
cd transport
"$ROOT/bin/original.test" -test.run '^TestDTLSSendReturnsPeerReceipt$' \
  -test.count=1 -test.v -test.timeout=12s
# With the temporary trace fixture present, compile a separate transport binary.
cd ..
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" go test -c -o "$ROOT/bin/traced.test" ./transport
cd transport
"$ROOT/bin/traced.test" -test.run "^TestDRRubajReceiptTrace$/^$MODE$" \
  -test.count=1 -test.v -test.timeout=12s
```

Each series had 32 separate test processes. The trace used the production frame exchange and server handler, wrapped the connection to record read, write, and close calls, and classified inbound client datagrams by their outer record type without recording packet contents. `immediate_close` kept the original server close behavior. `wait_for_peer_close` was a test-only control that waited for sender closure after the receipt writes, for at most one second, before closing the receiver.

| Series | Passed | Immediate receipt EOF | Five-second receipt-read deadline |
| --- | ---: | ---: | ---: |
| Untouched test | 21 | 7 (attempts 3, 5, 6, 7, 22, 23, 29) | 4 (2, 24, 27, 30) |
| Traced immediate close | 24 | 6 (2, 3, 6, 8, 27, 29) | 2 (10, 23) |
| Traced bounded wait for sender close | 32 | 0 | 0 |

In both traced deadline failures, the receiver read the four-byte request header and stalled reading the request body. It made neither receipt write. The sender timed out after about five seconds. That path is distinct from the immediate EOF below.

### Write, read, and close sequence

In all six traced immediate EOFs, both server writes succeeded (four-byte receipt header and eight-byte body), the server began closing, and the client's UDP read layer saw two application-data datagrams and one alert. Each application reader got four header bytes and then zero body bytes with EOF. In traced attempt 2, using microseconds from test start:

| Event | Time |
| --- | ---: |
| Receiver finished writing the receipt header | 6531 µs |
| Receiver finished writing the receipt body | 6542 µs |
| Receiver began closing | 6543 µs |
| Sender received the two application datagrams | 6585 and 6591 µs |
| Sender received the alert datagram | 6601 µs |
| Sender's header read returned four bytes | 6638 µs |
| Sender's body read returned zero bytes and EOF | 6640 µs |

All 24 passing immediate-close attempts returned both reads, including 20 where the client UDP layer saw an alert. In passing attempt 1, the alert reached that layer at 2665 µs and the body read still returned eight bytes at 2714 µs. The alert's arrival alone therefore does not decide the outcome.

In all 32 bounded-wait controls, the sender read the complete receipt and began closing before the receiver's wait returned EOF. In control attempt 1, the sender returned the complete receipt at 2438 µs, began closing at 2439 µs, and the receiver's wait returned EOF at 2542 µs. No control needed the one-second fallback. These samples establish ordering for the isolated fixture, not a resolution of the full-suite failures.

### Likely cause and smallest proposal for review

The receiver immediately closes after a successful receipt body write. In Pion v3.1.15, user close sends a close notification. The peer read loop handles the notification by signaling closure, and `Conn.Read` selects between that signal and its buffered application data. The trace supports a race between the receipt body becoming available and the sender's body read observing closure. The socket trace classifies the alert's outer type and shows that both application datagrams arrived. It does not instrument Pion's internal channel selection. A partial socket read, a failed server receipt write, and an immediate EOF after the complete socket delivery are separate observations.

The smallest candidate is to let the sender finish reading the existing receipt and close first. After a successful receiver receipt write, wait for sender close with a short deadline, using the one-second control as the proposed starting bound. Close on peer input, timeout, error, or node cancellation. Preserve the existing immediate close on a failed receipt write, the DI-bulur shutdown barrier, the exact durable retry envelope, and the current wire format. This would require a decision under DR-rubaj before implementation. Require an isolated regression for sender-first ordering and a silent sender that reaches the fallback. Separately retest the five-second request-body stall and the full suite.

The private `/tmp/jj169b-dtls-eof.vCwUmY1z` workspace was removed after its processes exited. Only this report changed in the original checkout.

## DI-dirav bounded receiver wait

JJ approved intake items 1–6 in [TE-zamot](../thought-experiments/TE-zamot-bounded-dtls-receiver-close.md). [DI-dirav](../../../TODO/TODO-ditaz-ex3-dtls-grid-editor.md#di-dirav) locks the receiver-side mitigation under DR-rubaj. The receiver starts a one-second read deadline after both receipt writes succeed, and the existing shutdown path can interrupt the wait. A failed receipt write skips the wait. The sender deadlines, wire format, and DI-bulur delivery and shutdown rules still apply.

### Paired isolated receipt comparison

Both revisions used the same Go and DTLS dependencies, fictional envelopes, and OS-assigned loopback ports. Each attempt ran in a fresh process, with the original receipt assertion and a separate passive trace test. The baseline was `c43574f3`. The candidate archive copied the scoped production and test diff over that baseline. The trace added only a temporary test observer to each archive, which logged read, write, close, and outer datagram type without packet contents. Traced attempts alternated baseline and candidate.

```sh
# From each private archive, before adding the temporary trace test:
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache/go" go test -c -o "$ROOT/bin/$SLOT-original.test" ./transport
# Run in the archive transport directory; repeat 32 times in fresh processes.
"$ROOT/bin/$SLOT-original.test" -test.run '^TestDTLSSendReturnsPeerReceipt$' \
  -test.count=1 -test.v -test.timeout=12s
# From each archive root after adding the same receipt_close_trace_test.go:
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache/go" go test -c -o "$ROOT/bin/$SLOT-trace.test" ./transport
# Run in the archive transport directory; alternate SLOT for each of 32 pairs.
"$ROOT/bin/$SLOT-trace.test" -test.run '^TestDRRubajReceiptCloseTrace$' \
  -test.count=1 -test.v -test.timeout=12s
```

| Series | Complete receipt | Immediate EOF | Receipt-read deadline | Other failure |
| --- | ---: | ---: | ---: | ---: |
| Baseline, original receipt test | 21 | 8 | 3 | 0 |
| Candidate, original receipt test | 30 | 0 | 2 | 0 |
| Baseline, passive trace | 28 | 4 | 0 | 0 |
| Candidate, passive trace | 32 | 0 | 0 | 0 |

Across all 64 candidate attempts, 62 returned a complete receipt, none returned immediate EOF, and two reached the receipt-read deadline. The full-suite failures are recorded separately below. DR-rubaj remains open.

In all four baseline trace EOFs, the receiver wrote the full receipt but the sender read four header bytes and no body bytes. In baseline attempt 10, the receiver began closing at 1561 µs and the sender's body read returned EOF at 1653 µs. In every candidate trace, the sender read the complete receipt and began closing before the receiver began closing. In candidate attempt 1, the receiver finished its body write at 1671 µs and entered its wait at 1678 µs. The sender received the full receipt at 1703 µs, began closing at 1704 µs, and the receiver began closing at 1783 µs. The two original candidate deadline failures were attempts 3 and 5. Those untraced attempts report a receipt deadline and do not establish where the request stopped. The zero observed immediate EOFs support the mitigation in this comparison. Immediate EOF stays unresolved pending review.

### Focused receiver-wait and control checks

```sh
go test ./transport ./service \
  -run '^(TestDTLSReceiver(WaitsForSenderClose|ClosesAfterSilentSender|WaitEndsOnCancellation|SkipsWaitAfterReceiptWriteFailure)|TestDirectDTLSShutdownWaitsForUDPRelease)$' \
  -count=1 -v -timeout=45s
go test ./transport ./service \
  -run '^(TestDTLSSend(TimesOut|Cancels)WaitingForReceipt|TestDirectDTLS(ReceiptTimeoutPreservesQueuedEnvelope|ShutdownWaitsForUDPRelease|RetriesAfterLossAndReceiverRestart))$' \
  -count=1 -v -timeout=90s
GRID_EDITOR_RECONNECT_PROOF=1 go test ./service \
  -run '^(TestHeadlessBrowsers(ReplayOfflineEditsIntoAcceptedFeed|RecoverFromOlderSnapshotAfterRelayRestart)|TestPostSyncReturnsFirstLocalReceiptAcrossRetryAndRestart)$' \
  -count=1 -v -timeout=90s
```

The new focused command exited 0. The complete-receipt test passed (0.02s), a silent sender reached the fallback (1.02s), cancellation during the wait passed (under 0.01s), and the failed body-write test passed (0.01s). The same-port restart case passed (0.01s).

The initial DI-bulur control batch exited 1. The withheld-receipt fixture timed out before the receiver's accepted handler was reached. The receiver-waiting-after-receipt restart case also timed out reading the first receipt header. In both cases the receiver logged EOF while still reading the request, before the new wait could start. The existing cancellation, direct restart, and queued-envelope tests passed. All three DI-mafan controls passed with their existing assertions.

The following individual reruns both exited 0. The receipt regression preserved the withheld, partial, and stalled-write assertions, and the restart regression passed all subtests including `receiver_waiting_after_receipt`.

```sh
go test ./transport -run '^TestDTLSSendTimesOutWaitingForReceipt$' -count=1 -v -timeout=45s
go test ./service -run '^TestDirectDTLSShutdownWaitsForUDPRelease$' -count=1 -v -timeout=45s
```

The first full suite used `go test ./... -count=1 -v -timeout=120s` and exited 1. Browser-to-browser failed because Browser A's persisted snapshot still contained its original text after Browser B's edit. The new restart fixture again timed out before reading the first receipt header. The service package finished in 82.544s and the transport package passed in 16.035s. The new service fixture was then tightened to allow up to three attempts for a deadline before the first receipt header, using the same signed envelope. It still fails immediately for a receipt body failure and makes a single shutdown and rebind attempt after the complete receipt. The production receiver logic and paired comparison were unchanged by the fixture adjustment.

```sh
go test ./service -run '^TestDirectDTLSShutdownWaitsForUDPRelease$' -count=3 -v -timeout=45s
go vet ./...
errcheck ./...
git diff --check
```

The adjusted restart fixture passed all three runs (0.02s, 0.02s, and 0.01s for the new case). Static and diff checks exited 0. The DI-mafan run used seven accepted records matching both Chrome documents and independently replayed text. After restart both browsers started at cursor 17 and recovered the four later accepted changes. The receipt deduplication control also passed.

### Final full suite

`go test ./... -count=1 -v -timeout=120s` exited 1 on the final diff. The new `receiver_waiting_after_receipt` case passed in the full run. The unsuccessful results were:

| Fixture | Result |
| --- | --- |
| `TestHeadlessBrowserOpensImportedDocumentAfterDirectDTLSDelivery` | One of two expected sync records (16.70s). |
| `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` | Browser A's persisted snapshot retained its original text after the expected Browser B edit (29.22s). |
| `TestDirectDTLSShutdownWaitsForUDPRelease/deadline_during_shutdown` | The pre-existing accepted handler did not enter (5.01s). |
| `TestDirectDTLSPersistentQueueSkipsBlockedEnvelopeAndRetriesAfterRestart` | Timed out waiting for two synchronized messages (5.06s). |

The service package hit its 120-second test budget (120.044s) while `TestBrowserAndNeovimNodesConvergeThroughDirectDTLS` was one second into its run. The transport package passed in 16.047s. These failures are recorded separately from the paired mitigated receipt EOF observations. Both remain subject to review under DR-rubaj.

The private `/tmp/jj169b-dtls-zamot.c3aODrEl` root and its archive copies, temporary tracing fixtures, binaries, logs, and test state were removed after the test processes exited.

## Request-body stall at `8dc24c9b`

The isolated read/write trace used the committed DI-dirav revision `8dc24c9b8693987d8d16a0e4da94af6f7085789c`, fictional payloads, and OS-assigned loopback ports. A temporary observer in an archive wrapped the real DTLS connection and existing exchange and receiver functions. It recorded application I/O boundaries and close events without packet contents. The checked-in transport and assertions were unchanged. Each valid series stopped after one pass and one receipt deadline. Initial invocations rejected an invalid test-binary flag before running any tests and were excluded.

```sh
# From the private archive root, before adding the temporary observer:
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" go test -c -o "$ROOT/bin/original.test" ./transport
# After adding receipt_deadline_trace_test.go to the archive only:
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" go test -c -o "$ROOT/bin/traced.test" ./transport
# From the archived transport directory, use one fresh process per attempt:
"$ROOT/bin/original.test" -test.run '^TestDTLSSendReturnsPeerReceipt$' \
  -test.count=1 -test.v -test.timeout=12s
"$ROOT/bin/traced.test" -test.run '^TestDRRubajReceiptDeadlineTrace$' \
  -test.count=1 -test.v -test.timeout=12s
```

| Series | Complete receipt | Receipt-read deadline | Immediate EOF |
| --- | ---: | ---: | ---: |
| Original assertion | 14 | 1 (attempt 15) | 0 |
| Passive application trace | 1 (attempt 2) | 1 (attempt 1) | 0 |

| Operation | Passing trace | Deadline trace |
| --- | --- | --- |
| Sender finished writing request header and body | 4 bytes at 2776 µs, 15 at 2790 µs | 4 bytes at 1566 µs, 15 at 1577 µs |
| Receiver read the request | Header at 2822 µs, body at 2823 µs | Header at 1833 µs. The body read returned zero bytes and EOF only after shutdown at 5005636 µs. |
| Receiver entered the handler and wrote the receipt | Handler entered at 2823 µs, then wrote the four-byte header and eight-byte body | Handler did not run and no receipt write started |
| Sender's receipt read | Both portions returned successfully by 2886 µs | Zero bytes on the receipt-header read at 5005322 µs with a deadline |

This deadline was a stalled receiver request-body read. It occurred before the application handler and before DI-dirav's post-receipt wait could run. The trace establishes what each application's DTLS connection returned. It does not establish whether the body datagram reached the receiver socket or, if it arrived, why the DTLS library did not deliver the bytes. The immediate receipt EOF and full-suite failures remain separate under DR-rubaj.

The smallest next investigation is to repeat this same fixture with passive receiver-side datagram-arrival and handshake-completion timestamps, logging only packet type, byte count, and event timing. Compare one pass and one body stall to distinguish a missing receive at the receiver socket from data that arrives but is not delivered to the application. Keep the existing framing, deadlines, and handshake behavior during that comparison.

The approved private workspace `/tmp/jj169b-dtls-deadline.JICHiekY` was removed after the test processes exited. Only this report changed in the original checkout.

## Receiver-side observation at `8dc24c9b`

This follow-up uses the same fictional request and isolated loopback fixture at `8dc24c9b`. The temporary build used a Go overlay over three pinned Pion DTLS v3.1.15 source files. The observer recorded metadata in memory at the UDP read return, immediately before and after the receiver's handshake-complete state transition, and on the existing application-data queue branches. The archived test recorded application reads and writes and the exchange result. No packet contents were logged. Production sources, dependency files, protocol behavior, and deadlines were preserved.

```sh
# From the private archive after adding the test-only observer and overlay:
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" \
  go test -overlay="$ROOT/overlay.json" -c -o "$ROOT/bin/arrival.test" ./transport
# From the archived transport directory, one process per attempt:
"$ROOT/bin/arrival.test" -test.run '^TestDRRubajReceiverArrivalObserver$' \
  -test.count=1 -test.v -test.timeout=12s
```

Attempts 1–7 passed. Attempt 8 reached the receipt-read deadline, completing the planned comparison. Times below are microseconds from the start of each attempt. The UDP observations measure return from the receiver socket's read call. They do not stand in for a successful DTLS application read.

| Event | Passing attempt 1 | Deadline attempt 8 |
| --- | --- | --- |
| Sender handshake method returned | 12781 µs | 3835 µs |
| Receiver socket returned the header and body datagrams | 41 bytes at 12862 µs, 52 bytes at 12865 µs | 41 bytes at 3916 µs, 52 bytes at 3918 µs |
| Receiver handshake completion | Between the two markers at 12744 µs | Between the markers at 3955 µs and 3956 µs |
| DTLS queue decision | Queued the 4-byte header and 15-byte body after handshake completion | Queued the 4-byte header at 3925 µs. The pre-completion queue branch did not enqueue the 15-byte body at 3927 µs. |
| Receiver application reads | Returned the header and body at 12874 µs. The handler ran and both receipt writes succeeded. | Returned the header at 3958 µs, began the body read at 3959 µs, then returned zero bytes with EOF at 5007690 µs after the sender closed. The handler never ran. |
| Sender result | Both receipt reads completed by 12909 µs. | The receipt-header read returned zero bytes and a deadline at 5007482 µs. |

In the observed deadline, the receiver's UDP read returned the body datagram 37 µs before the lower-bound handshake-completion marker. The library recognized its 15-byte application payload and took the non-enqueue branch while the preceding header was already queued. The body reached the socket and the DTLS library, but never reached the receiver's application read. In the passing attempt both datagrams arrived after the transition and both application reads completed. This explains the captured request-body stall. Immediate receipt EOF and the recorded full-suite failures remain separate.

The smallest proposed follow-up is a deterministic, test-only reproduction of two application records reaching the receiver before handshake completion, plus a control where both arrive afterward. The regression should require eventual delivery of both records once the handshake completes while preserving handshake progress. Use that fixture to evaluate a supported Pion fix before selecting any receiver or sender behavior change. DR-rubaj stays open.

The approved private workspace `/tmp/jj169b-dtls-arrival.HM0vuzzQ` and its overlay, archive, binaries, and logs were removed after testing. Only this report changed in the original checkout.

## Deterministic two-record fixture on Pion v3.1.15

The isolated archive was `8dc24c9b` with the production Pion pin `v3.1.15`. A test-only Go overlay paused publication of the server's handshake completion after its handshake state machine finished and sent its final flight. The ordinary client handshake returned and the ordinary frame writer sent the four-byte header and fifteen-byte fictional body. The early fixture released the server barrier after observing both existing queue decisions. The control sent the same records after the server handshake returned. No handshake validation, wire framing, deadlines, production code, or dependency pin changed.

```sh
# From the private archive with the test-only fixture and overlay:
TMPDIR="$ROOT/t" GOCACHE="$ROOT/cache" \
  go test -overlay="$ROOT/overlay.json" -c -o "$ROOT/bin/early-records.test" ./transport
# From archived transport/, run each mode in five fresh processes:
EARLY_RECORDS_MODE=early "$ROOT/bin/early-records.test" \
  -test.run '^TestDRRubajDeterministicEarlyRecords$' -test.count=1 -test.v -test.timeout=14s
EARLY_RECORDS_MODE=after "$ROOT/bin/early-records.test" \
  -test.run '^TestDRRubajDeterministicEarlyRecords$' -test.count=1 -test.v -test.timeout=14s
```

| Fixture | Handshake completed | Exact application delivery |
| --- | ---: | --- |
| Both records before receiver completion | 5/5 | 0/5 passed. All five delivered the header once. The body was discarded and the next application read timed out. |
| Both records after receiver completion | 5/5 | 5/5 passed. The application read header then body, once each, and observed no third record before the read deadline. |

In early attempt 1, the receiver's UDP reads returned at 2225 µs and 2229 µs. The header entered the pre-completion queue at 2248 µs and the body did not enter it at 2251 µs. Publication resumed at 2308 µs. The receiver's handshake returned at 2310 µs and the header reached the application at 2326 µs. The body read reached its deadline. In after-handshake attempt 1, the receiver's handshake returned at 8356 µs. The socket reads followed at 8439 µs and 8442 µs, and the application returned the full records at 8451 µs and 8452 µs. This confirms the report's request-body loss on the pinned revision with a successful handshake in both modes.

### Supported options for review

- Evaluate **Pion v3.1.16** first. It is a same-major upstream release that lists the DTLS 1.2 application-data handling change and a separate change for delivery around receiver close. Use the fixture to verify ordered, exact-once delivery and handshake progress before deciding whether to change the pin. [Pion v3.1.16 release](https://github.com/pion/dtls/releases/tag/v3.1.16)
- Consider a **Pion v4 migration** separately if the project needs that major version. Pion v4.0.3 lists the DTLS 1.2 change. A controlled compatibility comparison should explicitly select DTLS 1.2 because the newer major version prefers DTLS 1.3 by default. [Pion v4.0.3 release](https://github.com/pion/dtls/releases/tag/v4.0.3) · [Pion protocol version guidance](https://github.com/pion/dtls)

Pion links the same final-transition regression to its upstream fix. A candidate fixture should verify sender completion and both datagrams reaching the receiver during the held interval, then release the barrier without assuming the candidate library will process those records before it publishes handshake completion. Preserve the application-level ordered, exact-once assertion in both modes. Candidate dependencies were not downloaded or tested in this step. [Pion issue #1297](https://github.com/pion/dtls/issues/1297)

The isolated fixture processes exited. Cleanup removed `/tmp/jj169b-dtls-early-records.UvRK983h` and verified it was absent. This step ran only the focused fixture.

Next: Review the pinned comparison and decide whether to evaluate v3.1.16 in an isolated dependency-only experiment. DR-rubaj stays open.

## Pion v3.1.15 / v3.1.16 comparison stopped during setup

`mktemp -d /tmp/jj169b-dtls-version-compare.XXXXXXXX` exited 0 and created `/tmp/jj169b-dtls-version-compare.wqnV5eEh`. The setup command created its private subdirectories, then attempted `git archive 8dc24c9b ex3.5-grid-editor-dtls | tar -x -C /tmp/jj169b-dtls-version-compare.wqnV5eEh/baseline --strip-components=1` from the Ex3.5 working directory. Git reported `fatal: pathspec 'ex3.5-grid-editor-dtls' did not match any files`. Tar reported `This does not look like a tar archive` and the setup exited 2. The candidate copy and subsequent setup commands did not run.

The user stopped the experiment at this point. Zero fixture attempts ran on either version. No fixture was written, no dependency was downloaded or changed, and no production file changed. The existing v3.1.15 evidence above remains the latest completed fixture run. Cleanup removed the private directory and verified its absence (exit 0).

Next: Leave the version comparison stopped and DR-rubaj open.

## DR-rubaj handoff while platform access review is pending

DR-rubaj records historical passing evidence for both local editor pairings, restart/loss recovery, and the real two-host SSH/Tailscale proof. The later failing full-suite run leaves current-revision direct-DTLS qualification open. The working tree preserves commits `6342197` (DI-mafan), `c43574f` (DI-bulur), and `8dc24c9b` (DI-dirav).

| Checkpoint | Verified evidence | Still open |
| --- | --- | --- |
| DI-mafan local relay | Both browser texts matched independent accepted-feed replay, including after reopening from an older snapshot cursor. Receipt deduplication passed. | The direct-DTLS failures are outside this checkpoint. |
| DI-bulur direct exchange and UDP shutdown | Focused checks passed for bounded exchange, cancellation, preservation of the exact queued envelope, later eligible sends, and confirmed same-port rebinding. | The later full-suite run still had sync, shutdown-entry, and queue failures and a service-package timeout. |
| DI-dirav receiver-close mitigation | 62 complete receipts and zero immediate EOFs in 64 candidate attempts. Focused close-wait and restart checks passed. | Immediate EOF resolution remains unverified. Two attempts reached the receipt deadline. The captured request-body stall and the full-suite failures remain separate findings. |
| Pion dependency comparison | The earlier standalone v3.1.15 fixture reproduced early body loss in 5/5 attempts and passed all 5 after-handshake controls. Corrected archive setup succeeded on resume. | Zero attempts of the paired comparison ran. v3.1.16 is untested, and no dependency decision has been made. |

### Reproduction handoff for an authorized run

- Start from commit `8dc24c9b`. The verified archive source, from the Ex3.5 directory, is `git -C .. archive 8dc24c9b -- ex3.5-grid-editor-dtls`. Extract with `--strip-components=1` into each isolated copy. Use v3.1.15 in the baseline and v3.1.16 in the candidate, with dependency changes confined to the candidate copy and both resolved module graphs recorded.
- Reconstruct the removed fixture from the deterministic-fixture section above. Use one shared fixture, the same DTLS 1.2 settings, ordinary sender frame writes, the fictional 15-byte `signed-envelope` body, and isolated loopback ports. Hold receiver completion at the same point in both versions. Observe both records reaching the receiver socket before release in the early case. Send both records only after receiver handshake return in the control. Use the same arrival observer in both versions so the fixture does not depend on a Pion-specific queuing decision.
- Run five fresh processes per version per case. Require both handshakes to complete, then require the application to read the exact four-byte header and exact body in order, once each. Check for an unexpected third delivery with the same 100 ms read bound. Record every attempt with handshake and arrival markers, application read counts and errors, and exit status. Expected baseline behavior is the earlier early-case body loss with a successful handshake and passing after-handshake controls. Candidate acceptance requires all ten attempts to pass. A passing candidate supports proposing the dependency update with focused DTLS, DI-mafan, and full-suite regression checks for approval.

The user reported a platform restriction and requested the official access-review route. The notice and link are unavailable in the session, so no review was filed. The comparison is paused pending that route. On resume only the archive and copy commands ran. Both archives still exist under `/tmp/jj169b-dtls-version-compare.wqnV5eEh/{baseline,candidate}` with identical production manifests. The fixture, module, build, binary, and log directories are empty. The repository manifests match HEAD. No tests or downloads ran during the resumed attempt.

Next: Obtain the notice's “Learn more” or access-review URL and follow the official review process before resuming the comparison. DR-rubaj remains open.

### Notice links supplied

The notice’s [Learn more page](https://help.openai.com/en/articles/20001326) was accessible. The [access-review page](https://chatgpt.com/admin/status-and-access) redirected to sign-in. No review was submitted. The paired comparison remains **not run**, and DR-rubaj remains open. Both temporary archives may remain pending the user's decision.

Next: Leave the comparison paused pending the user's decision on access review.

## Isolated browser-to-browser persistence failure under DR-rubaj

Ran the existing fixture once from a clean archive of `8dc24c9b8693987d8d16a0e4da94af6f7085789c` (DI-dirav). The archive used its pinned dependency manifests, Go 1.24.13, installed Chrome, fictional fixture edits, and loopback. `TMPDIR`, `GOCACHE`, `GOMODCACHE`, and Chrome/XDG writable state were scoped to `/tmp/jj169b-browser-persistence.cegv4Dai`. The Go proxy read the installed local module cache. No fixture or product code was modified.

```sh
go test -mod=readonly ./service -run '^TestHeadlessBrowserEditorsConvergeThroughDirectDTLS$' -count=1 -v -timeout=90s
```

The fixture exited 1 in 25.10s (package 25.109s). Browser B's local persistence check passed. Node A reached the required two accepted document records (`service/browser_startup_test.go:559`). Reopened Browser A passed the exact Browser B text assertion (`:564`). At `:568`, node A's persisted snapshot still contained `"# Browser A\n\nThis edit crossed direct DTLS."` after the snapshot wait, with `"# Browser B\n\nThis edit returned through direct DTLS."` expected. The last presence assertion was not reached. The logs also contained Chrome DevTools event-decoding warnings and direct-peer receipt deadlines. Neither prevented the accepted-feed and display assertions in this run.

The failing boundary is node A's durable snapshot refresh. The likely path from source inspection is that WebRTC sends the startup feed before `sync-ready`. Applying the feed can update the editor through its `document` listener while `initialSyncReady` is still false. The DI-mafan guard correctly defers publication then, but the end-of-startup call skips backfill because a snapshot already exists. The run did not instrument the individual browser guard or POST timing.

Smallest proposed correction for review under DR-rubaj: retain the deferred snapshot-refresh request for that document and recheck it after startup catch-up completes, keeping the existing guards for pending edits and recovery. The saved replica and its cursor must represent the same accepted prefix, including when a newer record arrives during publication. Verify the unchanged browser fixture and a fresh reopen from the snapshot plus its accepted suffix before accepting the change. Preserve DI-mafan, DI-bulur, and DI-dirav; the Pion comparison remains not run.

The test process exited and no Chrome process for this root remained. Initial cleanup hit Go's read-only module directories. Making only the private module cache writable allowed removal of the root, which was verified absent (exit 0).

Next: Review the deferred snapshot-refresh proposal before changing product code. DR-rubaj stays open.

### Publication-guard diagnostic stopped before setup

Read-only inspection located `maybeBackfillSnapshot` and `publishSnapshot` in the tracked browser bundle and the existing Chrome snapshot harness in `service/browser_startup_test.go`. The work stopped before creating an archive or temporary directory. No logging or other instrumentation was added, the fixture did not start, and no guard trace or diagnostic result exists. A search of `/tmp` found no `jj169b-browser-snapshot-trace.*` directory, so no cleanup was needed. The browser sources, bundle, fixture, and dependency manifests still match HEAD.

The earlier isolated fixture confirmed a stale durable snapshot after accepted-feed and display checks passed. The publication-guard explanation remains an unverified hypothesis under DR-rubaj.

Next: Leave the guard diagnostic stopped and keep the earlier stale-snapshot evidence separate from its proposed explanation.

## Isolated Neovim sidecar and browser acceptance under DR-rubaj

Ran the existing fixture once, unchanged, from an archive of `8dc24c9b8693987d8d16a0e4da94af6f7085789c` with its pinned dependencies. The archived checkout, Chrome profile, node data, Go caches, and logs were confined to `/tmp/jj169b-nvim-browser-acceptance.U1rR4TEr`. The fixture uses headless Chrome and the bundled Neovim sidecar process, two independent node roots, fictional text, and loopback DTLS/UDP between the nodes.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS$' -count=1 -v -timeout=90s
```

- **Convergence passed.** Exit 0, fixture 5.91s, package 5.922s. The browser edit reached node B's accepted feed and appeared in the sidecar. The return edit was acknowledged by the sidecar, both nodes reached the required two accepted document records, and a freshly opened Chrome session on node A rendered the Neovim text. The fixture logged one receiver `receive frame: EOF` and passed.
- **Durable snapshot observations.** A read-only external observer sampled `document-lifecycle.json` on each node every 20 ms until test cleanup, and logged only changed values for the fictional document. Both nodes initially saved `browser to neovim over direct dtls` at cursor 5. Node B later saved `neovim to browser over direct dtls` at cursor 7. Node A's last observed on-disk snapshot still contained the initial browser text at cursor 5, even though the final Chrome display assertion passed. Both last-observed snapshots contained replica bytes. The fixture does not assert snapshot refresh or restart either node, and the observer does not prove an update could never happen after the sampled window.

No browser publication-guard trace ran. The Pion comparison remains not run. The fixture and observer exited, and cleanup verified the private directory was absent. No code, assertion, or dependency manifest changed.

Next: Keep the mixed-editor convergence pass and node A's stale snapshot observation separate when reviewing DR-rubaj. DR-rubaj remains open.

### Proposed cold-restart replay check

Neovim-to-browser convergence is passed for the isolated run above. Node A's stale snapshot is a separate observation. Persistence acceptance remains incomplete because that run did not test recovery from disk. No lost edit was demonstrated.

Propose a companion check under DR-rubaj that preserves the existing convergence fixture and uses the DI-mafan restart proof as a reference:

1. Have the browser make the first fictional edit. Wait for node A to save its Automerge replica and snapshot cursor and for the Neovim sidecar on node B to receive the edit. Close the browser on A. Have the sidecar make its return edit, then require both nodes to accept it. Record the return record's envelope CID, change bytes, and offset on A. Require a nonempty suffix containing that record at or after A's saved cursor, so the test exercises recovery from an older snapshot.
2. Close the sidecar and stop both nodes. Confirm that their services have stopped. Start a fresh node A process against only A's existing data root. Keep B offline and leave all browsers closed. Before any browser can rewrite the snapshot, read the reloaded replica and cursor and page through A's durable accepted feed from that cursor, inclusive. Verify the returned suffix matches the recorded envelope and change bytes in feed order, with the return edit present exactly once.
3. Independently load the saved Automerge replica and apply the suffix. Require the reconstructed text to equal the expected final fixture text and require its Automerge heads to match a separate replay from the beginning of the durable accepted feed. Then open Chrome using a fresh profile against the restarted A instance and require the same final text with B still offline.

Report **snapshot freshness** from the reloaded snapshot text and cursor before replay or browser startup. Report **recoverability** from the independent reconstruction and fresh-browser render. An older snapshot with a complete suffix can pass recovery while remaining stale. A missing or skipped accepted edit fails recovery. If a run starts with an already-current snapshot, it has not exercised the required older-snapshot case. This check is proposed and has not run. Preserve the DI-mafan snapshot and accepted-feed invariants and the DI-bulur and DI-dirav transport behavior.

Next: Review the proposed companion check before adding or running it. DR-rubaj remains open.

### DI-pataz cold-restart regression result

**Status:** Recovery from a stale snapshot verified. Snapshot freshness and broader direct-DTLS acceptance remain open under DR-rubaj.

Ran the new [test](../../service/browser_startup_test.go) once in a clean archive of `8dc24c9b8693987d8d16a0e4da94af6f7085789c` with only the test file added. Tested file SHA-256 was `5a6e1285d17cb3087ffc782943fe9906cde9b1ffb9979efe7352dac27748d1c7`. Pinned dependencies and production code were unchanged. The old browser closed before the return edit. Both original nodes stopped and confirmed shutdown before node A reopened in a fresh Go test subprocess with no live peer connections.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart$' -count=1 -v -timeout=90s
GOFLAGS=-modcacherw errcheck ./...
```

- **Snapshot freshness — stale.** Before browser startup, restarted A retained the original replica and text `browser to neovim before restart` at saved cursor 5. The older-snapshot precondition passed.
- **Durable replay — passed.** Replay began at cursor 5 inclusive and applied one record. The Neovim record `bafkreiavcm2aezm2lbahi3jc7twno7dcep3amk2deddcskb4ekx2oesaya` retained its exact accepted bytes and node A offset 6, with one occurrence in both the full feed and suffix. Independent suffix and full-feed replay matched on text and Automerge heads. The recovered text was `neovim to browser after restart`.
- **Fresh-browser rendering — passed.** A fresh Chrome profile displayed `neovim to browser after restart` with B offline and the original browser closed.

The fixture exited 0 in 10.20s (package 10.209s), and `errcheck ./...` exited 0. The fixture also logged a receiver frame EOF, a peer receipt deadline, and Chrome DevTools event-decoding warnings without failing the three checks. These logs do not establish a snapshot-refresh cause or broader DTLS qualification. The full suite and browser guard diagnostic did not run. The Pion comparison remains not run.

The run used the approved `/tmp/jj169b-nvim-browser-recovery.SILF4axD` root for its archive, node state, browser profiles, caches, and logs. After the processes exited, removal was verified (exit 0). Existing acceptance assertions and DI-mafan, DI-bulur, and DI-dirav were preserved.

Next: Review the scoped DI-pataz regression for commit. Snapshot freshness and remaining direct-DTLS acceptance stay open under DR-rubaj.

## Single-session snapshot freshness diagnostic under DR-rubaj

Ran once from `7242c166305ba697201f85c9c1bff343c8497b87` with pinned dependencies, a fictional document, one local node and one fresh Chrome session. Test-only logging and the diagnostic fixture lived solely in the private archive. No product code, existing assertions, or snapshot cursor contract changed in the checkout. The earlier stopped trace remains unrun.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestSnapshotFreshnessSingleSessionDiagnostic$' -count=1 -v -timeout=60s
```

The node started at saved snapshot cursor 1 with one later accepted document record at offset 1. Its starting log head was 2. Times below are Chrome `performance.now()` values, rounded to a tenth of a millisecond.

| Time | Observed event |
| --- | --- |
| 729.8 ms | Browser received the one-record feed with next cursor 2 before `sync-ready`. |
| 765.8 ms | The accepted suffix rendered as `Fictional text after suffix`. Its document event requested a forced snapshot refresh at browser cursor 1. Readiness was false, no edits were unacknowledged, recovery was inactive, and no publication was in flight. |
| 768.5 ms | Refresh returned on `existing_snapshot_before_ready`. |
| 790.4 ms | `sync-ready` set readiness true with browser cursor 2. |
| 835.5–835.6 ms | Startup requested a non-forced refresh at cursor 2 and returned on `existing_snapshot_nonforced`. |
| End of observation | No client publication started and the server received zero snapshot POSTs. The on-disk snapshot still held `Fictional text before suffix` at cursor 1. Chrome displayed the suffix text. The server's global log head was 9. |

The diagnostic exited 0 in 5.09s (package 5.106s). This confirms the startup deferral followed by a skipped refresh in this controlled session. The run did not exercise pending local edits, a concurrent snapshot publication, or the earlier browser/Neovim scenarios. No restart-recovery proof was repeated.

Proposed correction for review: keep a document-scoped refresh pending when the guard defers it, then re-evaluate after accepted-feed catch-up and any local acceptance. Only publish once the replica and cursor describe the same accepted prefix under DI-mafan. Preserve suppression during unacknowledged edits. A regression should force the observed feed-before-ready ordering, verify the saved snapshot advances after catch-up, and exercise a newer accepted record during publication. The current snapshot API has no caller-supplied cursor; any change to that contract needs a separate decision. No correction was implemented.

The isolated processes exited and `/tmp/jj169b-snapshot-freshness.32BvhJC7` was removed and verified absent (exit 0). The Pion comparison remains not run. DR-rubaj stays open for snapshot freshness and broader acceptance.

Next: Review the pending-refresh behavior and its regression before changing product code.

## DI-tonad checked snapshot refresh verification

Implemented intake A–C from [TE-sotoh](../thought-experiments/TE-sotoh-deferred-snapshot-refresh.md) against `7242c166305ba697201f85c9c1bff343c8497b87`. The browser retains a refresh on its document relay, replays the durable snapshot and accepted suffix, and sends the reconstructed replica and its inclusive replay cursor only when they match the ready browser without unresolved local edits. It keeps one checked publication in flight and never retries through the legacy cursorless path. The checked endpoint authorizes the mutation and serializes cursor validation and save with document acceptance. The legacy endpoint path, dependencies, and DTLS exchange are unchanged.

The isolated archive used the following commands. The generated `web/app.js` in the working checkout is byte-identical to the bundle the browser fixtures ran.

```sh
# From web/ in the archive
npm run build
npm test
# From the archived Go module
GRID_EDITOR_RECONNECT_PROOF=1 go test -mod=readonly -modcacherw ./service \
  -run '^(TestCheckedSnapshotCursor|TestServerStoresLoopbackSnapshot|TestHeadlessBrowserPublishesDeferredSnapshotAfterCatchUp|TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed|TestHeadlessBrowsersRecoverFromOlderSnapshotAfterRelayRestart|TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart|TestPostSyncReturnsFirstLocalReceiptAcrossRetryAndRestart)$' \
  -count=1 -v -timeout=180s
go test -mod=readonly -modcacherw ./service \
  -run '^TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart$' -count=1 -v -timeout=60s
GOFLAGS=-modcacherw errcheck ./...
```

- **New browser checks passed.** Startup deferral saved the expected replica prefix (1.89s). With another document record accepted before the in-flight POST took the lock, the request returned `409`, preserved the previous snapshot, and retried after catch-up with the correct replica and cursor (2.49s). The fixture passed in 4.49s.
- **Checked endpoint and legacy checks passed.** Covered omission versus zero, malformed and future cursors, valid and denied/mismatched authorization, identical and conflicting same-cursor retries, the inclusive conflict boundary, durable preservation on `409`, unrelated log gaps, cursor regression, and the legacy response.
- **DI-mafan controls passed in the final group.** Both browsers and replay agreed on seven accepted records. In the restart case both reopened browsers started at cursor 15 and replayed four later records. The fixture deliberately holds checked writes once it captures the older online snapshot, including during fresh-browser startup. This keeps the older-snapshot setup reproducible, leaves cursorless writes observable, and preserves every existing assertion. The initial archive lacked the sidecar initializer's modules. After supplying the installed pinned modules, the first restart-control run observed a legitimate checked refresh advance the snapshot from cursor 15 to 21, which prompted the fixture-only hold. The first-receipt deduplication check passed.
- **DI-pataz passed individually, with a group-run failure recorded separately.** The final Go group exited 1 in 27.103s because the DI-pataz fixture timed out waiting for the initial browser edit to reach the Neovim sidecar after a direct-peer receipt deadline. That attempt did not reach restart/replay assertions. Its individual rerun on the same final files exited 0 in 9.56s. It reopened from stale snapshot cursor 5, retained the exact Neovim record at offset 6, and rendered the recovered text in a fresh browser with B offline. No change was made to the DI-pataz test body or DTLS behavior.
- **Build and static checks passed.** The focused JavaScript file passed 11 tests, the browser JavaScript suite passed all 102 tests, and `errcheck ./...` and `git diff --check` exited 0.

The processes exited and `/tmp/jj169b-snapshot-refresh.VzeTVeiE` was removed and verified absent (exit 0). The full Go suite and Pion comparison did not run. DR-rubaj remains open for review and broader direct-DTLS acceptance.

Next: Review the scoped DI-tonad diff before committing.

## Browser-to-browser acceptance checkpoint at `4796aa05`

The original `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` passed individually on `4796aa05aa706725c4dd5a3c58e08600e887eb78` in 10.75s (package 10.766s, exit 0). The fixture body matched the earlier failing revision byte for byte.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserEditorsConvergeThroughDirectDTLS$' -count=1 -v -timeout=90s
```

- **Accepted feed passed.** Node A reached the required two accepted document records.
- **Rendering passed.** Reopened Browser A displayed Browser B's exact edited text.
- **Snapshot persistence passed.** Node A's saved snapshot contained Browser B's exact edited text. This is the same assertion that failed at `8dc24c9b`.

The run logged one DTLS receipt deadline and two receiver frame EOFs. No code or fixture changed. Cleanup verified removal of the private run root. This focused checkpoint does not close DR-rubaj or qualify the full Go suite. The Pion comparison remains not run.

### Individual mixed-editor, loss/restart, and shutdown checks

Ran each unchanged fixture in a separate Go test process from one clean archive of `4796aa05aa706725c4dd5a3c58e08600e887eb78` with pinned dependencies and fictional data. The browser and sidecar processes used isolated local node roots and browser profiles.

```sh
for fixture in TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS \
  TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart \
  TestDirectDTLSRetriesAfterLossAndReceiverRestart \
  TestDirectDTLSShutdownWaitsForUDPRelease; do
  go test -mod=readonly -modcacherw ./service -run "^${fixture}$" -count=1 -v -timeout=90s
done
```

| Fixture | Individual result | Acceptance, rendering, and persistence | Transport observations |
| --- | --- | --- | --- |
| `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` | Passed, 5.67s (exit 0) | Browser-to-sidecar edit, return acceptance on both nodes, and the reopened Chrome rendering passed. The fixture has no durable snapshot assertion. | No DTLS errors logged. |
| `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` | Failed, 27.02s (exit 1) | Both sender snapshot assertions passed, the proxy confirmed a dropped datagram, and B rendered the first edit. The receiver rebound, then B reached only one of the required two accepted records (`service/browser_startup_test.go:1043`). Final B rendering was not reached. The fixture does not assert saved snapshot text on B. | One receipt deadline, one receiver frame EOF, and two handshake deadlines. The handshake deadlines preceded the post-restart feed failure. |
| `TestDirectDTLSRetriesAfterLossAndReceiverRestart` | Passed, 0.52s (exit 0) | The receiver reached one accepted record after becoming available and two after the confirmed same-endpoint restart. The fixture asserts feed counts. | No DTLS errors logged. |
| `TestDirectDTLSShutdownWaitsForUDPRelease` | Passed, 0.11s (exit 0) | Repeated same-port rebinds passed, including shutdown while an accepted handler was blocked and after a complete receipt while the receiver awaited sender close. The restart subtest verified exact accepted envelope identities in the reopened feed. The fixture has no document snapshot assertion. | Eight receiver frame EOFs in the intentional partial-frame cancellation loop and one `dtls fatal: conn is closed` receipt write during intentional shutdown. |

The per-fixture commands continued after the failed browser loss/restart test. No product code, fixture, or dependency changed. Cleanup verified `/tmp/jj169b-dtls-acceptance-4796.RgtC7EKD` was absent after the processes exited. The full suite and Pion comparison did not run. DR-rubaj remains open for broader qualification.

Next: Review the isolated browser restart failure at the receiver acceptance boundary.

### CID diagnostic for the missing browser restart edit

Ran the same browser loss/restart fixture once at `4796aa05aa706725c4dd5a3c58e08600e887eb78` in `/tmp/jj169b-browser-restart-cid.mxCycdTn`. The run used pinned dependencies, the existing assertions and 90-second limit, and test-archive observations only. The observer recorded successful durable queue additions, each send start/result with its CID, restart markers, and A/B feed snapshots. It did not change retries, deadlines, or delivery behavior.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart$' -count=1 -v -timeout=90s
```

The fixture failed in 29.76s (package 29.773s, exit 1). After B restarted it had one of two expected accepted records. Independent replay of A's feed identified the record that changes the document `browser-dtls-recovery` from the original browser edit to `browser edit persisted while receiver restarted`. The accepted record belonged to `browser-alice`, had offset **9**, CID `bafkreiaj3jvscr55gegb3sya2yywaefm7vw4byo7nucssvpssg6otehd54`, and change SHA-256 `72782e26197170d9e71bd25a951c8bd5546e433b24a885c01b2c9836f05918e0`. A accepted it at `02:05:28.751503003` UTC on December 27 and saved snapshot cursor 10.

| UTC time | Trace |
| --- | --- |
| `02:05:28.704769`–`02:05:28.704900` | The previous scan persisted offsets 5–8 and set the next scan cursor to 9, before the second document edit was accepted. |
| `02:05:28.704924` | Send began for offset 5, CID `bafkreict2ppluxdeckor7axgphwmxegsmpyxuazwsjkzyuwiv5zc6q6uqi`. It was already in flight when A accepted offset 9. |
| `02:05:29.912408` | B rebound after confirmed shutdown. |
| `02:05:33.705672` and `02:05:38.707042` | Sends for offsets 5 and 6 ended in handshake deadlines. Offset 6 was CID `bafkreicz3xueqx4pjcbctrnxoy4gvkuhbjagbas74r7f6mgvq44o44kpk4`. Neither received an acceptance receipt. |
| `02:05:41.928170` | At the failed assertion, the durable ledger still showed scan cursor 9 and pending offsets 5–8. Offset 9 was absent, with no queue-add or send event for its CID. B's post-restart feed still held only the first record, CID `bafkreib2wlhrocwzrr7i3q3tdttqddcixpc3io24zgk4y5gjgl7dujzxde` at B offset 3. |
| `02:05:41.931480` | Send at offset 7, CID `bafkreib6347fglmcy5gwgxsousa2l276utgwmotwfesqh5mj6vuits7wg4`, ended with context cancellation during fixture cleanup. |

The last confirmed boundary for the second edit's exact CID is A's durable acceptance and feed replay. The sender's serial pass was still handling the earlier batch and had not returned to the scan that would include offset 9 by the time the fixture failed. The handshake deadlines consumed time on earlier entries. No transport outcome was observed for the target CID itself, and no acceptance of that CID was observed on B. The run did not establish why the earlier handshakes timed out.

The fixture exited and the approved private directory was removed after the sanitized evidence was recorded. Its absence was verified (exit 0).

Next: Review queue scanning between bounded send attempts under DR-rubaj while preserving causal eligibility, durable retry state, and DI-bulur shutdown. No product-code change has been made.

## DI-hufif admission-only DTLS verification

[TE-lorad](../thought-experiments/TE-lorad-dtls-queue-admission-between-sends.md) items 1–5 are locked under DI-hufif. The worker takes a fixed, offset-ordered send batch as before. It rescans for durable admission after each completed attempt while active, and newly admitted work waits for the next pass. The scanner derives its page and cursor from one captured log view. The ledger stages the queue and cursor together and publishes them in memory only after the saved file is replaced. Existing envelopes, eligibility, retry history, receipt behavior, bounds, and shutdown are preserved.

Ran each fixture individually in a clean archive of `4796aa05aa706725c4dd5a3c58e08600e887eb78` with the five scoped Go files copied in and the pinned modules unchanged. The command for each test below was `go test -mod=readonly -modcacherw ./service -run "^<fixture>$" -count=1 -v -timeout=60s`.

| Fixture | Result | Evidence |
| --- | --- | --- |
| `TestPeerDeliveryPagePreservesRacingAppend` | Passed, 0.00s (package 0.021s) | The captured page did not skip the later append. The next page reached it across an ineligible gap, and a capped page stopped at the first unqueued eligible offset. |
| `TestDTLSDeliveryLedgerAddPreservesStateOnWriteFailure` | Passed, 0.01s (package 0.024s) | Forcing the staging write to fail preserved the committed file byte for byte and left both the pending map and cursor unchanged. A successful retry preserved the earlier retry history and reopened with the new entry and cursor. |
| `TestDirectDTLSQueuesNewEnvelopeBetweenAttemptsAndDeliversAfterRestart` | Final individual run passed, 10.05s (package 10.063s) | CID `bafkreiffbz26jnqm5etvbxpovnlfzvx3lczyh7z7dj6fays4znq7banbta` at offset 2 was queued with its exact envelope and scan cursor 3 before the original batch ended. It was not sent in that batch, survived sender restart, and was accepted once by B. |
| `TestDirectDTLSRetriesAfterLossAndReceiverRestart` | Passed, 0.52s (package 0.521s) | Unchanged feed and same-endpoint restart assertions passed. |
| `TestDirectDTLSShutdownWaitsForUDPRelease` | Passed, 0.12s (package 0.133s) | Both shutdown subtests passed. The partial-frame cancellation loop logged eight receiver EOFs and the interrupted receipt logged a closed-connection error. |
| `TestDirectDTLSPersistentQueueSkipsBlockedEnvelopeAndRetriesAfterRestart` | Passed, 0.06s (package 0.070s) | Unchanged assertions verified that the later eligible envelope progressed and the earlier retry resumed after restart. |

The first admission-regression run reached durable admission and verified the fixed batch, then timed out at the new test's initial five-second receiver observation wait (10.03s, exit 1). The final test gives the restarted receiver up to 20 seconds to observe existing bounded retries. No production deadline, retry rule, or assertion was changed. The passing run logged the intentional withheld-receipt deadline, two closed-connection receipt writes during shutdown, and a subsequent receipt deadline and receiver EOF before convergence.

`GOFLAGS=-modcacherw errcheck ./...` and `git diff --check` exited 0 on the final changes. The tested Go files match the working copy. The private `/tmp/jj169b-dtls-admission.Dpr0Ir49` directory was removed and verified absent after all processes exited. The browser-restart fixture, full Go suite, and Pion comparison did not run. Earlier durable admission is verified. Delivery before the browser fixture's deadline remains open under DR-rubaj.

Next: Review the scoped DI-hufif diff before committing.

### Original browser-restart fixture at `e9f6601`

After verifying that `origin/jj/collab-editor-scriptable-lifecycle` matched `e9f66011e03156717e7d9b0f16f61148ac9fbace`, ran the original fixture once from a clean archive of that commit. Its test body was byte-for-byte identical to the one at `4796aa05`. No observer code, product edits, or assertion changes were added.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart$' -count=1 -v -timeout=90s
```

The fixture hit the 90-second package timeout (90.012s, exit 1). The stack showed the fixture blocked in `chromedp.Cancel` while closing A's second browser session (`service/browser_startup_test.go:1112`, called at `:1030`). It had passed the first receiver feed and rendering checks and stopped B for the restart. It never reached the second sender snapshot assertion or the receiver rebind and post-restart acceptance checks. A read-only sample before timeout still showed the first edit in both saved snapshots at cursor 4.

The log contained one sender receipt EOF, one receiver frame EOF, and 16 handshake deadline errors. The run did not correlate those events with a CID or establish delivery of the second edit. The DI-hufif admission regression's initial failed run and final passing run remain separate. The full suite and Pion comparison did not run. Verified removal of the isolated runtime. DR-rubaj remains open.

### DI-zogub bounded Chrome teardown verification

Verified the harness-only diff in a clean archive of `e9f66011e03156717e7d9b0f16f61148ac9fbace` with only `service/browser_startup_test.go` overlaid. The fixture body and acceptance assertions were byte-for-byte unchanged. The helper bounds graceful Chrome close to two seconds and the owned allocator join to three seconds, shortening them as needed within the existing package deadline. Browser-action and teardown errors are reported together. A failed graceful close remains visible after a successful allocator join.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestCloseHeadlessBrowser$' -count=1 -v -timeout=90s
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart$' -count=1 -v -timeout=90s
GOFLAGS=-modcacherw errcheck ./...
```

- **Deterministic helper checks passed.** Exit 0, fixture 3.90s (package 3.920s). Normal close passed. The unanswered close surfaced a deadline error even after the owned allocator joined. The fallback-expiry case preserved the original close error and reported Chrome's exit as unconfirmed after its three-second wait.
- **Original browser-restart fixture failed separately.** Exit 1 in 4.64s (package 4.655s), within the unchanged 90-second package budget. At `service/browser_startup_test.go:1002`, the first A browser session reported `close Chrome direct-DTLS browser session: graceful Chrome close: context canceled (owned allocator joined)`. It did not reach the first sender snapshot assertion, B's startup, or any post-restart check. This run surfaced a teardown failure and confirmed allocator cleanup. It did not reproduce the earlier second-session hang or exercise the earlier post-restart delivery failure.

`errcheck ./...` and `git diff --check` exited 0. No product or dependency change was made. There were no remaining fixture processes, and removal of `/tmp/jj169b-browser-teardown.RPnPLbDw` was verified. The full suite and Pion comparison did not run. DR-rubaj remains open.

Next: Review the uncommitted harness diff and the separately recorded first-session teardown failure.

### Real Chrome close comparison without editor activity

Ran four fresh `about:blank` sessions in a test-only archive of `e9f66011e03156717e7d9b0f16f61148ac9fbace` with the uncommitted DI-zogub helper and pinned chromedp v0.13.0. The private diagnostic compared the previous call sequence with the bounded helper, both with normal close and with deliberate cancellation of the action context before close. It did not start an editor, DTLS node, or browser acceptance fixture.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestChromeCloseComparisonDiagnostic$' -count=1 -v -timeout=60s
```

| Case | Close trace | Owned Chrome process |
| --- | --- | --- |
| Previous cleanup, normal close | `Browser.close` command 18 received its matching successful response. After the socket closed, `chromedp.Cancel` returned `nil`. The previous helper reported success. | Allocator joined. |
| Bounded helper, normal close | Command 18 also received a successful response. `chromedp.Cancel` returned `nil`, with the parent browser context already canceled. The helper nevertheless reported `graceful Chrome close: context canceled (owned allocator joined)`. | Allocator joined. |
| Previous cleanup, action context canceled before close | DevTools disconnected and the browser context was canceled before `chromedp.Cancel` began. No close command was observed. `chromedp.Cancel` returned `context canceled`. | Allocator joined. |
| Bounded helper, action context canceled before close | Same pre-close cancellation and no observed close command. `chromedp.Cancel` returned `context canceled`, and the helper preserved it. | Allocator joined. |

The normal bounded case confirms a race in the helper. On success, pinned `chromedp.Cancel` calls its browser context canceler before returning. The graceful-close child's `Done` becomes ready while the helper is waiting for the buffered result. Selecting that child cancellation can report a false failure even when the command succeeded and chromedp returned `nil`. The earlier editor fixture did not trace the command or return value, so this comparison does not assign it the same cause. The controlled cases demonstrate a distinct path where cancellation is already real before the close call. Both controlled cases also logged `TempDir RemoveAll` errors because Chrome profile directories were not yet empty, giving the diagnostic exit 1 (3.544s), despite confirmation that the owned Chrome process was reaped in each case. Allocator completion does not prove that every descendant finished its profile writes.

Smallest proposed correction: keep the existing deadline-bearing close context, but supervise the call with an independent timer and use the `chromedp.Cancel` return value when it completes. Normal parent-context cancellation after an acknowledged close must not override a successful return. Retain any actual close error or supervisor timeout and keep the bounded owned allocator wait. Add a deterministic case where graceful close cancels its parent and then returns `nil`, while retaining the pre-canceled and unanswered failure coverage. This correction has not been implemented and would not change the earlier DTLS delivery result under DR-rubaj.

The private comparison directory was removed and verified absent after the owned processes exited. The browser-restart fixture was not rerun.

### DI-fozut graceful-close supervisor correction

Verified the corrected harness on a clean `e9f66011e03156717e7d9b0f16f61148ac9fbace` archive with the working test file overlaid and the blank-page observer confined to the archive. The fixture body remained byte-for-byte identical. The supervisor now waits for the actual `chromedp.Cancel` return or its independent graceful timer. Parent cancellation alone no longer supplies a result. The 2-second graceful limit, 3-second allocator wait, package deadline, and all acceptance assertions stay in force.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestCloseHeadlessBrowser$' -count=1 -v -timeout=90s
go test -mod=readonly -modcacherw ./service -run '^TestChromeCloseComparisonDiagnostic$' -count=1 -v -timeout=90s
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart$' -count=1 -v -timeout=90s
GOFLAGS=-modcacherw errcheck ./...
```

- **Helper tests passed** (4.01s, package 4.011s, exit 0). A successful close canceled its parent and then returned `nil`, and the supervisor retained success. Genuine timeout and unconfirmed allocator-exit behavior remained visible in the other cases.
- **Real Chrome comparison passed** (3.23s, package 3.236s, exit 0). Normal previous and corrected cleanup both received a successful close response, returned `nil`, and joined the owned allocator. The two controlled pre-close cancellations both produced a genuine `context canceled`; both allocators joined. No profile-cleanup error occurred in this comparison. The earlier comparison's profile-cleanup failures remain recorded separately.
- **Original browser-restart fixture passed individually** (13.11s, package 13.117s, exit 0). Both sender snapshot assertions, receiver rebind, two accepted records after restart, and final browser rendering passed. The log included one sender handshake deadline and one receiver handshake cancellation. This is a separate acceptance result from the previous post-restart delivery failure and from the 90-second Chrome teardown timeout at `e9f6601`.

`errcheck ./...` and `git diff --check` exited 0. The tested source matched the working diff. The approved `/tmp/jj169b-chrome-close-correction.uTzc10Cl` directory was removed and verified absent after the owned processes exited. No product code or dependencies changed. The full Go suite and Pion comparison did not run. DR-rubaj remains open pending broader qualification.

Next: Review the combined uncommitted DI-zogub and DI-fozut harness diff before committing.

## Full `make check` at `15e3b8b`

Ran `make check` once from the root of a clean archive of the pushed revision `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce`. The private runtime used Go 1.24.13, Node 22.22.1, Chrome 158.0.8127.36, and Neovim 0.9.5. Installed dependency copies matched 27 browser and four sidecar package-lock entries. The local awareness package was copied inside the archive. Go modules were read from the installed offline proxy cache with `GOFLAGS="-mod=readonly -modcacherw"`. Writable runtime state, profiles, caches, and logs were kept inside the private root. `GRID_EDITOR_RECONNECT_PROOF` was unset, so the recipe retained its default opt-in behavior. The recipe, assertions, and timeouts were unchanged.

```sh
make check
```

Started `2026-12-27 02:44:17 UTC` and exited at `02:47:26 UTC` with status **2**. `go vet ./...` passed. `go test ./...` exited **1**, so Make stopped at `Makefile:73`. `errcheck`, browser tests and build, and the sidecar build were not reached by this invocation. No package-wide timeout was reported. The `service` package failed in 158.468s and `transport` failed in 11.038s.

| Failing test | Observed boundary |
| --- | --- |
| `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` (14.34s) | The sidecar accepted and posted its return edit and B reached two records. A reached only one of two expected records (`browser_startup_test.go:653`). Final Chrome rendering was not reached. |
| `TestHeadlessBrowserRecoversNeovimEditAfterDirectDTLSRestart` (10.43s) | A's initial browser snapshot assertion passed, but the sidecar did not emit the expected change (`browser_startup_test.go:711`). No restart/replay result was obtained. |
| `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` (34.91s) | Node A's second Chrome action hit its context deadline. Graceful close returned `context canceled`, with the owned allocator joined (`browser_startup_test.go:1032`). The second snapshot and post-restart B assertions were not reached. |
| `TestDTLSSendTimesOutWaitingForReceipt` (5.00s) | `peer did not receive the change` (`transport/dtls_test.go:354`). Receiver frame EOF was logged. The receipt-timeout assertion was not reached. |
| `TestDTLSSendCancelsWaitingForReceipt` (5.01s) | `peer did not receive the change` (`transport/dtls_test.go:502`). Receiver frame EOF was logged. The receipt-cancellation assertion was not reached. |

The full run lacks passing current-revision evidence for mixed-editor return convergence, cold-restart replay in the mixed-editor fixture, and browser loss/restart within the suite. The separate browser-restart candidate pass is preserved above. No browser-to-browser, direct loss/restart, or UDP shutdown failure was reported, but the default test output did not print individual passes for those fixtures in the failing service package. The current-revision two-host aggregate was not run. The older Tailscale proof remains historical evidence. The Pion comparison remains not run and is separate from the acceptance checklist. DR-rubaj stays open.

After recording the results, verified the isolated processes had exited and removed `/tmp/jj169b-make-check-15e3b8b.1QMKq6eZ`. The path was verified absent (exit 0). Only this coordination report changed in the working checkout.

### Unreached check stages, run individually

Used a second clean archive of `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce` with the same pinned local dependencies and isolated environment. The browser and sidecar lock checks matched 27 and four installed package versions respectively. Each command ran from the same directory as in `Makefile`, independently of the other outcomes. The two browser commands were recorded separately. The original `make check` remains failed (exit 2). It was not rerun.

| Working directory and exact command | Result |
| --- | --- |
| Module root, `go vet ./...` | Passed in the original `make check`. |
| Module root, `go test ./...` | Failed (exit 1) in the original run with the five failures above. |
| Module root, `errcheck ./...` | Passed individually (exit 0). |
| `web/`, `npm test` | Passed individually (exit 0). 102 passed, zero failures or skips. |
| `web/`, `npm run build` | Passed individually (exit 0). Built `app.js` inside the archive. |
| `cmd/grid-nvim-sidecar/`, `npm run build` | Passed individually (exit 0). Rebuilt the sidecar assets inside the archive. |

The saved output shows both receipt fixtures waited for the receiver's `received` signal and failed before the handler received a complete frame. They share `testDTLSSendWithoutReceipt` and emitted receiver frame EOF. Consequently, those attempts did not test a withheld receipt or explicit caller cancellation. The logs do not say whether either receiver read the length header, received a partial body, or only saw EOF when the fixture shut down.

The browser/Neovim return edit was accepted at B but did not appear as a second accepted record on A. The mixed-editor restart fixture reached A's initial snapshot but not the sidecar change event. These can be compared with the recorded pre-handler failures, but neither localizes the stop to a DTLS frame read. The browser loss/restart run stopped at the second Chrome action before receiver rebind. The earlier traced application body stall suggests a testable hypothesis for the receipt fixtures; the saved full-run evidence does not establish a common transport cause.

The approved `/tmp/jj169b-check-tail-15e3b8b.LMCf6jfE` directory was removed and verified absent (exit 0). No dependency, assertion, timeout, or product code changed. The two-host aggregate and Pion comparison did not run. DR-rubaj stays open.

Next: Run one approved archive-only diagnostic of `TestDTLSSendTimesOutWaitingForReceipt` before another full-suite run. Record sender handshake and header/body write results, receiver header/body read counts, handler entry, and cancellation or close timestamps. Preserve the existing fixture behavior and deadlines so a receipt failure remains distinguishable from incomplete request delivery.

### Single receipt-timeout trace at `15e3b8b`

Ran the existing fixture once in a clean archive of `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce` with Pion DTLS v3.1.15 unchanged. The archived transport recorded application frame, handler, and close events in memory and printed them after the test. The fixture's assertions and all deadlines were unchanged. No socket-arrival or Pion queue instrumentation was added.

```sh
go test -mod=readonly -modcacherw ./transport -run '^TestDTLSSendTimesOutWaitingForReceipt$' -count=1 -v
```

The fixture passed in 15.01s (package 15.032s, exit 0). Times below are from the diagnostic's process start. The table covers the parent withheld-receipt exchange, separate from its subtests.

| Time | Observed event |
| --- | --- |
| 3.003 ms | Sender handshake returned successfully. |
| 3.047 ms and 3.097 ms | Sender wrote all 4 request-header bytes and all 16 body bytes. |
| 3.124 ms and 3.131 ms | Receiver read all 4 header bytes and all 16 body bytes. |
| 3.131 ms | Receiver handler entered and withheld the receipt as intended. |
| 5.007704 s | Sender receipt-header read returned 0 bytes with the exchange deadline. |
| 5.007737–5.007841 s | Sender closed the connection. |
| 15.013809 s | Test cleanup released the handler. The subsequent receipt write saw a closed connection, after the intended timeout had already passed its assertion. |

The stalled-write subtests passed for both exchange deadline and caller cancellation. The partial-receipt subtest also passed. Its sender read the four-byte receipt header and four of eight receipt body bytes before the intended deadline.

This attempt reached the intended receipt boundary. It did not reproduce the full-run failure `peer did not receive the change`, or the earlier confirmed pre-completion request-body loss where the sender wrote the body, the receiver delivered only the header, and the handler never ran. This single passing application trace does not establish where the full-run failure stopped or whether it shares the earlier mechanism. No Pion comparison or full-suite rerun was performed. DR-rubaj remains open.

After recording the sanitized trace, verified the isolated process had exited and removed `/tmp/jj169b-receipt-trace-15e3b8b.seHJoQXU` (exit 0). Only the coordination report changed in the working checkout.

Next: If another targeted trace is approved, seek a failing pre-handler sample with the same frame observations and preserved deadlines. Do not change receipt handling based on this passing run.

### Bounded receipt-timeout trace follow-up

Ran three fresh test processes from a clean `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce` archive. The temporary in-memory frame observations, assertions, deadlines, and Pion DTLS v3.1.15 pin matched the single trace above. The command for each process was `go test -mod=readonly -modcacherw ./transport -run '^TestDTLSSendTimesOutWaitingForReceipt$' -count=1 -v`. The run was capped at three processes, with a stop on `peer did not receive the change` or `exchange ended before peer received the change`.

| Attempt | Outcome | Sender handshake returned | Receiver received 4-byte header and 16-byte body and entered handler | Sender receipt-header read ended with deadline and 0 bytes |
| --- | --- | --- | --- | --- |
| 1 | Passed, exit 0 (package 15.027s) | 5.578 ms | 5.679 ms | 5.008415 s |
| 2 | Passed, exit 0 (package 15.018s) | 2.655 ms | 2.728 ms | 5.006808 s |
| 3 | Passed, exit 0 (package 15.016s) | 2.597 ms | 2.656 ms | 5.005981 s |

Times are relative to each process start. All stalled-write and partial-receipt subtests passed on each attempt. The pre-handler failure was not reproduced. Each receiver entered the handler after a complete request, so none showed the earlier header-only request-body loss. The original full-check failure remains unexplained by these runs. The bounded run stopped after attempt three. No receipt handling change, Pion comparison, or full-suite rerun was made. DR-rubaj remains open.

The private `/tmp/jj169b-receipt-trace-bounded.c4bvffc8` directory was removed after recording the outcomes. Its absence was verified (exit 0). Only the coordination report changed.

### Browser-restart Chrome action trace at `15e3b8b`

Ran one isolated instance from a clean archive of `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce` using Go 1.24.13, the pinned chromedp v0.13.0 and Pion DTLS v3.1.15, and fictional fixture edits. The archive-only observer logged the start and result of each existing Chrome action, changed values seen by the readiness poll, and the teardown result. It also read A's accepted count, snapshot cursor, and delivery ledger before A's second Chrome session and at fixture return. The actions, readiness predicate, assertions, 20-second browser action deadline, and 90-second package timeout were preserved.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart$' -count=1 -v -timeout=90s
```

The fixture passed in 23.36s (package 23.373s, exit 0). All four Chrome action sequences completed and all four teardown calls returned nil. Times below are relative to the action run for each browser. Each poll sampled `connecting…` / `status-connecting` with both transport labels showing polling, then returned with both showing WebRTC and `ready` / `status-ready`.

| Chrome session | First readiness sample | Ready sample | Action run | Teardown |
| --- | ---: | ---: | --- | --- |
| A first, before B starts | 4.333s | 4.534s | Passed | Passed |
| B first | 2.116s | 2.596s | Passed | Passed |
| A second, after B's shutdown and before rebind | 1.952s | 2.167s | Passed | Passed |
| B final, after rebind | 2.569s | 2.808s | Passed | Passed |

For A's second session, navigation and editor visibility completed before the readiness poll began at 1.945s. The last poll sample was `browser sync: webrtc · awareness: webrtc · path: relay`, with status text `ready` and class `status-pill status-ready`. A entered this session with one accepted record, snapshot cursor 4, and zero pending or failed deliveries. The fixture verified A's second saved edit, B's recovery to two accepted records, and B's rendering of the second edit after rebind. A ended with two accepted records, snapshot cursor 10, and zero pending or failed deliveries. The transport log separately recorded two DTLS handshake deadlines on outbound delivery, one before B's first Chrome session and one after A's second Chrome session ended. Neither was a Chrome action deadline.

B's deliberate unavailability did not block A's local readiness in this run. A's ledger showed zero failed deliveries before A's second session, and the poll never sampled a delivery warning. The run therefore does not establish whether the peer-delivery warning held the readiness predicate false in the earlier full check or whether another action stalled there. The earlier full-check Chrome action deadline and its separate graceful-close cancellation remain recorded, as do the older pre-fix teardown hang and the three passing receipt traces. No readiness, dependency, or product-code change was made. The full check remains failed, the Pion comparison remains not run, and DR-rubaj remains open.

Verified that no diagnostic process referenced `/tmp/jj169b-browser-readiness-15e3b8b.Zb2S0GZ3`, removed it after recording the evidence, and verified its absence (exit 0). Only this coordination report changed in the working checkout.

Next: Keep the full-check action deadline open and leave readiness behavior as-is. This approved diagnostic stopped after one run.

### Instrumented full Go suite at `15e3b8b`

Ran one instrumented suite from a clean archive of `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce` with fictional fixture data. The runtime matched the earlier full check: Go 1.24.13, Node 22.22.1, Chrome 158.0.8127.36, Neovim 0.9.5, chromedp v0.13.0, and Pion DTLS v3.1.15. The installed copies matched 27 browser and four sidecar lockfile versions, with the local awareness package copied into the archive. Go used the installed offline module proxy with `GOFLAGS="-mod=readonly -modcacherw"`. The default Go concurrency, test timeouts, readiness predicate, assertions, and opt-in settings were preserved. The supervisor capped the suite invocation at 15 minutes with zero retries.

```sh
go test -json -count=1 ./...
```

Started 2026-12-27 at 03:03:31.609 UTC. Finished at 03:06:24.708 UTC after 173.101s, exit **1**. Three assertions failed in `service` (130.654s). No Go package timed out, and the outer cap did not terminate the run. `transport` passed (16.097s). The JSON stream recorded 182 passing, three failing, and two skipped tests or subtests. The two skips were the existing opt-in local-relay browser proofs. Twelve packages passed, one failed, and ten contained no tests.

The archive-only observers captured Go test run, pause, resume, and outcome events. They also logged Chrome actions and readiness state changes, independent teardown results, sidecar message types, feed counts and saved cursors, direct UDP listener start and shutdown, handshake outcomes, frame byte counts, handler entry, and per-envelope send results. A supervisor sampled only the suite's observed descendants and aggregate load about once a second. The frame trace measures application writes and reads. It does not measure UDP datagram arrival, the receiver's handshake completion, or the proxy's per-datagram forwarding. Synchronous trace writes and browser console events can perturb scheduling, including the interval between writing a frame header and body. Sampling adds overhead and can miss short-lived processes. There was no same-run uninstrumented control to quantify those effects. All times below are UTC.

| Test failure | Time and last confirmed boundary |
| --- | --- |
| `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` (21.70s) | Ran 03:04:38.362–03:05:00.067. Browser B rendered its edit and saved it at snapshot cursor 16 by 03:04:47.954. At 03:04:59.970, A's accepted feed still had **1 of 2** expected records (`browser_startup_test.go:576`). The final A browser and snapshot assertions were never reached. On the B-to-A return path, send attempts at outbound offsets 7, 8, and 10 wrote a 4-byte header and a 676-byte body each. A's application read all four header bytes, then zero body bytes with EOF after the sender's receipt wait ended. Offset 9 received an acceptance receipt. The trace did not identify which outbound CID carried B's edit, so the partial deliveries cannot be assigned to that exact change. |
| `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` (25.56s) | Ran 03:05:27.874–03:05:53.430. B's first browser rendered the initial edit. A's second Chrome session, after B's confirmed shutdown, reached WebRTC sync, WebRTC awareness, and `status-ready` at 03:05:40.507. Its Chrome actions and teardown returned nil. A saved the second edit at cursor 10 by 03:05:41.375. B rebound its UDP listener at 03:05:41.379, then still had **1 of 2** expected accepted records at 03:05:53.392 (`browser_startup_test.go:1048` in the archive). The earlier Chrome action deadline did not recur. Offset 5's handshake began before rebind and timed out afterward. Offset 6 started after rebind and also timed out. The next attempt was canceled at teardown. No post-rebind request reached the observed application-frame read, and the final B browser never opened. The trace does not identify the second edit's exact CID in the queue or show where the handshake stalled on the proxy path. |
| `TestDirectDTLSPersistentQueueSkipsBlockedEnvelopeAndRetriesAfterRestart` (5.01s) | Ran 03:06:10.303–03:06:15.311. For intentionally blocked offset 0, the sender completed its handshake and wrote 4 header bytes and 564 body bytes. The receiver read 4 header bytes, then **0 of 564** body bytes and EOF after the sender's 5-second receipt wait ended. The handler never ran for that attempt and never returned the intended `retry` receipt. Offset 1 then reached the handler and its acceptance receipt returned at 03:06:15.311, at the same millisecond as the fixture reported `timed out waiting for 1 synchronized messages` (`dtls_peer_test.go:570`). The fixture stopped at the initial feed wait before checking bypass order, restarting A, or checking replay and deduplication. This locates the offset 0 stall at the same application-frame boundary as the earlier header-only observation. Datagram arrival and the pre-completion mechanism were not measured here. |

The two earlier mixed-editor failures did not recur. Browser/Neovim convergence passed (6.71s). The mixed-editor restart passed (15.46s), including the expected older saved snapshot at cursor 5, replay of the exact accepted Neovim record at offset 6 (0.12s), and fresh-browser rendering with B offline (2.25s). The expected stale snapshot in that fixture is recovery evidence. Both receipt tests also passed with all 4 header and 16 request body bytes reaching the handler. The withheld-receipt test (15.02s including subtests) reached its intended deadline. The caller-cancellation test passed in under 0.01s. The direct transport loss/restart fixture (0.30s), same-port UDP shutdown fixture (0.12s), and DI-hufif admission regression (5.07s) passed in this suite.

Across 166 resource samples, aggregate one-minute load ranged from 40.58 to 49.69. The service and transport test processes overlapped in 15 samples, Chrome and transport in 12, and Chrome and Node in 19. All three failed tests started after the transport package exited at 03:04:29.031. The failed browser windows overlapped owned Chrome subprocesses, peaking at 12 in each. The queue failure window showed neither Chrome nor Node in its five samples. No DTLS UDP bind failure was logged. Resource overlap does not establish a cause for any of the failures.

The original `make check` remains failed (exit 2), with its separate Chrome action deadline and five original Go failures preserved. This instrumented run did not execute the Makefile recipe or the unrun Pion comparison. No dependencies, readiness logic, or product code in the checkout changed. DR-rubaj remains open.

The supervisor found no remaining live observed suite processes. Removed `/tmp/jj169b-suite-diagnostic.CDMroSWZ` after preserving the sanitized evidence and verified the directory was absent (exit 0). Only this report changed in the checkout.

Next: Review the distinct pre-frame handshake and incomplete-frame boundaries before selecting a follow-up under DR-rubaj. The approved diagnostic ended after one suite run.

### Focused restart through the existing packet-loss proxy at `15e3b8b`

Ran one instrumented fixture from a clean `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce` archive using Go 1.24.13 and Pion DTLS v3.1.15 from the installed offline module cache. It used the existing fixture proxy with one configured datagram drop, the normal DTLS send path, and B's persisted identity. The five-second handshake, exchange, and shutdown-wait limits were preserved. Only the archive contained the temporary fixture and trace logging. The proxy's forwarding and error-exit behavior was preserved. The trace records application and socket API results and captures no packet contents. Logging can affect scheduling.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestDiagnosticRestartThroughExistingPacketLossProxy$' -count=1 -v -timeout=90s
```

The fixture failed in 11.03s (package 11.043s, exit 1) at its post-rebind delivery assertion. All times below are UTC on 2026-12-27. The proxy listened at `127.0.0.1:37986` and targeted B at `127.0.0.1:45447`.

| Time | Last observed boundary |
| --- | --- |
| 03:15:45.872 | The original client (port 51272) obtained `accepted` for the first envelope after the configured drop. B had one matching accepted record. B's shutdown then returned successfully. |
| 03:15:45.873 | A new client (port 49216) sent while B was down. The proxy created upstream flow port 36066 and its first send returned successfully. Both the original and down-phase return loops then exited on upstream `read: connection refused` before cleanup. |
| 03:15:48.878 | A retransmission from port 49216 reached the proxy. The upstream write returned zero bytes with `write: connection refused`. The shared forwarding loop exited immediately, before B rebound. This was the last observed forwarding event. |
| 03:15:50.874 | The down-phase attempt hit its handshake deadline. B rebound the same endpoint with the same certificate bytes and fingerprint. A fresh client (port 43617) began a handshake to the same proxy. |
| 03:15:55.876 | The fresh client reached its handshake deadline. The proxy never logged a read or a new flow for port 43617, and B never reached a request-frame read from that attempt. B still had one feed record. |

For the second envelope, CID `bafkreiekb33f3pxb5ozpcts2xfw273s6qle73l24rqevxzbbjyk3urcweq`, B had zero matching accepted sync records and zero matching raw records. The acceptance requirement of exactly one record with the original envelope bytes and change bytes failed because there was no record to compare. B's replacement node then confirmed shutdown, and proxy cleanup returned successfully.

This run directly shows how a refused write for one fixture flow stops forwarding for fresh clients after B returns. The earlier browser-restart suite trace did not record the proxy errors, so this is a demonstrated explanation for the focused reproduction. It does not establish that every historical handshake timeout had the same cause. The incomplete-frame failures after successful sender handshakes and the Pion comparison remain separate. The comparison remains not run. No repository code, dependencies, or readiness behavior changed, and no broad suite was rerun. The original `make check` remains failed and DR-rubaj stays open.

Verified that no diagnostic process referenced `/tmp/jj169b-restart-proxy.0m2OHiJE`. Removed the directory after preserving the evidence and verified it was absent (exit 0). Only this report changed in the checkout.

Next: Review a fixture-only correction that retires a failed upstream flow while keeping the shared forward loop alive for new clients. Require the same restart sequence to deliver the second envelope exactly once by CID and exact bytes before returning to browser acceptance.

### DI-parul fixture proxy flow retirement

Locked DI-parul under DR-rubaj before editing the test helper. The proxy now retires a failed upstream flow while its shared forwarding loop stays available. Retirement removes only the current map owner, and shutdown closes and joins owned sockets and workers while surfacing unexpected shared-listener errors. The original browser-restart test function and its assertions match the original archive byte for byte. No production DTLS source, dependency, readiness behavior, packet-drop count, or test deadline changed.

Both archives used revision `15e3b8b0412bcfdc9edbcc05cf21e56d1f7d1bce`, with the Go 1.24.13 and Pion DTLS v3.1.15 pins. The baseline contained only the new continuation assertion with the original proxy. The candidate contained the working test-file changes. Runtime files were isolated and no suite retry was used.

| Check | Result |
| --- | --- |
| Original helper, `go test -mod=readonly -modcacherw ./service -run '^TestPacketLossProxyContinuesAfterUpstreamWriteFailure$' -count=1 -v -timeout=90s` | Expected failure, exit 1 (test 2.00s, package 2.019s). The receiver saw no later datagram and the forwarding assertion reported `i/o timeout`. |
| Candidate, `go test -mod=readonly -modcacherw ./service -run '^TestPacketLossProxy(ContinuesAfterUpstreamWriteFailure\|PreservesReplacement\|ReportsSharedListenerFailure\|DeliversAfterReceiverRestart)$' -count=1 -v -timeout=90s` | Passed, exit 0 (package 6.054s). The first three tests each passed in under 0.01s. The same-endpoint and same-identity restart passed in 6.02s. B accepted exactly one copy of the second CID, with exact change bytes and exact raw envelope bytes. |
| Unchanged browser restart, `go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart$' -count=1 -v -timeout=90s` | Passed once on the candidate, exit 0 (test 19.54s, package 19.570s). The fixture verified the configured drop, persistence of both browser edits at A, B's second accepted record after rebind, and B's rendering. The log contains upstream `connection refused` events during receiver downtime and Chrome DevTools event-decoding warnings. |
| Candidate static error check, `GOFLAGS="-mod=readonly -modcacherw" errcheck ./...` | Passed, exit 0. |

The earlier instrumented suite and original `make check` remain failed. The incomplete-frame failures and the unrun Pion comparison are separate. No full suite was rerun and DR-rubaj remains open.

Verified no owned test, browser, or check process referenced `/tmp/jj169b-proxy-retirement.vvAwiXw6`. Removed it after recording the results and verified its absence (exit 0).

Next: Review the four-file diff and the separate baseline, candidate, and unchanged browser-fixture outcomes before committing DI-parul.

### Full make check at 71b4c8c

Ran unchanged `make check` once from a clean archive of pushed DI-parul revision `71b4c8cf4fb7530c63f97252ecdc15bb1fc8842b`. The remote branch `origin/jj/collab-editor-scriptable-lifecycle` matched that commit. Go 1.24.13, Node 22.22.1, Chrome 158.0.8127.36, Neovim 0.9.5, and Pion DTLS v3.1.15 matched the earlier check. Installed dependency copies matched 27 browser and four sidecar lockfile versions, with the local awareness package copied within the archive. The run used the same offline Go proxy and `GOFLAGS="-mod=readonly -modcacherw"` setup. The recipe, default test concurrency, assertions, and timeouts stayed unchanged.

The first setup under `/tmp/jj169b-make-check-71b4c8c.bqUArS8q` stopped while copying dependencies with `No space left on device`. It never invoked `make check`. The partial directory was removed and verified absent. The actual run used the approved lab filesystem root.

```sh
make check
```

Started 2026-12-27 at 03:31:15 UTC and finished at 03:34:21 UTC, 186 seconds, exit **0**.

| Stage | Result |
| --- | --- |
| `go vet ./...` | Passed. |
| `go test ./...` | Passed. The `service` and `transport` packages finished in 140.222s and 16.111s respectively. No failing test or package timeout was reported. |
| `errcheck ./...` | Passed. |
| `cd web && npm test && npm run build` | 102 tests passed, zero failures or skips. The browser bundle built inside the archive. |
| `cd cmd/grid-nvim-sidecar && npm run build` | The sidecar bundle built inside the archive. |

There were no failing boundaries in this invocation. The original failed `make check` at `15e3b8b`, the later instrumented failures, and the original-helper control failure remain recorded separately. A single passing full check at `71b4c8c` does not resolve the intermittent incomplete-frame issue. The default recipe did not opt in to the DI-mafan browser reconnect proofs, run the Pion comparison, or run the current-revision physical two-host aggregate. DR-rubaj remains open.

Verified that no fixture process remained associated with `/home/jj/lab/.jj169b-make-check-71b4c8c.W5inEwhz`, removed it after recording the results, and verified its absence (exit 0). No production source, test source, dependency, or tracked bundle changed during the check.

Next: Keep the passing full check with DI-parul as current local evidence and retain the unresolved incomplete-frame and two-host items under DR-rubaj.

### Opt-in DI-mafan browser proofs at 721b573

Ran the two existing proofs individually in a clean archive of `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc`. This documentation-only revision has the same tested source and dependency pins as `71b4c8c`. The runtime used Go 1.24.13, Node 22.22.1, Chrome 158.0.8127.36, the installed offline Go proxy, and pinned copies matching 27 browser and four sidecar lockfile versions. The tests used fictional content, isolated Chrome profiles, and unchanged assertions.

The first invocation of each test exited 1 before starting Chrome. The archive had only the browser dependencies, and the sidecar document initializer could not import `@automerge/automerge`. Added the pinned sidecar dependencies to the same archive, verified the initializer with fictional input, then ran both unchanged commands:

```sh
GRID_EDITOR_RECONNECT_PROOF=1 go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed$' -count=1 -v -timeout=90s
GRID_EDITOR_RECONNECT_PROOF=1 go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowsersRecoverFromOlderSnapshotAfterRelayRestart$' -count=1 -v -timeout=90s
```

| Proof | Result after setup correction |
| --- | --- |
| `TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed` | Passed, exit 0 (13.20s, package 13.247s). Both browsers exactly matched independent replay of seven accepted records. The two offline submissions were each accepted once. |
| `TestHeadlessBrowsersRecoverFromOlderSnapshotAfterRelayRestart` | Passed, exit 0 (12.18s, package 12.204s). Both browsers and replay of seven accepted records agreed before restart. The reopened relay preserved the older snapshot and its accepted suffix. Both reopened browsers, including a fresh profile, started at cursor 15 and recovered four suffix records. |

Confirmed no diagnostic process remained associated with `/home/jj/lab/.jj169b-mafan-721b573.9kZszZyx`. The prior Pion comparison archives under `/tmp/jj169b-dtls-version-compare.wqnV5eEh` remain as previously directed. That comparison is still not run. The incomplete-frame issue remains open.

The physical two-host aggregate still needs current-revision evidence for headed browser-to-browser convergence, Neovim-to-headed-browser convergence, and exact-once loss/restart recovery over direct DTLS on the two hosts. The historical Tailscale proof and the prior full-check result are unchanged. No full suite or two-host tests ran here. DR-rubaj remains open.

Removed the private DI-mafan runtime after preserving both results and verified its absence (exit 0). No source, test, dependency, or tracked bundle changed.

Next: Qualify the current revision with the three documented physical-host proofs on a reachable second Tailscale host.

### Physical-host preflight at 721b573

Checked 2026-12-27 03:46:23 UTC.

| Host | Preflight |
| --- | --- |
| Framework (`framework16`) | Checkout and upstream matched `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc`. The local source and tests matched the candidate, with only the DI-mafan result report uncommitted. Go 1.24.13, Node 22.22.1, Neovim 0.9.5, Chrome 158.0.8127.36, the built sidecar, and the local runner tools were present. The X11 session on `:1` responded to `xdpyinfo`. Tailscale had an IPv4 address. |
| cdint | The existing alias resolved to its Tailscale address. Tailscale reported the peer offline and both bounded Tailscale probes timed out. Batch SSH to port 22 timed out before a remote command ran (exit 255). The remote checkout, tools, and headed Wayland session could not be verified. |

| Physical-host proof | Result |
| --- | --- |
| `make dtls-two-host-browser-proof` | Not run. cdint preflight did not pass. |
| `make dtls-two-host-neovim-browser-proof` | Not run. cdint preflight did not pass. |
| `make dtls-two-host-recovery-proof` | Not run. cdint preflight did not pass. |

No proof processes, relay state, browser profiles, or artifacts were created. DNS, certificates, and shared infrastructure were unchanged. The historical two-host evidence, the local DI-mafan results, and the passing local `make check` remain separate. The incomplete-frame issue and DR-rubaj remain open.

Next: Bring cdint online on the established Tailscale network with SSH reachable and its desktop session signed in. Recheck the remote revision, tools, and headed browser access before running the three proofs.

### Physical-host proofs at 721b573 after cdint reconnected

On 2026-12-27, cdint came back online on the established tailnet and accepted batch SSH. The Tailscale preflight received a response via DERP. The SSH account connected to the existing Wayland compositor, and the desktop D-Bus session responded. cdint had Chrome 146.0.7680.177. Framework's X11 display responded and used Chrome 158.0.8127.36, Go 1.24.13, and Neovim 0.9.5. The configured fixture ports were free. cdint's checkout was `34f6af418fc63869fc7cbd45a10b903a17c0eb9d`. The existing runners built the relay and browser bridge from a clean Framework archive of `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc` and copied the same binaries to cdint for each proof. The remote checkout was not used to build or run them and was left untouched. The archived browser and sidecar dependencies matched their lockfiles. The runners and assertions were unchanged.

| Command and UTC interval | Result |
| --- | --- |
| `DTLS_REMOTE_SSH=cdint make dtls-two-host-browser-proof`, 04:00:33–04:02:23 | Passed, exit 0. The headed sessions matched rendered text and Automerge replica hashes in each direction. The required presence and convergence assertions passed. |
| `DTLS_REMOTE_SSH=cdint make dtls-two-host-neovim-browser-proof`, 04:02:23–04:03:19 | Passed, exit 0. The actual Neovim plugin and headed cdint browser converged in both directions, with the required presence and persisted replica checks. |
| `DTLS_REMOTE_SSH=cdint make dtls-two-host-recovery-proof`, 04:03:19–04:04:39 | Failed, Make exit 2 (runner exit 1). It reached the late assertion requiring the first restarted cdint browser to visibly show a stale peer replica as `not converged`. The capture instead showed `converged with 1 peer` with both status classes set to `status-ready`. |

The recovery proxy logged 21 dropped and 21 duplicated datagrams. Replaying the exact signed envelope returned an acceptance receipt, and cdint's accepted feed count stayed at one at that checkpoint. During receiver downtime Framework saved a delivery ledger with 11 pending entries and one failed retry. After restart both nodes had exactly two durable document messages, and their persisted text and replica bytes matched. Both fresh cdint captures rendered the restarted text. The refresh capture also shows green convergence, but the runner stopped at the previous stale-status assertion before evaluating its final refresh-status assertion. This records the exact capture boundary. It does not establish whether a stale peer observation ever preceded the green capture in this run.

The three evidence directories and command logs are retained at `/tmp/jj169b-two-host-721b573.lI0H7ROH`. Before-and-after inventories matched for the temporary runtime directories and remote browser profiles. Removed the private source archive, build caches, and transient local browser directory after verification. No DNS, shared certificates, shared infrastructure, or code changed. The incomplete-frame issue and DR-rubaj remain open. No full local suite was rerun.

Next: Review how the recovery fixture establishes and captures a stale peer observation before evaluating its red-to-green status assertions. Preserve the passing delivery and exactly-once checks.

### DI-hubis controlled stale-to-matching awareness recovery candidate

Locked DI-hubis before editing the recovery runner and proof bridge. The candidate uses the earlier and current replica IDs observed in Framework’s editor. Once the Framework browser has exited, the fixture republishes its observations via the normal signed awareness endpoint under the same Framework participant. The runner checks the exact signed message on cdint before and after each capture. The bridge's opt-in replica pair gate uses the existing transport conditions and allows capture independently of the color being asserted. The default bridge callers still require ready status. The existing full persisted-text and replica equality checks, counts, loss injection, deadlines, and red and green assertions are preserved.

| Check | Result |
| --- | --- |
| `go test ./cmd/grid-dtls-bridge -count=1` | Passed, exit 0 (package 0.011s). It covered paired flags, default readiness, and exact replica-pair checks independent of color. |
| `bash -n scripts/test-two-host-dtls-recovery.sh` and `errcheck ./...` | Passed, exit 0. Bash syntax also passed after the correction below. |
| `DTLS_REMOTE_SSH=cdint make dtls-two-host-recovery-proof` | The one invocation used archived revision `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc` plus the initial DI-hubis diff. It ran 04:12:54–04:13:48 UTC and failed with Make exit 2 (runner exit 1). The exact-envelope replay returned `accepted` and the durable retry gate passed with 11 pending and one failed entry. It stopped at the first controlled awareness publication: an unintended literal `+` made the jq filter invalid, and Framework rejected the empty payload with HTTP 400. The expected stale pair was never established. Neither color assertion nor the later persisted-replica and final-count assertions were reached. This was a fixture setup failure. |
| Corrected runner, local awareness helper check | Passed. After fixing the continuations, exercised the actual shell helpers with fictional responses. Both stale and matching publication payloads and matching signed-message and capture checks succeeded. The guard rejected a wrong displayed pair and a superseded signed observation. The corrected runner establishes the observation before launching each capture. It has not run on both hosts. |

The earlier physical recovery proof remains failed at its stale-status assertion. Its passing delivery, persistence, and exactly-once evidence remains recorded above. The attempted candidate also does not establish network recovery plus controlled stale-to-matching awareness/UI verification. The incomplete-frame issue and DR-rubaj remain open. No other physical or full local suites ran.

The attempt log, actual runner used, partial recovery evidence, and local helper check are retained in `/tmp/jj169b-controlled-recovery.b3EbHqZo`. The relay runtime directories were gone on both hosts after the attempt. The already-started cdint bridge removed its isolated browser profile after its existing deadline. Final local and remote runtime inventories matched their initial inventories. The source archive, build caches, and transient local browser directory were removed.

Next: Review the uncommitted DI-hubis diff and approve one physical-host run of the corrected runner before claiming controlled awareness/UI verification passed.

### DI-hubis corrected physical-host run

Ran the corrected, uncommitted DI-hubis runner and bridge over the existing Framework and cdint hosts from a clean archive of `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc` plus the approved fixture files. The runner and bridge sources in the archive matched the working diff. The prior jq setup failure remains recorded separately with its own evidence. This invocation ran from 04:17:30 to 04:19:15 UTC on 2026-12-27 with the existing deadlines.

```sh
DTLS_REMOTE_SSH=cdint make dtls-two-host-recovery-proof
```

Overall result **failed**, Make exit 2 (runner exit 1). The controlled setup succeeded for both phases, and the runner stopped at the stale-stage UI assertion.

| Check | Observed result |
| --- | --- |
| Network delivery, persistence, and deduplication | Passed. The runner observed injected loss and duplicate datagrams (21 each), an acceptance receipt for exact envelope replay with the receiver count still one, and a pre-restart ledger with 10 pending and one failed entry. After restart each relay had exactly two accepted document records. Persisted text and full replica bytes matched, and both cdint captures rendered the expected recovered text. |
| Controlled stale observation | Established. Framework republished its actual captured older replica ID `hW9Kg4Y2KV0AkQIC`. cdint had that exact signed observation before and after capture. The browser displayed local `hW9Kg/BkwxYArAMD` and peer `hW9Kg4Y2KV0AkQIC`. Its convergence pill was red and read `not converged`, while its main status still read `ready` with `status-ready`. The combined stale-color assertion failed. |
| Controlled matching observation | Established. Framework then published the measured current ID `hW9Kg/BkwxYArAMD`, and cdint had the same signed observation before and after capture. Both displayed IDs matched. The capture showed `converged with 1 peer` and both green classes. The runner stopped on the earlier red assertion, so its final green assertion did not execute. The exact green predicate passed when evaluated separately against the retained capture. |

This is network recovery with controlled awareness/UI evidence. The red observation was established by normal relay awareness publication. The remaining UI failure is the main status in the captured stale state. The test did not establish that natural restart timing produces that state or how long the main status remained green.

Retained the runner used, logs, signed observation records, browser PNG/JSON, and node state in `/tmp/jj169b-controlled-recovery.nxh6xpKc`. The failed setup attempt retains its evidence under `/tmp/jj169b-controlled-recovery.b3EbHqZo`. The local and remote runtime/profile inventories matched their pre-run state. Removed the private source, caches, and transient local browser directory after verification. No commit was made. DR-rubaj and the incomplete-frame issue remain open.

Next: Review the stale-state main-status evidence before choosing a follow-up. Preserve both controlled replica gates and both UI assertions.

### DI-nison local awareness status regression on the original bundle

Locked DI-nison before adding `TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges`. Ran it from an archive of `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc` with only the named test added. The archived `web/app.js` matched the tracked original byte for byte. The isolated runtime used Go 1.24.13, Node 22.22.1, Chrome 158.0.8127.36, the installed offline Go proxy, and copied pinned browser and sidecar dependencies.

```sh
go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges$' -count=1 -v -timeout=90s
```

The regression failed as expected (exit 1, test 3.27s, package 3.277s). One Chrome document received matching, stale, and matching observations from the same fictional peer through normal relay awareness. The test held only the browser's document-state refresh responses. It released one response while the stale observation remained active, and recorded all five phases before evaluating the status assertions. The local and initial matching peer ID was `hW9Kg/P346UA0QEC`. The stale observation was `hW9Kg80LueAAzwEC`.

| Phase | Convergence pill | Main status | State responses held / applied |
| --- | --- | --- | --- |
| Matching baseline | Green `converged with 1 peer` | Green `ready` | 1 / 0 |
| Stale observation received | Red `not converged` | Green `ready` | 1 / 0 |
| Another refresh response held | Red `not converged` | Green `ready` | 2 / 0 |
| One response released while the peer stayed stale | Red `not converged` | Red `not converged` | 2 / 1 |
| Matching restored with further refreshes held | Green `converged with 1 peer` | Green `ready` | 2 / 1 |

The main status stayed green across a refresh interval with no completed state response and turned red after the single controlled release. A matching awareness event alone cleared that red status on this otherwise healthy connection. That final green capture does not test a disconnected, pending, transport-error, or failed-delivery state. The evidence supports recomputing both indicators on awareness updates from the latest transport, pending-edit, and delivery inputs. The priority order and candidate verification await separate approval.

No held response timed out. The test released remaining responses and restored its browser wrapper during teardown. `errcheck ./...` passed in the isolated archive. No owned process remained. Removed `/tmp/jj169b-replica-ui-status.W2bX8xk2` after recording the observations and verified its absence (exit 0). No product code, browser bundle, existing assertion, recovery runner, or proof bridge changed in this step. The physical-host recovery proof was not rerun and remains failed. DR-rubaj and the incomplete-frame issue remain open.

Next: Review the product status precedence and lock it separately before modifying the browser implementation.

### DI-donoh candidate status verification

Locked DI-donoh separately from the DI-nison test. The common browser status refresh now resolves the main indicator in this order: disconnected, transport error, unsynced or syncing, connecting, failed delivery, replica mismatch, then ready. Awareness observations and periodic relay state refreshes recompute from stored inputs. A sync transport error clears only on a connected relay's explicit ready event with no pending edits. A surfaced awareness error clears on successful awareness connection or when the editor changes to newly initialized clients. Matching peers do not clear transport errors or bypass pending or failed-delivery state.

Verified from `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc` plus the locked browser source changes and the unchanged DI-nison regression. The archive used Go 1.24.13, Node 22.22.1, Chrome 158.0.8127.36, the installed offline Go proxy, and pinned copies matching 27 browser and four sidecar lockfile versions. The checked-in bundle was rebuilt from those sources and matched the bundle embedded by the browser test.

| Check | Result |
| --- | --- |
| `node --test web/src/editor-status.test.mjs` | Both focused unit tests passed, including matched and stale observations with active blockers and the connected-ready requirement. |
| `cd web && npm test` | 104 passed, zero failures or skips. |
| `cd web && npm run build` | Passed. Regenerated `web/app.js`. |
| `go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges$' -count=1 -v -timeout=90s` | Passed, exit 0 (test 4.46s, package 4.461s). Both indicators turned red on the stale awareness event before any state refresh was applied. They stayed red while another response was held and after releasing one response. Both returned green on matching awareness with subsequent refreshes still held. No held response timed out. |

This verifies the local awareness-to-status path with the candidate bundle. The original-bundle failure remains recorded separately under DI-nison, and the failed two-host recovery result under DI-hubis remains unchanged. No physical-host proof or full Go suite was rerun. The recovery runner, bridge, and existing recovery assertions were unchanged for DI-donoh.

No owned process remained. Removed `/tmp/jj169b-replica-ui-status.5sfYdWFx` after recording results and verified the directory was absent (exit 0). The current diff remains uncommitted. DR-rubaj and the incomplete-frame issue remain open.

Next: Review the candidate diff and local verification before committing or authorizing any physical-host rerun.

### DI-jofol awareness transport recovery amendment

Verified the DI-jofol working-tree candidate over `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc` in `/tmp/jj169b-awareness-recovery.2qR6rNwo` using pinned local dependencies, fictional document content, and fixture-owned Chrome profiles. The decision was recorded before editing.

The active awareness client tracks send and receive observations independently. A validated same-document snapshot from a successful HTTP GET or the active live channel confirms receive recovery. An accepted HTTP POST confirms send recovery. Live socket `send()` has no acceptance signal. Observations from replaced clients and older operations cannot clear newer errors. DI-donoh status precedence and the wire format are unchanged.

| Command | Result |
| --- | --- |
| `cd web && npm run build` | Exit 0. Regenerated `web/app.js` and verified byte equality between the isolated and working copies. |
| `cd web && npm test` | Exit 0. All 105 tests passed, including the awareness transport and status precedence tests. |
| `go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserClearsAwarenessErrorAfterConfirmedRecovery$' -count=1 -v -timeout=90s` | Exit 0 (4.59s). Local selection, a state refresh, and an older matching response retained the newer receive error. A newer valid GET cleared only the receive error. The send error persisted while the recovery POST was held and cleared after the relay accepted it. |
| `go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowserUpdatesStatusWhenPeerReplicaChanges$' -count=1 -v -timeout=90s` | Exit 0 (3.97s and 4.21s). The unchanged regression verified both indicators across matching, stale, and matching observations. |
| `GOFLAGS="-mod=readonly -modcacherw" errcheck ./...` and `git diff --check` | Both exited 0. |

Four earlier attempts of the new recovery fixture exited 1 before observing a post-start receive error. The first (7.47s) never saw the held GET because the served page selected WebRTC. The next three (7.06s, 7.40s, 7.37s) reached the GET hold but timed out waiting for the 503 status. The last of those stopped at three total awareness GETs with `ready` still displayed. The final fixture selects polling through the test server, waits for a scheduled GET before arming the hold, and bypasses Chrome's same-URL cache queue for its awareness GETs. The bundle and assertions were unchanged across these fixture setup corrections. The pinned Chrome driver logged event decode warnings during the successful runs.

No fixture-owned process remained after local verification. Removed `/tmp/jj169b-awareness-recovery.2qR6rNwo` and verified its absence. This local run did not include a physical-host proof or the full suite. The earlier failed two-host result is preserved. DR-rubaj and the incomplete-frame issue remain open. The Pion comparison remains unrun.

### Current candidate physical-host recovery

Framework and cdint passed SSH and display preflight. Framework used Chrome 158 and Go 1.24.13, and cdint used Chrome 146 under its existing Wayland session. As in the earlier proofs, Framework built both hosts' relay and bridge binaries from the same candidate. cdint's checkout was left untouched. The candidate was the `721b5732b92a089deb7db0c29b9d4e7a21e1d2dc` archive plus the checksummed implementation and regression files for DI-hubis, DI-nison, DI-donoh, and DI-jofol.

`DTLS_REMOTE_SSH=cdint DTLS_RECOVERY_ARTIFACTS="$root/artifacts/recovery" make dtls-two-host-recovery-proof` ran 04:47:31–04:49:11 UTC on 2026-12-27 and exited 0. The original and corrected DI-hubis failures above remain separate runs.

- The proxy logged 42 drop and duplication events. Exact-envelope replay returned `accepted` and the post-duplicate receiver count remained one. After restart, both nodes saved the same full text and replica bytes and each retained exactly two document records. Both headed cdint captures rendered the recovered text.
- The controlled stale pair showed local `hW9Kg+a62OEArAMD` and peer `hW9Kg20QdvwAkQIC`. Both indicators showed `not converged` with `status-error`.
- The controlled matching pair showed `hW9Kg+a62OEArAMD` for both IDs. Convergence showed `converged with 1 peer` and the main indicator showed `ready`, both with `status-ready`.

The matching local and remote runtime inventories verified removal of the proof's runtime directories and Chrome profiles. Retained the candidate checksum manifest, runner, and proof evidence in `/tmp/jj169b-awareness-qualification.ZfO1C4PZ/artifacts`. The status evidence comes from controlled awareness publications, with network loss and restart exercised by the existing runner.

### Current candidate headed collaboration checks

| Command | UTC interval (2026-12-27) | Result |
| --- | --- | --- |
| `DTLS_REMOTE_SSH=cdint DTLS_BROWSER_ARTIFACTS="$root/artifacts/browser" make dtls-two-host-browser-proof` | 04:50:25–04:51:24 | Exit 0. Headed browsers converged in both directions and passed the text, replica, presence, and both status-indicator assertions. |
| `DTLS_REMOTE_SSH=cdint DTLS_NVM_BROWSER_ARTIFACTS="$root/artifacts/neovim-browser" make dtls-two-host-neovim-browser-proof` | 04:51:24–04:52:15 | Exit 0. The actual Neovim plugin and headed cdint browser converged in both directions and passed the rendered text, persisted replica, and presence assertions. |

Both runs used the same checksummed candidate and existing assertion and deadline settings. Their local and remote runtime/profile inventories matched the starting inventories after cleanup.

### Current candidate full check and reconnect proofs

`make check` ran unchanged from 04:52:16 to 04:54:15 UTC on 2026-12-27 and exited 0. `go vet ./...`, `go test ./...`, and `errcheck ./...` passed. The service package took 111.506s and transport took 16.028s. All 105 web tests passed, and both the browser and sidecar bundles built. The candidate source and tracked browser bundle matched the proof checksum manifest after the build.

Ran the two DI-mafan proofs in separate processes using the existing opt-in flag and unchanged assertions:

```sh
GRID_EDITOR_RECONNECT_PROOF=1 go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed$' -count=1 -v -timeout=90s
GRID_EDITOR_RECONNECT_PROOF=1 go test -mod=readonly -modcacherw ./service -run '^TestHeadlessBrowsersRecoverFromOlderSnapshotAfterRelayRestart$' -count=1 -v -timeout=90s
```

| Proof | Result |
| --- | --- |
| Offline replay into the accepted feed | Exit 0 (6.32s). Both browsers and the replay of seven accepted records agreed, including the offline edits. |
| Older snapshot after relay restart | Exit 0 (10.92s). Fresh browsers and accepted-feed replay agreed after restart. |

The previous failed full checks remain recorded above. The intermittent incomplete-frame failure was not reproduced in this qualification and remains open under DR-rubaj. The Pion comparison remains unrun.

Verified no fixture-owned processes remained, compared both hosts' final runtime inventories against preflight, and removed the qualification archive, caches, and transient data (exit 0). Only the proof evidence under `/tmp/jj169b-awareness-qualification.ZfO1C4PZ/artifacts` was retained.

Next: Keep the qualified candidate evidence with the branch and track the intermittent incomplete-frame failure under DR-rubaj.
