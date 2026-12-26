# Scriptable collaborative document lifecycle

## Decision Intent Log

### DI-gofup

- Date: 2026-12-13 15:00:00 America/Los_Angeles
- Status: active
- Author: jj@thesalleys.com (JJ)
- Decision: Imported meeting minutes become ordinary shared, editable
  Datatracker-backed Grid Editor documents. A later reviewed snapshot is a
  distinct immutable/exportable artifact; it is not publication and does not
  stop editing of the live document.
- Intent: Replace HedgeDoc-style collaborative meeting-minute editing without
  conflating import, live collaboration, review snapshots, and publication.
- Constraints: Preserve Markdown source; apply Datatracker authorization to
  live document access; do not announce, export, or publish on import or
  snapshot; later edits must not alter a reviewed snapshot.
- Affects: generic document API, `grid-editor document` CLI, durable document
  state, reviewed snapshots, exports, tests, and product documentation.

### DI-vogun

- ID: DI-vogun
- Date: 2026-12-21 14:50:04 America/Los_Angeles
- Status: active
- Author: jj@thesalleys.com (JJ)
- Decision: Scope Datatracker import, open, list, freeze, and export to the
  minutes document's owning group. Require at least one linked session and
  consistent group and meeting ownership across linked sessions. Evaluate
  group-scoped roles in the owning group and honor Secretariat across groups
  only if the action's existing role settings explicitly list it.
- Intent: Close the demonstrated unrelated-group access gap while supporting
  same-group sessions that share a minutes record and keeping live collaboration,
  snapshot review, and publication as distinct operations.
- Constraints: Deny missing or inconsistent ownership before editor calls or
  success audit entries. Preserve the configured action role labels and current
  collaboration behavior at materials cutoffs and for inactive sessions. Reuse
  the Datatracker authorization helper and keep the mapping schema. Prove both
  owning-group success and unrelated-group rejection across all five actions.
- Affects: Datatracker collaborative minutes views, existing role checks, and
  regression tests. Analysis: [TE-duful](../docs/thought-experiments/TE-duful-datatracker-minutes-authorization.md).

### DI-bonub

- ID: DI-bonub
- Date: 2026-12-21 15:23:54 America/Los_Angeles
- Status: active
- Author: jj@thesalleys.com (JJ)
- Decision: Use an editor-origin iframe served by Ex3.5 for the compact browser editor. Datatracker is the first host.
- Intent: Keep the live editing workflow visually inside Datatracker and make the same editor surface reusable by another site.
- Constraints: Reuse Ex3.5's document and collaboration behavior. Datatracker owns user authorization, minutes mapping, and review controls. Verify editor-origin access control for draft content in addition to the authorized handoff, browser typing, direct peer collaboration, and immutable Datatracker export. Test the same contract with a second minimal host.
- Affects: Ex3.5 browser entry point and handoff, Datatracker's editor page, and browser integration tests. Route, session scope and renewal, and code and fixture paths remain open. Analysis: [TE-niduk](../docs/thought-experiments/TE-niduk-site-hosted-grid-editor.md).

### DI-mukuf

- ID: DI-mukuf
- Date: 2026-12-21 15:25:42 America/Los_Angeles
- Status: active
- Author: jj@thesalleys.com (JJ)
- Decision: Serve a compact Ex3.5 browser view at `/embed` on the editor
  origin. Permit configured host origins to frame it. Authorize an embedded
  browser session to read and edit its one draft and use presence.
- Intent: Let an authorized Datatracker user collaborate from the Datatracker
  page while giving another host the same generic editor entry point.
- Constraints: An editor instance hosting embedded drafts must enforce read
  authorization for those drafts across its browser-facing routes. A reload
  or expired editor session requires a fresh authorized host handoff.
  Datatracker controls review and export. The bootstrap credential stays
  server-side per DI-sokor.
- Affects: Ex3.5 embed route and frame policy, browser admission and renewal,
  draft-bearing reads, Datatracker's host page, and browser verification.
  Architecture: DI-bonub. Analysis: [TE-niduk](../docs/thought-experiments/TE-niduk-site-hosted-grid-editor.md).

### DI-lifir

- ID: DI-lifir
- Date: 2026-12-21 16:56:12 America/Los_Angeles
- Status: active
- Author: jj@thesalleys.com (JJ)
- Decision: Pass Datatracker's preferred profile name through the authorized
  embedded handoff as optional `display_name` metadata. Use the redeemed
  session's label for the editor badge and collaborator presence.
- Intent: Let editors recognize each other by their Datatracker profile names
  when they collaborate on the same draft.
