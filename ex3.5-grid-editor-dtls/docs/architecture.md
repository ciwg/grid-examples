# Ex3.5 decentralized DTLS Grid Editor architecture

`grid-editor` centers the PromiseGrid-facing contract in one place and keeps
the embodiment plumbing local.

## Current local-draft protocol inventory

These pCIDs are derived from the exact local profile bytes in `protocols/`.
They identify Ex3.5's current example contracts, not frozen upstream PromiseGrid
specifications or automatic independent-peer interoperability claims. The
complete implemented scope and non-claims are recorded in the
[implementation scope declaration](../CHANGELOG.md). Source: `DI-hadil`.

| Local draft profile | Current pCID | Canonical local source | Implemented role |
| --- | --- | --- |
| `live-document` | `bafkreidoqtzj76jlzzbytfrtni655k6zk4ymo2zuhgwnzqfiz6wtrgzwje` | [`protocols/live-document.md`](../protocols/live-document.md) | Relay-signed CRDT change carriage and embodiment-local replica convergence. |
| `live-awareness` | `bafkreiftpasvtmwbfa6ney4ff22gyh22pmlwoksnqvvhg2l7s6euuopjoq` | [`protocols/live-awareness.md`](../protocols/live-awareness.md) | Relay-signed latest-state presence carriage, applied-replica observation, and local presentation. |
| `document-metadata` | `bafkreih7sut3exri37qperlyvohk74vmreppzmcoxenjzozj6zkblanday` | [`protocols/document-metadata.md`](../protocols/document-metadata.md) | Relay-signed current metadata and catalog search. |
| `publish-document` | `bafkreibhvpjr5uddw5z5qmkkowfucawuvzr7hafvsc5djetkax3s6amt3a` | [`protocols/publish-document.md`](../protocols/publish-document.md) | Relay-signed publish manifests and CAS-backed local import/exchange resolution. |
| `restore-published-version` | `bafkreicugmkq4edygey752uexzxrte3rcvhldepptc7fzwf44qpfxijlgm` | [`protocols/restore-published-version.md`](../protocols/restore-published-version.md) | One relay-signed restore promise that names immutable publish provenance and carries its exact continuing CRDT change. |

## Topology

```text
Browser UI -> WebRTC DataChannel (DTLS) -> local node -> direct DTLS peers
Browser-local Automerge replica -/                 ^
                                                  /
Neovim plugin -> nvim sidecar -> local node -----/
                    local Automerge replica
```

Each local node owns:

- `Ed25519` identity
- repo-local pCID discovery from exact local spec bytes
- signed grid envelope creation and verification
- append-only message logging
- node-visible sync and awareness feed projection
- publish manifest signing and resolution
- CAS object persistence
- direct peer invitations, certificate pinning, and DTLS delivery retry
- per-peer durable delivery ledgers, including pending and failed envelopes

The browser UI and the Neovim sidecar own:

- local Automerge replicas
- local editing UX
- local cursor and selection wiring
- local HTTP calls into the service; the browser uses WebRTC DataChannels
  (DTLS-backed), while the Neovim sidecar retains WebSocket compatibility
  carriage

They do not define the peer-visible protocol truth. Source: `DI-lodug`;
`DI-tofug`; `DI-jilin`; `DI-ramuv`; `DI-tavul`.

Browser and Neovim remain local embodiments of their node. Nodes exchange
signed invitations out of band and carry signed envelopes directly over
fingerprint-pinned DTLS/UDP; this is an implementation-local transport choice,
not a new peer-visible protocol. Source: `DI-pirov`.

### Local relay reconnect and live snapshots

An open browser tab keeps unsent Automerge changes in memory in creation
order. It clears a pending change only when a matching receipt or accepted
feed record confirms it. After authorization, the relay atomically finds or
appends the submission under the same lock, so retrying an already accepted
change returns its existing record. A rejected or expired grant pauses
sending while the edits remain pending in the tab. To reopen an older saved
replica, the browser replays the accepted suffix from its saved cursor.
Source: `DI-mafan`.

The browser keeps a pending live snapshot refresh for the document through
startup and catch-up, waits for local acknowledgment, and allows one upload
at a time. It supplies `applied_cursor` to
`POST /api/local/documents/{id}/snapshot`. The replica contains the accepted
document changes before the cursor, and replay starts at the cursor. The
relay checks that inclusive boundary under its acceptance lock. An upload
that would omit a newer accepted change for the same document or regress
the cursor returns HTTP 409, as does a conflicting same-cursor retry. The
prior snapshot is preserved, and unrelated log gaps are allowed. An
identical same-cursor retry succeeds, explicit zero is checked, and
omission retains legacy behavior. The browser retries a conflict after
catch-up with a checked cursor. Source: `DI-tonad`.

### Direct-peer delivery and restart

Direct DTLS uses a five-second handshake deadline and a separate five-second
deadline for writing the request and reading the full receipt. A failed
exchange leaves the exact envelope pending. After writing a complete
receipt, the receiver waits up to one second for sender closure, with
shutdown able to cancel the wait. Same-endpoint restart requires confirmed
UDP release. The delivery worker rescans between bounded attempts and
commits the durable scan cursor and queued entries together. The current
send batch, causal eligibility, and retry cadence are preserved. Sources:
`DI-bulur`, `DI-dirav`, `DI-hufif`.

