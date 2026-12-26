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

Next: Review the pushed local-relay delivery under 26-09 TODO 167. Track broader direct-DTLS qualification separately.
