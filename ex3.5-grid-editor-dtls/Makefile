# Intent: Expose Ex3's loopback, remote-capability, container, and embodiment workflows without wrapping its destructive reset script. Source: DI-jigap
.DEFAULT_GOAL := help

.PHONY: help relay remote-relay docker-up docker-down dtls-docker-proof dtls-two-host-browser-proof dtls-two-host-neovim-browser-proof dtls-two-host-recovery-proof dtls-two-host-acceptance-proof web-build sidecar-build charm tui tui-vhs glow-readme charm-topology check

help:
	@printf '%s\n' 'Ex3.5 DTLS Grid Editor:' '  relay                                 Start the loopback relay on port 7025.' '  remote-relay                          Start the documented remote-access demo relay.' '  docker-up                             Start the two-relay Docker setup in the background.' '  docker-down                           Stop the Docker setup.' '  dtls-docker-proof                     Run the isolated two-node direct-DTLS acceptance proof.' '  dtls-two-host-browser-proof           Run headed-browser direct-DTLS proof against DTLS_REMOTE_SSH.' '  dtls-two-host-neovim-browser-proof    Run Neovim-to-headed-browser proof against DTLS_REMOTE_SSH.' '  dtls-two-host-recovery-proof           Run loss, restart, retry, dedupe, and browser-refresh proof.' '  dtls-two-host-acceptance-proof        Run all three physical-host acceptance proofs.' '  web-build                             Rebuild the browser bundle.' '  sidecar-build                         Build the Neovim sidecar.' '  charm                                 Start the Bubble Tea relay inspector.' '  tui                                   Start the Charm collaboration workspace.' '  tui-vhs                               Record the isolated Grid TUI VHS demonstration.' '  glow-readme                           Open the Ex3 README in Glow.' '  charm-topology                        Launch the Gum topology chooser.' '  check                                 Run Go, browser, and sidecar checks.'

relay:
	go run ./cmd/grid-relay --listen 127.0.0.1:7025 --data-root .grid-editor/alice

remote-relay:
	go run ./cmd/grid-relay --listen 0.0.0.0:7025 --remote-access-token ex3-demo-access

docker-up:
	docker compose up -d --build

docker-down:
	docker compose down

# Intent: Make the isolated two-node direct-DTLS deployment proof part of the
# normal developer interface without presenting Docker namespaces as physical
# multi-host evidence. Source: DI-pirov.
dtls-docker-proof:
	./scripts/test-two-host-dtls.sh docker

# Intent: Make the physical two-host, visible-browser proof an explicit
# developer command. It retains PNG/JSON evidence in a temporary artifact
# directory and never treats the Docker simulation as its substitute. Source: DI-pirov.
dtls-two-host-browser-proof:
	./scripts/test-two-host-dtls-browser.sh

# Intent: Expose the two remaining physical-host DTLS acceptance proofs as
# explicit developer commands with retained evidence artifacts. Source: DI-pirov.
dtls-two-host-neovim-browser-proof:
	./scripts/test-two-host-dtls-neovim-browser.sh

dtls-two-host-recovery-proof:
	./scripts/test-two-host-dtls-recovery.sh

# Intent: Provide one reproducible entry point for every real two-host
# acceptance proof while preserving each focused proof for diagnosis. Source: DI-pirov.
dtls-two-host-acceptance-proof:
	./scripts/test-two-host-dtls-browser.sh
	./scripts/test-two-host-dtls-neovim-browser.sh
	./scripts/test-two-host-dtls-recovery.sh

web-build:
	cd web && npm run build

sidecar-build:
	cd cmd/grid-nvim-sidecar && npm run build

charm:
	go run ./cmd/grid-charm --relay http://127.0.0.1:7025 --doc demo

tui:
	go run ./cmd/grid-tui --relay http://127.0.0.1:7025 --doc demo

# Intent: Expose the verified Charm documentation and terminal-recording paths
# without changing Ex3's relay or collaboration protocols. Source: DI-mutoh.
tui-vhs:
	./scripts/record-grid-tui-vhs.sh

glow-readme:
	glow README.md

charm-topology:
	./scripts/charm-topology.sh

check:
	go vet ./...
	go test ./...
	errcheck ./...
	cd web && npm test && npm run build
	cd cmd/grid-nvim-sidecar && npm run build