The [testing guide](testing.md#current-reconnect-and-restart-regressions)
distinguishes these delivery checks from the browser fixture's packet-loss
proxy and the open direct-DTLS qualification under DR-rubaj.

## Public versus internal boundaries

Public, PromiseGrid-facing:

- `protocols/live-document.md`
- `protocols/live-awareness.md`
- `protocols/document-metadata.md`
- `protocols/publish-document.md`
- `protocols/restore-published-version.md`
- signed `grid([42(pCID), payload, proof])` envelopes

Internal-only:

- local HTTP endpoints
- browser WebRTC DataChannel carriage for live document and awareness traffic
- Neovim sidecar WebSocket compatibility carriage
- bootstrap-secret and short-lived remote mutation capability handling
- browser polling loop and local UI state
- Neovim helper transport and `vim.system` plumbing
- browser-local review/workflow registry

## Remote mutation admission

The operator may configure a relay-local bootstrap secret. For remote HTTP or
WebSocket mutation, the relay uses it only to issue short-lived signed
capabilities scoped to an audience, document ID, selected profile pCID, and
`mutate` action; the relay verifies those claims and expiry on use. Loopback
mutation remains a local fast path.

This mechanism is not a fifth profile, a frozen PromiseGrid application-auth
API, a general person-identity system, or a cross-relay delegation/role
protocol. The relay key is the current app-node identity; participant and
capability audience fields are scoped local inputs. Source: `DI-hadil`;
`DI-povip`.

## Protocol roles

### `live-document`

- carries Automerge change packets for collaborative editing
- drives browser and Neovim replica convergence
- is durable and replayable

### `live-awareness`

- carries cursor, selection, display name, color, and typing presence
- carries an optional embodiment-observed Automerge replica identifier for
  visible convergence reporting
- is human-facing and ephemeral
- is kept separate from document truth; an observation is not authority over
  the document

### `publish-document`

- carries relay-signed publish manifests
- references CAS-backed text and replica objects
- supports current-state or saved-version handoff
- is separate from restore semantics and separate from live sync

### `restore-published-version`

- names one exact published manifest and one exact continuing Automerge change
- projects that one accepted artifact into the normal live sync feed on replay
- remains capability-gated, append-only, and non-authoritative; import still
  creates a new document and concurrent edits can merge with the result

### `document-metadata`

- carries relay-signed latest-state document metadata
- covers title, description, summary, tags, collections, favorite, and
  archived state
- powers relay-backed catalog search over known documents
- is separate from both live CRDT typing and publish/import exchange

Source: `DI-tofug`; `DI-ramuv`; `DI-tavul`; `DI-gosaf`; `DI-loruk`;
`DI-sukip`.

## Storage model

### Durable relay storage

The relay data root stores:

- the relay signing identity
- the append-only message log
- append-only relay-local rejected-envelope observations
- append-only relay-local remote-admission diagnostics
- CAS-backed signed envelopes
- CAS-backed signed metadata envelopes
- CAS-backed published text bytes
- CAS-backed published replica bytes
- CAS-backed restore envelopes, whose payloads carry the source manifest CID
  and exact continuing CRDT change
- `dtls/peers/*.json` durable per-peer delivery ledgers for envelopes awaiting
  direct-DTLS acknowledgement

These are the durable artifacts the relay can verify and serve back later.

Bounded malformed, invalid-proof, invalid-payload, and valid-but-unsupported
peer envelopes are retained as exact CAS bytes plus one `observations.jsonl`
record per receipt. They do not enter `message-log.jsonl`, accepted replay,
peer feed, or document/metadata projections. `no_supported_handler` states
only that this relay lacks a handler for the selected pCID; it does not make a
global validity claim. Each observation names the relay key that observed it.

Remote capability and bootstrap denials append non-secret local facts to
`admission-diagnostics.jsonl`: reason, time, transport, and observing relay.
They never retain bearer capabilities, bootstrap secrets, or raw WebSocket
frames. WebSocket framing and JSON failures remain connection-local carriage
errors rather than durable profile evidence. Source: `DI-pazis`; `DI-darif`;
`DI-lozut`.

### Embodiment-local state

The browser currently keeps some product-facing metadata locally:

- preferences
- recent docs
- local timestamps, bookmarks, and snapshots
- comments and review metadata
- saved versions used by the current publish flow

Relay-backed document metadata now covers title, description, summary, tags,
collections, favorites, archive state, and relay-backed catalog search.

The Neovim embodiment keeps its own local editor/session state and relies on
the relay for shared collaboration artifacts.

## Current browser UX note

The browser supports two distinct markdown view modes:

- `Preview`
  - opens the preview pane for the same document
- `Split View`
  - keeps editor and preview visible together

Underline is stored as raw `<u>...</u>` markup in the shared text stream so it
round-trips through CRDT sync, export, and publish flows. The browser editor
now renders that underline inline with inherited text color instead of
link-like styling.

## Convergence model

Live editing convergence is CRDT-based:

- browser uses Automerge locally
- Neovim sidecar uses Automerge locally
- relay stores and relays signed change traffic but is not the canonical text
  owner

Relay indexing still uses stable append ordering and lamport metadata where
needed for deterministic feed handling, but the shared document truth is no
longer a last-writer-wins text projection. Source: `DI-ramuv`; `DI-lumek`;
`DI-larok`.
