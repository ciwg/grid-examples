#!/usr/bin/env bash
# Proves a real Neovim plugin on Framework and a headed Chrome browser on
# cdint exchange document edits only through their direct-DTLS peer nodes.
# Source: DI-pirov.
set -euo pipefail

if [ -z "${DTLS_REMOTE_SSH:-}" ]; then
  echo "DTLS_REMOTE_SSH is required (for example: cdint)" >&2
  exit 64
fi
for command in curl go jq nvim scp sha256sum ssh tailscale; do
  if ! command -v "$command" >/dev/null 2>&1; then
    echo "$command is required" >&2
    exit 64
  fi
done

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

shell_quote() { printf '%q' "$1"; }
remote_eval() { ssh "$DTLS_REMOTE_SSH" "bash -lc $(shell_quote "$1")"; }

local_runtime=$(mktemp -d /tmp/ex3.5-dtls-nvim-browser-runtime.XXXXXX)
remote_runtime=$(remote_eval 'mktemp -d /tmp/ex3.5-dtls-nvim-browser-runtime.XXXXXX')
artifact_root=${DTLS_NVM_BROWSER_ARTIFACTS:-$(mktemp -d /tmp/ex3.5-dtls-nvim-browser-proof.XXXXXX)}
mkdir -p "$artifact_root"
chmod 700 "$artifact_root"

local_relay="$local_runtime/grid-relay"
local_data="$local_runtime/data"
local_log="$local_runtime/relay.log"
local_nvim_ready="$artifact_root/framework-nvim.ready"
local_nvim_result="$artifact_root/framework-nvim.json"
local_pid=""
nvim_pid=""
remote_relay="$remote_runtime/grid-relay"
remote_bridge="$remote_runtime/grid-dtls-bridge"
remote_data="$remote_runtime/data"
remote_log="$remote_runtime/relay.log"
remote_pid_file="$remote_runtime/relay.pid"
remote_artifacts="$remote_runtime/artifacts"

document_id="two-host-neovim-browser-dtls"
nvim_name="Framework Neovim"
nvim_color="#1d6fd6"
cdint_name="cdint"
cdint_color="#d66f1d"
nvim_text=$'# Framework Neovim direct-DTLS edit\n\nThis edit originated in the actual Neovim plugin on Framework.'
browser_text=$'# cdint browser direct-DTLS edit\n\nThis edit originated in cdint\x27s visible browser.'
local_http_port=${DTLS_LOCAL_HTTP_PORT:-28825}
local_dtls_port=${DTLS_LOCAL_DTLS_PORT:-28826}
remote_http_port=${DTLS_REMOTE_HTTP_PORT:-28925}
remote_dtls_port=${DTLS_REMOTE_DTLS_PORT:-28926}
browser_timeout_seconds=${DTLS_BROWSER_TIMEOUT_SECONDS:-120}
case "$browser_timeout_seconds" in
  ''|*[!0-9]*) echo "DTLS_BROWSER_TIMEOUT_SECONDS must be a positive whole number" >&2; exit 64 ;;
esac
if [ "$browser_timeout_seconds" -le 0 ]; then
  echo "DTLS_BROWSER_TIMEOUT_SECONDS must be a positive whole number" >&2
  exit 64
fi

record_artifacts() {
  mkdir -p "$artifact_root/logs"
  if ! curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >"$artifact_root/framework-node-state.json"; then rm -f "$artifact_root/framework-node-state.json"; fi
  if ! remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state" >"$artifact_root/cdint-node-state.json"; then rm -f "$artifact_root/cdint-node-state.json"; fi
  if ! curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/sync?since=0&limit=256" >"$artifact_root/framework-sync-feed.json"; then rm -f "$artifact_root/framework-sync-feed.json"; fi
  if ! remote_eval "curl -fsS 'http://127.0.0.1:$remote_http_port/api/local/documents/$document_id/sync?since=0&limit=256'" >"$artifact_root/cdint-sync-feed.json"; then rm -f "$artifact_root/cdint-sync-feed.json"; fi
  if [ -f "$local_log" ]; then cp "$local_log" "$artifact_root/logs/framework-relay.log"; fi
  if ! scp -q "$DTLS_REMOTE_SSH:$remote_log" "$artifact_root/logs/cdint-relay.log"; then echo "could not collect cdint relay log" >&2; fi
  if remote_eval "test -d $(shell_quote "$remote_artifacts")"; then
    mkdir -p "$artifact_root/cdint-incomplete"
    if ! scp -rq "$DTLS_REMOTE_SSH:$remote_artifacts/." "$artifact_root/cdint-incomplete"; then echo "could not collect cdint browser artifacts" >&2; fi
  fi
}

