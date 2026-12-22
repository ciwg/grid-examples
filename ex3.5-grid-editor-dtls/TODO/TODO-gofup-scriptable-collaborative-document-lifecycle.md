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
