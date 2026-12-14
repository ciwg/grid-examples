# DR-rubaj — Ex3.5 DTLS acceptance-proof gap

- **DR-ID:** DR-rubaj
- **Date:** 2026-11-18 19:16:14
- **Asked by:** jj@thesalleys.com (JJ)
- **State:** open
- **Question:** What automated acceptance tests must pass before
  `ex3.5-grid-editor-dtls` can be represented as working or considered for
  merge?
- **Why this blocks progress:** The feature branch was incorrectly represented
  as merge-ready after lower-level DTLS and local-process checks. It lacks the
  required automated proofs for browser-to-browser direct-node collaboration,
  Neovim-to-browser direct-node collaboration, restart/loss recovery, and a
  real multi-host/private-network execution boundary.
- **Affects:** `ex3.5-grid-editor-dtls/`, its transport, service integration,
  browser/Neovim harnesses, documentation, CI evidence, and merge readiness.
- **Unblocks:** TODO ditaz.2, TODO ditaz.3, and any future merge request for
  the Ex3.5 branch.
- **Waiting on:** jj@thesalleys.com (JJ)
- **Decision:** Pending.
- **Linked DI:** DI-pirov; DI-halij
- **Related commits:** 14ee434; 3fc4ac6; 903955a
- **Last updated:** 2026-11-18 19:16:14

## Required acceptance evidence

1. Two independent browser harnesses attached to separate local nodes converge
   after their nodes replicate only through direct DTLS.
2. A Neovim sidecar attached to one node and a browser attached to another
   node converge through direct DTLS.
3. Restart and injected delivery-loss tests prove persisted signed envelopes
   are retried and deduplicated through the full node path.
4. A reproducible two-host/private-network test proves the documented UDP
   reachability deployment path.

Until all four are automated and passing, the branch must be described as
**incomplete** and must not be merged.

## Events

### 2026-11-18 — Real-editor local-node evidence added; DR remains open

- `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS` now drives real
  headless Chrome CodeMirror surfaces on two separate local app roots in both
  directions, while the inter-node path is direct DTLS/UDP.
- `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS` now drives real
  Chrome CodeMirror and the real Neovim sidecar in both directions over the
  same direct-node path.
- `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` now injects a
  dropped UDP datagram, starts the receiver after the first persisted browser
  edit, restarts it, and verifies the later persisted edit converges.
- `errcheck ./...` and `go test ./...` pass after these tests were added.
- This is not closure evidence: the browser's local embodiment carriage is
  still WebSocket rather than raw browser DTLS, and no actual second
  host/private-network execution has been available to run the two-host
  harness. The state remains `open` and merge remains blocked.

### 2026-11-19 — WebRTC browser embodiment and deterministic Chrome harness

- The browser's default document and awareness carriage is now WebRTC
  DataChannels, which are DTLS-backed; the prior local WebSocket wording is
  no longer current.
- `TestHeadlessBrowserEditorsConvergeThroughDirectDTLS`,
  `TestHeadlessBrowserAndNeovimConvergeThroughDirectDTLS`, and
  `TestHeadlessBrowserDirectDTLSRetriesAfterReceiverRestart` now drive real
  CodeMirror through Chrome DevTools. They wait for live WebRTC DataChannels,
  not Chrome virtual time, then prove the two separate local node roots use
  raw DTLS/UDP for their sole inter-node path.
- The browser-to-browser, browser-to-Neovim, and packet-loss/restart local
  acceptance proofs pass. The two-host/private-network harness is still
  present but unrun because no second reachable host has been supplied.
- The DR remains `open`; this event does not authorize merge.

### 2026-12-12 — Isolated two-node Docker deployment proof added

- `scripts/test-two-host-dtls.sh docker` builds a temporary relay image,
  starts nodes in separate Docker network namespaces with separate data roots,
  and proves node B's locally accepted envelope appears at node A. The
  internal Docker network has no HTTP relay-peer configuration; direct
  DTLS/UDP is the only inter-node route.
- The command passed on 2026-12-12 with output `two-node Docker-network direct
  DTLS proof passed`.
- This is reproducible automated private-network simulation evidence. It is
  not evidence of a physical second host, public Internet NAT traversal, or a
  Tailscale deployment. The SSH mode remains available for that proof, so the
  DR stays `open` and does not authorize merge.

### 2026-12-12 — Real Tailscale two-host proof passed

- With `DTLS_REMOTE_SSH=cdint` and
  `DTLS_REMOTE_ROOT=/home/jj/lab/cswg/grid-examples/ex3.5-grid-editor-dtls`,
  `scripts/test-two-host-dtls.sh ssh` passed with output `two-host direct
  DTLS ssh proof passed`.
- The proof ran separate local and remote relay processes on distinct
  Tailscale addresses. It posted a document envelope to the local node and
  verified that the remote node persisted it after direct DTLS/UDP delivery.
- All four acceptance categories now have automated passing evidence. This
  records implementation evidence only; merge remains an explicit user
  decision.