cleanup() {
  local status=$?
  set +e
  record_artifacts
  if [ -n "$nvim_pid" ] && kill -0 "$nvim_pid" 2>/dev/null; then kill "$nvim_pid"; fi
  if [ -n "$local_pid" ] && kill -0 "$local_pid" 2>/dev/null; then kill -- "-$local_pid"; fi
  remote_eval "if test -f $(shell_quote "$remote_pid_file"); then relay_pid=\$(cat $(shell_quote "$remote_pid_file")); if kill -0 \"\$relay_pid\" 2>/dev/null; then kill -- \"-\$relay_pid\"; fi; fi" || echo "could not stop cdint relay" >&2
  if [ -d "$local_runtime" ]; then rm -rf "$local_runtime"; fi
  remote_eval "if test -d $(shell_quote "$remote_runtime"); then rm -rf $(shell_quote "$remote_runtime"); fi" || echo "could not remove cdint runtime" >&2
  echo "Neovim-browser artifacts retained at $artifact_root" >&2
  exit "$status"
}
trap cleanup EXIT

wait_for_local_node() {
  for _ in $(seq 1 45); do
    if curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >/dev/null; then return 0; fi
    sleep 1
  done
  echo "Framework relay did not become ready" >&2
  return 1
}
wait_for_remote_node() {
  for _ in $(seq 1 45); do
    if remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state >/dev/null"; then return 0; fi
    sleep 1
  done
  echo "cdint relay did not become ready" >&2
  return 1
}
start_local_relay() {
  local invitation=${1:-}
  local arguments=("$local_relay" --listen "127.0.0.1:$local_http_port" --dtls-listen ":$local_dtls_port" --dtls-advertise "$local_ip:$local_dtls_port" --data-root "$local_data")
  if [ -n "$invitation" ]; then arguments+=(--dtls-peer "$invitation"); fi
  setsid "${arguments[@]}" >"$local_log" 2>&1 < /dev/null &
  local_pid=$!
}
start_remote_relay() {
  local invitation=${1:-}
  local arguments="setsid $(shell_quote "$remote_relay") --listen 127.0.0.1:$remote_http_port --dtls-listen :$remote_dtls_port --dtls-advertise $(shell_quote "$remote_ip:$remote_dtls_port") --data-root $(shell_quote "$remote_data")"
  if [ -n "$invitation" ]; then arguments+=" --dtls-peer $(shell_quote "$invitation")"; fi
  remote_eval "$arguments >$(shell_quote "$remote_log") 2>&1 < /dev/null & echo \$! >$(shell_quote "$remote_pid_file")"
}
start_remote_browser() {
  local stage=$1
  local set_text=$2
  local expected_text=$3
  local stage_root="$remote_artifacts/$stage"
  local arguments="$(shell_quote "$remote_bridge") -url http://127.0.0.1:$remote_http_port -doc $(shell_quote "$document_id") -participant cdint-browser -display-name $(shell_quote "$cdint_name") -color $(shell_quote "$cdint_color") -artifacts $(shell_quote "$stage_root") -timeout-seconds $(shell_quote "$browser_timeout_seconds") -ozone-platform $(shell_quote "${DTLS_REMOTE_OZONE_PLATFORM:-wayland}") -expect-peer-name $(shell_quote "$nvim_name") -expect-peer-color $(shell_quote "$nvim_color") -require-peer-cursor -expect-text $(shell_quote "$expected_text")"
  if [ -n "$set_text" ]; then arguments+=" -set-text $(shell_quote "$set_text")"; fi
  local environment=${DTLS_REMOTE_BROWSER_ENV:-"XDG_RUNTIME_DIR=/run/user/$remote_uid WAYLAND_DISPLAY=wayland-0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$remote_uid/bus"}
  local browser_command="env $environment $arguments >$(shell_quote "$stage_root/stdout.json") 2>$(shell_quote "$stage_root/stderr.log"); status=\$?; printf '%s\\n' \"\$status\" >$(shell_quote "$stage_root/status")"
  remote_eval "mkdir -p $(shell_quote "$stage_root"); setsid bash -lc $(shell_quote "$browser_command") </dev/null >/dev/null 2>&1 & echo \$! >$(shell_quote "$stage_root/pid")"
}
wait_for_remote_browser() {
  local stage=$1
  local status_file="$remote_artifacts/$stage/status"
  local wait_seconds=$((browser_timeout_seconds + 15))
  for _ in $(seq 1 "$wait_seconds"); do
    local status
    status=$(remote_eval "if test -f $(shell_quote "$status_file"); then cat $(shell_quote "$status_file"); else echo running; fi")
    if [ "$status" = "0" ]; then return 0; fi
    if [ "$status" != "running" ]; then
      echo "cdint browser proof failed in $stage" >&2
      remote_eval "cat $(shell_quote "$remote_artifacts/$stage/stderr.log")" >&2
      return 1
    fi
    sleep 1
  done
  echo "cdint browser proof timed out in $stage" >&2
  return 1
}
collect_remote_browser_artifacts() {
  local stage=$1
  local destination="$artifact_root/$stage"
  mkdir -p "$destination"
  scp -rq "$DTLS_REMOTE_SSH:$remote_artifacts/$stage/." "$destination"
}
wait_for_nvim_ready() {
  for _ in $(seq 1 80); do
    if [ -f "$local_nvim_ready" ]; then return 0; fi
    if [ -n "$nvim_pid" ] && ! kill -0 "$nvim_pid" 2>/dev/null; then
      echo "Framework Neovim exited before becoming ready" >&2
      return 1
    fi
    sleep 1
  done
  echo "Framework Neovim did not become ready" >&2
  return 1
}
start_nvim() {
  # Intent: Run the actual Neovim plugin (not the sidecar in isolation) against
  # Framework's node so the proof exercises buffer updates and peer rendering.
  # Source: DI-pirov.
  GRID_EDITOR_RELAY_URL="http://127.0.0.1:$local_http_port" \
  GRID_EDITOR_DISPLAY_NAME="$nvim_name" \
  GRID_EDITOR_COLOR="$nvim_color" \
  GRID_DTLS_NVM_DOCUMENT_ID="$document_id" \
  GRID_DTLS_NVM_INITIAL_TEXT="$nvim_text" \
  GRID_DTLS_NVM_EXPECT_TEXT="$browser_text" \
  GRID_DTLS_NVM_READY_PATH="$local_nvim_ready" \
  GRID_DTLS_NVM_RESULT_PATH="$local_nvim_result" \
  nvim --headless -n -u NONE --cmd "set runtimepath+=$repo_root/nvim" --cmd "lua dofile('$repo_root/scripts/nvim-dtls-proof.lua')" >"$artifact_root/framework-nvim.log" 2>&1 < /dev/null &
  nvim_pid=$!
}
assert_equal() {
  local description=$1
  local actual=$2
  local expected=$3
  if [ "$actual" != "$expected" ]; then echo "$description mismatch: got $actual, want $expected" >&2; return 1; fi
}

