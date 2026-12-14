# Practical implementation notes

This is a practical guide to the implemented Ex3.5 product: a thin browser
shell, a local node, WebRTC DataChannels for browser-to-node carriage, and
direct DTLS/UDP for node-to-node envelope delivery.

## Keep the browser shell thin

- Serve only enough HTML, CSS, and JS to:
  - create the editor shell
  - bootstrap identity/session state
  - learn the active pCIDs
  - open the live transport
- Keep protocol meaning in the signed payloads and pCIDs, not in ad hoc
  front-end route behavior.

## Treat browser WebRTC as transport, not protocol meaning

- HTTP carries browser bootstrap, WebRTC offer/answer exchange, and the
  compatibility polling fallback. It is not the normal live editor carriage.
- The browser normally uses reliable WebRTC DataChannels. They are
  DTLS-backed; browser JavaScript does not expose raw DTLS/UDP.
- Do not let WebRTC messages become the new undocumented protocol.
- Keep the same protocol split:
  - `live-document`
  - `live-awareness`
  - `document-metadata`
  - `publish-document`

## Suggested bootstrap flow

1. Serve the thin browser shell.
2. Browser fetches a small bootstrap payload:
   - local/session identity hints
   - active relay URL and WebRTC offer endpoint
   - current pCIDs
   - document ID
3. Browser opens the live transport.
4. Browser joins the live document flow.
5. Browser starts separate awareness and metadata flows.

That keeps live typing, awareness, and document-management features explicit
instead of smearing them together in one opaque app channel.

## Map the current repo to that model

Current repo pieces already line up well:

- browser UI:
  - CodeMirror shell
  - local Automerge replica
  - local workflow/review state
- relay:
  - signer/verifier
  - CAS object store
  - append-only log
  - protocol-aware ingest/search/resolve behavior
- protocols:
  - pCID-selected meaning
  - separate live typing, awareness, metadata, and publish flows

The transport split is implemented. It does not change the high-level
contract boundaries.

## Keep durable and ephemeral flows separate

- `live-document` is durable CRDT change traffic.
- `live-awareness` is ephemeral social state.
- `document-metadata` is durable latest-state document labeling.
- `publish-document` is durable handoff/exchange.

Do not collapse those into one "session state" blob just because WebRTC is
available.

## Current codebase cautions

- Local mutation started as loopback-only hardening for the first single-host
  relay slice.
- `ex3` now adds a repo-local authenticated remote mutation mode: a bootstrap
  token mints short-lived document-scoped capabilities for browser or Neovim
  clients.
- That is PromiseGrid-aligned in direction, but still provisional rather than a
  frozen upstream app-auth API.
- Browser underline round-trips as raw `<u>...</u>` text and now renders in
  the browser editor with inherited text color so it no longer presents like a
  hyperlink.
- The browser markdown UI currently exposes a normal preview pane plus a split
  view that keeps editor and preview visible together. Keep that behavior in
  mind when remapping the shell onto a server-served bootstrap.

## Current Ex3.5 product status

- browser live `sync` and `awareness` prefer WebRTC DataChannels (DTLS-backed)
- Neovim retains WebSocket compatibility carriage
- independent nodes deliver signed envelopes directly over fingerprint-pinned
  DTLS/UDP and persist retry state per peer envelope
- the browser shows local and peer-observed replicas and turns red when they
  differ or delivery is blocked
- metadata and publish remain on the existing HTTP endpoints
- the optional remote-client bootstrap remains repo-local and provisional;
  it is not a general person-identity or delegation system

Both collaborating nodes must run a compatible Ex3.5 `live-awareness`
profile. The peer-observed-replica field changed that profile's pCID, so an
older build cannot supply the convergence evidence required by the current UI.
Upgrade both nodes before treating the convergence indicator as meaningful.

Run the three physical-host acceptance commands in `docs/testing.md` to prove
the actual browser, Neovim, restart/loss, duplicate-datagram, and refresh paths.
Source: `DI-pirov`.
