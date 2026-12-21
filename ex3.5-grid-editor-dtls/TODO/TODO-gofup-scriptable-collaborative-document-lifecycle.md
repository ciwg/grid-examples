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
