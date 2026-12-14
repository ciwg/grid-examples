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