- Constraints: Keep participant IDs and draft capabilities as the basis for
  access. Keep the profile name out of launch URLs, saved browser preferences,
  and durable handoff state. Retain the pending name in relay memory until the
  handoff is redeemed or expires. Fall back to a generic label if the name is
  unavailable. Keep standalone editor preferences and accept older handoff
  requests. Update the relay before Datatracker starts sending the field.
- Affects: Datatracker's server-side handoff client, the relay's handoff
  request, storage and redemption, and the embedded browser's presence label.
  Verify with two distinct authorized Datatracker accounts and a frame reload.
  Analysis: [TE-vokof](../docs/thought-experiments/TE-vokof-embedded-profile-name.md).

### DI-mafan

- ID: DI-mafan
- Date: 2026-12-25 22:51:54 America/Los_Angeles
- Status: active
- Author: jj@thesalleys.com (JJ)
- Decision: Adopt Alternative 2 in [TE-rozoj](../docs/thought-experiments/TE-rozoj-editor-reconnect-retry.md) for one open browser tab reconnecting to its local Ex3.5 relay. Queue exact Automerge changes in creation order, keep one unresolved send in flight, and clear an edit only on an accepted record or receipt that matches that submission. Check the accepted feed when an acknowledgment is ambiguous. After validating mutation authorization, atomically look up or append the local submission under the existing `PostSync` lock. Match document, authenticated participant, recipient, and exact change bytes. Return the existing accepted record on a retry.
- Intent: Make offline edits reach both live browsers and the replayable accepted feed. A feed check before retry can race a late append. Perform deduplication where the relay serializes the append.
- Constraints: Keep the queue in memory for the open tab. Use the current live-document message, `/sync` route, feed, and receipt formats. Reuse the accepted local feed for lookup and restart recovery. An expired or rejected grant pauses sending and leaves edits visibly pending. Recovery submissions carry change bytes without snapshot fields. Suppress recovery snapshot writes that could advance beyond their verified accepted prefix. An older valid snapshot is a bootstrap prefix and reopening must replay its accepted suffix. A retry receipt cannot replace or advance a snapshot. A checked-cursor snapshot upload and recovery of unsent changes across a tab close require separate decisions. Datatracker's authorization, handoff, and publication boundaries remain governed by DI-gofup and DI-mukuf.
- Affects: Edit `web/src/automerge-relay.js`, `web/src/main.js`, and `service/app.go`. Use `pendingSyncChanges`, `drainPendingSyncChanges`, `acknowledgeSyncChange`, and `findAcceptedLocalSync` for the new queue and lookup code. Use current naming conventions for incidental local variables. Regenerate `web/app.js` with the existing build. Extend `web/src/automerge-relay.test.mjs`, `service/app_test.go`, and `service/browser_startup_test.go`. Retain `TestHeadlessBrowsersReplayOfflineEditsIntoAcceptedFeed` and add `TestHeadlessBrowsersRecoverFromOlderSnapshotAfterRelayRestart`.
- Runtime scope: For one verification run, create one private directory matching `/tmp/jj169b-retry.*` and limit test-created reads, writes, and deletion to that root. Examples include `relay/`, `chrome-a/`, `chrome-b/`, `chrome-fresh/`, and build caches. Use OS-allocated loopback ports and fictional content. Remove the directory after recording the results.
- Acceptance: Exercise failure before append, loss of an acknowledgment after append, retries racing the original and across restart, dependent queued edits with a concurrent peer, stale snapshot cursors, and rejected grants. Require one accepted record per retried submission and exact agreement between both browsers and independent accepted-feed replay. After relay restart, serve the deliberately older snapshot before observing both reopened browsers, including a fresh profile, recover all later accepted edits. These are requirements. Commit `3633a67` is the reproduced failing baseline.
- Implementation approval: Pending separately. JJ approved intake items 1–14 for this decision record. 26-09 TODO 167 remains open.
- Implementation authorization: JJ authorized implementation under DI-mafan in the subsequent review.

## Scope

Implement the generic requirements in
`/home/jj/lab/cswg/datatracker-artifact-mapper/docs/collab-editor-requirements.md`.
The Grid Editor API remains generic: no meeting, Datatracker, source-system,
or publication identifiers enter its document or snapshot records.

## Acceptance

- [x] Create/import a normal editable Markdown document with a server ID and
  valid collaborative replica.
- [x] Persist generic metadata, idempotency behavior, and discovery.
- [x] Create immutable review snapshots and export exact snapshot Markdown.
- [x] Preserve live editing after a snapshot.
- [x] Cover authorization, browser/second-embodiment opening, and existing UI
  import/export regression behavior.