remote_uid=$(remote_eval 'id -u')
remote_ip=$(remote_eval 'tailscale ip -4')
local_ip=$(tailscale ip -4)
if [ -z "$remote_ip" ] || [ -z "$local_ip" ]; then echo "both hosts need a Tailscale IPv4 address" >&2; exit 1; fi

go build -o "$local_relay" ./cmd/grid-relay
go build -o "$local_runtime/grid-dtls-bridge" ./cmd/grid-dtls-bridge
scp -q "$local_runtime/grid-dtls-bridge" "$local_relay" "$DTLS_REMOTE_SSH:$remote_runtime/"

start_remote_relay
wait_for_remote_node
remote_invitation=$(remote_eval "sed -n 's/.*dtls invitation=//p' $(shell_quote "$remote_log") | head -1")
if [ -z "$remote_invitation" ]; then echo "cdint relay did not publish a DTLS invitation" >&2; exit 1; fi
start_local_relay "$remote_invitation"
wait_for_local_node
local_invitation=$(sed -n 's/.*dtls invitation=//p' "$local_log" | head -1)
if [ -z "$local_invitation" ]; then echo "Framework relay did not publish a DTLS invitation" >&2; exit 1; fi
remote_existing_pid=$(remote_eval "cat $(shell_quote "$remote_pid_file")")
remote_eval "kill -- -$remote_existing_pid"
sleep 1
start_remote_relay "$local_invitation"
wait_for_remote_node

start_remote_browser "nvim-to-browser" "" "$nvim_text"
start_nvim
wait_for_nvim_ready
wait_for_remote_browser "nvim-to-browser"
collect_remote_browser_artifacts "nvim-to-browser"
start_remote_browser "browser-to-nvim" "$browser_text" "$browser_text"
wait_for_remote_browser "browser-to-nvim"
collect_remote_browser_artifacts "browser-to-nvim"
wait "$nvim_pid"
nvim_pid=""

curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >"$artifact_root/framework-node-state.json"
remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state" >"$artifact_root/cdint-node-state.json"

assert_equal "Neovim final buffer" "$(jq -er '.content' "$local_nvim_result")" "$browser_text"
if ! jq -e --arg name "$cdint_name" --arg color "$cdint_color" '.session_ready == true and .relay_connected == true and any(.peers[]; .name == $name and (.color | ascii_downcase) == ($color | ascii_downcase))' "$local_nvim_result" >/dev/null; then
  echo "Neovim proof did not record cdint peer identity and color" >&2
  exit 1
fi
assert_equal "Neovim-to-browser rendered text hash" \
  "$(jq -er '.editor_text_sha256' "$artifact_root/nvim-to-browser/browser.json")" \
  "$(printf '%s' "$nvim_text" | sha256sum | awk '{print $1}')"
assert_equal "Browser-to-Neovim rendered text hash" \
  "$(jq -er '.editor_text_sha256' "$artifact_root/browser-to-nvim/browser.json")" \
  "$(printf '%s' "$browser_text" | sha256sum | awk '{print $1}')"
assert_equal "Framework/cdint persisted text snapshot" \
  "$(jq -er '.text_base64' "$artifact_root/framework-node-state.json")" \
  "$(jq -er '.text_base64' "$artifact_root/cdint-node-state.json")"
assert_equal "Framework/cdint persisted Automerge replica" \
  "$(jq -er '.replica_base64' "$artifact_root/framework-node-state.json")" \
  "$(jq -er '.replica_base64' "$artifact_root/cdint-node-state.json")"

echo "two-host Neovim-browser bidirectional direct DTLS proof passed"
echo "artifacts: $artifact_root"
