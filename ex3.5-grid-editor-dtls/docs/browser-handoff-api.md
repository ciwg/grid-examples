# Safe browser handoff API

## Status

Implemented Grid Editor contract for a DataTracker provider. It has no
DataTracker database, UI, or browser-automation dependency. Source: DI-sokor.

## Purpose

DataTracker first authorizes a person on its own server. It then asks Grid
Editor for one browser handoff tied to exactly one existing live document and
one stable participant ID, such as `datatracker-123`. Grid Editor's
long-lived bootstrap credential remains entirely server-to-server.

This is deliberately separate from the legacy `access_token` browser URL
shape. A DataTracker integration must not use that legacy path.

## 1. Create a handoff (DataTracker server to Grid Editor)

`POST /api/browser-handoffs`

Required header:

```http
X-Grid-Access-Token: <Grid Editor bootstrap credential>
Content-Type: application/json
```

The endpoint accepts the bootstrap value only in that header. It does not
accept `access_token` in a URL and does not allow a loopback exception.

Request body:

```json
{
  "document_id": "document-abc123",
  "participant_id": "datatracker-123",
  "expires_in_seconds": 120
}
```

`document_id` must identify a Grid Editor lifecycle document and
`participant_id` must pass Grid Editor participant validation. The expiry is
optional: zero or omission selects 120 seconds. Explicit values must be from
1 through 300 seconds.

Success is `201 Created`:

```json
{
  "document_id": "document-abc123",
  "participant_id": "datatracker-123",
  "expires_at": "2026-12-13T22:17:00Z",
  "handoff_url": "https://editor.example/?doc=document-abc123&handoff=<opaque-one-time-value>&participant_id=datatracker-123"
}
```

`handoff` is an opaque, high-entropy, one-time exchange value. It is not the
bootstrap credential. Deliver `handoff_url` only after DataTracker has
authorized that person. Grid Editor persists only a SHA-256 digest of this
value, never the value itself.

Creation errors are:

- `403 bootstrap authorization denied` — missing or invalid header credential;
- `400` — malformed request, invalid document/participant, or invalid expiry;
- `404 document not found` — no lifecycle document has the requested ID.

## 2. Browser consumption

The user opens `handoff_url` normally. No DataTracker browser automation is
needed. The Grid Editor browser immediately sends:

`POST /api/local/documents/{document_id}/browser-handoff`

```json
{
  "handoff": "<opaque-one-time-value>",
  "participant_id": "datatracker-123"
}
```

No bootstrap header, query parameter, browser storage value, or browser-side
configuration is involved. On `200 OK`, the response is an existing
document-scoped `RemoteSession`:

```json
{
  "document_id": "document-abc123",
  "participant_id": "datatracker-123",
  "expires_at": "2026-12-13T22:30:00Z",
  "capabilities": {
    "sync": "<short-lived capability>",
    "awareness": "<short-lived capability>",
    "metadata": "<short-lived capability>",
    "publish": "<short-lived capability>",
    "restore": "<short-lived capability>"
  }
}
```

The browser uses those capabilities for normal live document traffic. They
are bound to that document and participant and expire after 15 minutes. After
the successful exchange, the browser removes `handoff` and `participant_id`
from its displayed/history URL. It does not put the handoff or bootstrap value
in local storage or session storage.

Any failed consumption returns `403 browser handoff denied`. This intentionally
does not distinguish replay, expiry, wrong participant, or wrong document.
A consumed handoff cannot be reused, including after Grid Editor restarts.

## Provider sequence

1. DataTracker authorizes its user for one live minutes record.
2. DataTracker maps that user to a stable `participant_id` and calls the
   create endpoint with its server-held `X-Grid-Access-Token`.
3. DataTracker redirects the authorized browser to `handoff_url`.
4. Grid Editor consumes the opaque value once, strips it from the browser URL,
   and continues with only document-scoped short-lived capabilities.

DataTracker remains responsible for authorization, redirects, and its mapping
between a meeting/minutes record and Grid Editor's `document_id`. Grid Editor
remains responsible for handoff binding, replay prevention, capability scope,
and expiry. Source: DI-sokor.

## Host-site embedding

The relay can serve a compact editor at `/embed` on its own HTTP origin. Enable
it with the repeatable `--embed-parent-origin` flag, set to the exact origin of
the host page, for example `--embed-parent-origin https://datatracker.example`.
For HTTPS host pages, expose the editor over HTTPS too. The configured editor
base URL must be reachable from both the host server and the browser. Source:
DI-bonub; DI-mukuf.

After authorizing the user, the host requests a normal browser handoff with
the additional JSON field `"view": "embed"`. Ex3.5 returns a handoff URL at
`/embed` and records the view with the one-time handoff. Redemption uses the
existing document-local browser exchange and issues `sync` and `awareness`
capabilities. Hosts can freeze and export using the server-side lifecycle
API. Datatracker can put its own authorization endpoint in the iframe `src`;
that endpoint redirects the frame to the compact editor URL. Source: DI-mukuf.

When a fresh handoff is needed, the iframe sends a `postMessage` object with
`type: "grid-editor:reauthorize"`. The host verifies both the editor origin and
the sending iframe's `contentWindow`, then reloads its own authorized iframe
endpoint. The message carries no credential or document identity. If there
are unsynced local edits at expiry, the frame preserves their visible text
for the user to copy before reopening. Source: DI-mukuf.

Embedding-enabled relays require a document capability for live draft reads,
including state and sync recovery. The relay-wide HTTP message feed and
metadata catalog are disabled in this deployment mode. Browser WebRTC and
WebSocket sessions terminate when their capabilities expire. Direct DTLS
between peer nodes continues to use the existing transport. Use a dedicated
editor instance per independent site until shared service isolation has been
designed and verified. Source: DI-bonub; DI-mukuf.
