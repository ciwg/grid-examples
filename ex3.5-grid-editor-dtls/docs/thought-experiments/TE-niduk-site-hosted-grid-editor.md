# Embed the Ex3.5 editor in host sites

TE ID: TE-niduk
## Status

decided

## Decision under test

How should a host site show a compact, single-document Ex3.5 editor inside its
own page while preserving document access, live peer collaboration, and the
site's review workflow? Datatracker is the first required host. A minimal second
host will exercise the same contract with its own document mapping.

This continues TODO gofup and TODO sokor. DI-gofup places the generic document
lifecycle in Ex3.5, DI-sokor owns the one-time browser handoff, and DI-vogun owns
Datatracker's checks for the target minutes. The temporary handoff identifies
Datatracker as the product workflow and calls for real browser evidence.

## Assumptions and trust model

- Alice is authorized for one fictional minutes record. Bob collaborates on
  that record. Carol has a role for a different group. An unrelated site may
  attempt to frame a page. The host controls the parent page and determines
  the user's rights for the target document.
- Use the existing Ex3.5 codebase. The editor instance owns Automerge, browser
  transport, and direct peer delivery. The host owns login, review controls,
  and public material decisions. The first experiment does not establish a
  shared multi-tenant service across unrelated hosts.
- A host server holds the bootstrap credential. Browser admission uses a
  one-time handoff to a document and participant. The UI and document
  authorization are separate controls. The browser's frame policy determines
  which sites can display the view.
- Source review found that some live browser reads return draft state or sync
  evidence without a document-level access check. This is an existing exposure
  boundary in the browser-facing service. The earlier Datatracker proof tested
  the authorized handoff and editing path, with a Django test client for
  Datatracker and two real editor browsers. It did not establish protection for
  an embedded private-draft deployment.

## Alternatives

### A. Editor-origin compact iframe

Add a compact entry point in Ex3.5, provisionally `/embed`, backed by the same
browser editor logic as the standalone view. Allow explicitly configured parent
origins through the frame response policy. Have the editor issue the compact
handoff URL for a host-authorized launch. Enforce an authenticated document
session for protected browser reads and mutations, including initial state and
recovery. Datatracker renders the parent page and reaches the existing lifecycle
API for import, freeze and export.

This gives another host an integration based on its own page, a handoff, and
the same editor URL contract. Ex3.5 must define a safe session scope, how it
redoes the handoff on reload or expiry, and which routes exist on the private
browser surface.

### B. Host-origin iframe through an authenticated gateway

Serve the compact surface through an authenticated path on each host's origin.
Have the gateway enforce the user's rights on every browser-facing editor call
and keep its upstream relay reachable only through the intended boundary.

The host can use its own authenticated web session throughout. Every host must
handle routing, root-relative assets and URLs, recovery requests, and the
signals for browser transports. The gateway must protect every content-bearing
path and handle browser navigation and editor capabilities consistently.

### C. Native JavaScript editor component

Extract a reusable browser component with an explicit mount, document session
and teardown API. Each host imports the component and renders it in the same
document as its own UI.

This gives the host more styling and control integration. The existing entry
point assumes it owns the page, browser URL and toolbar. Extraction adds a
runtime and packaging contract and still needs authenticated document access.

## Scenario analysis

| Scenario | A. Editor-origin iframe | B. Host-origin gateway | C. Native component |
| --- | --- | --- | --- |
| Alice starts editing from Datatracker. Bob joins. | Datatracker authorizes each user, and the compact surface runs on the editor origin. The host keeps meeting and review controls on the surrounding page. | The host initializes the iframe and routes document calls through its authenticated gateway. | The host creates the editor instance and supplies the document session. The host application coordinates loading and teardown. |
| Carol cannot access the minutes, or an unrelated site tries to frame the editor. | Datatracker denies handoff issuance. An explicit frame policy limits parent origins. Ex3.5 still checks the document session on content reads and mutations. | Every exposed gateway path checks the document. The upstream listener must remain reachable only through the intended boundary or enforce equivalent admission. | The host can omit the component, but its upstream services must still enforce the rights. Host scripts and editor share a page context. |
| The frame reloads, the handoff is expired or already used, or the editor session expires. | The parent can request a fresh Datatracker handoff through a new authorized frame load. The editor needs a clear expired-state signal and cannot default to a demo document. | The host session provides a recovery path while valid. Gateway and upstream session refresh must agree during reconnect. | The component must report expiration and accept a new host-supplied session without keeping the old document instance alive. |
| One Datatracker instance and one editor node upgrade before their peers. | A requested compact launch needs an explicit supported response. A standalone fallback, if offered, must be deliberate. Handoff issue and redeem route to the same lifecycle authority. | The gateway and editor may evolve independently, with a larger surface for path and proxy compatibility. | The host must deploy a compatible bundle and transport contract, and handle cached versions. |
| Edits traverse two relays, and a reviewed snapshot has already been frozen. | Browser traffic remains the editor-origin transport. The host can freeze and export with the existing server-side lifecycle API. Test both actual peer edits and stable export bytes. | The same peer path can be used, but the gateway must pass the browser transport and recovery calls correctly. | The same protocol can be reused through a component adapter. Each host integration must preserve subscriptions and document scoping. |
| A second independent site adopts the editor, and the number of sites grows. | Reuse the compact frame page and host-side integration. Additional host origins need explicit configuration. Independent deployments avoid shared tenancy assumptions. | Each host runs a gateway and validates its own routing configuration. More deployments increase the surface that needs maintenance. | Each host adds a dependency and upgrade process. It gains flexibility at the cost of a larger supported integration interface. |

## Conclusions

Recommend A for the first Datatracker and second-host proof. B survives for a
deployment that needs to keep editor HTTP on the host origin and can commit to
maintaining the gateway's authorization and routing. Defer C until a host needs
page-level composition that a compact frame cannot support. The browser
framing rule can use the HTTP CSP
[`frame-ancestors` directive](https://developer.mozilla.org/en-US/docs/Web/HTTP/Reference/Headers/Content-Security-Policy/frame-ancestors).
Frame permission leaves draft-read authorization to the authenticated browser
contract.

## Implications and future work

- Set the launch route and handoff response, parent-origin configuration,
  browser session scope and renewal, and whether draft access protection
  belongs to Ex3.5 or to a private authenticated gateway. Decide whether
  embedded sessions have edit/presence only or also receive editor-native
  metadata, exchange, and restore privileges. The standalone contract still
  applies to its callers.
- Test actual Datatracker HTML with a fresh owning-group browser, an
  unrelated-group browser, and a missing or expired editor session. Confirm
  the unrelated caller cannot obtain the draft or handoff, the approved site's
  frame renders, and the credential used by the host server never enters
  browser-facing markup or evidence.
- Type in the compact frame, verify edits and presence across two nodes over
  the existing direct DTLS path, then export a reviewed snapshot through
  Datatracker after further live edits and compare exact Markdown bytes.
  Record whether the test used one physical host or separate hosts.
- Give the minimal second host the same embedding contract and independent
  application mapping. Keep deployment isolation, published-minutes revision
  creation, and all-node lifecycle replication as separately scoped work.
- File the decision and approve code, test and runtime paths before
  implementation. No new PromiseGrid message type is involved.

## Decision status

Option A is locked by [DI-bonub](../../TODO/TODO-gofup-scriptable-collaborative-document-lifecycle.md#di-bonub). [DI-mukuf](../../TODO/TODO-gofup-scriptable-collaborative-document-lifecycle.md#di-mukuf) locks the compact `/embed` view, configured host origins, document-scoped draft and presence permissions, and fresh host handoffs on reload or expiry.
