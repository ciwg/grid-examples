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

Next: Review the remaining receipt deadlines and full-suite failures under DR-rubaj.
