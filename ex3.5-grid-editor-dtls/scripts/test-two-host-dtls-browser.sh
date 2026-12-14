#!/usr/bin/env bash
# Proves visible CodeMirror convergence across two normal Chrome windows whose
# nodes use direct DTLS/UDP as their only inter-node path. Source: DI-pirov.
set -euo pipefail

if [ -z "${DTLS_REMOTE_SSH:-}" ]; then
  echo "DTLS_REMOTE_SSH is required (for example: cdint)" >&2
  exit 64
fi

for command in curl go jq scp ssh tailscale; do
  if ! command -v "$command" >/dev/null 2>&1; then
    echo "$command is required" >&2
    exit 64
  fi
done

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"

shell_quote() {
  printf '%q' "$1"
}

remote_eval() {
  local remote_command=$1
  ssh "$DTLS_REMOTE_SSH" "bash -lc $(shell_quote "$remote_command")"
}

local_runtime=$(mktemp -d /tmp/ex3.5-dtls-browser-runtime.XXXXXX)
remote_runtime=$(remote_eval 'mktemp -d /tmp/ex3.5-dtls-browser-runtime.XXXXXX')
artifact_root=${DTLS_BROWSER_ARTIFACTS:-$(mktemp -d /tmp/ex3.5-dtls-browser-proof.XXXXXX)}
mkdir -p "$artifact_root"
chmod 700 "$artifact_root"

local_relay="$local_runtime/grid-relay"
local_bridge="$local_runtime/grid-dtls-bridge"
local_data="$local_runtime/data"
local_log="$local_runtime/relay.log"
local_pid=""
remote_relay="$remote_runtime/grid-relay"
remote_bridge="$remote_runtime/grid-dtls-bridge"
remote_data="$remote_runtime/data"
remote_log="$remote_runtime/relay.log"
remote_pid_file="$remote_runtime/relay.pid"
remote_artifacts="$remote_runtime/artifacts"

framework_name="Framework"
framework_color="#1d6fd6"
framework_participant="framework-browser"
cdint_name="cdint"
cdint_color="#d66f1d"
cdint_participant="cdint-browser"
document_id="two-host-visible-dtls"
framework_text=$'# Framework direct-DTLS edit\n\nThis visible CodeMirror edit originated on Framework.'
cdint_text=$'# cdint direct-DTLS edit\n\nThis visible CodeMirror edit originated on cdint.'
# Keep the proof independent of a developer's regular 7025/7026 relay or an
# earlier demo. Callers may override any value for a restricted host firewall.
local_http_port=${DTLS_LOCAL_HTTP_PORT:-28625}
local_dtls_port=${DTLS_LOCAL_DTLS_PORT:-28626}
remote_http_port=${DTLS_REMOTE_HTTP_PORT:-28725}
remote_dtls_port=${DTLS_REMOTE_DTLS_PORT:-28726}
browser_timeout_seconds=${DTLS_BROWSER_TIMEOUT_SECONDS:-120}
case "$browser_timeout_seconds" in
  ''|*[!0-9]*)
    echo "DTLS_BROWSER_TIMEOUT_SECONDS must be a positive whole number" >&2
    exit 64
    ;;
esac
if [ "$browser_timeout_seconds" -le 0 ]; then
  echo "DTLS_BROWSER_TIMEOUT_SECONDS must be a positive whole number" >&2
  exit 64
fi

record_cleanup_artifacts() {
  mkdir -p "$artifact_root/logs"
  if ! curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >"$artifact_root/framework-node-state.json"; then
    rm -f "$artifact_root/framework-node-state.json"
  fi
  if ! remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state" >"$artifact_root/cdint-node-state.json"; then
    rm -f "$artifact_root/cdint-node-state.json"
  fi
  if ! curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/sync?since=0&limit=256" >"$artifact_root/framework-sync-feed.json"; then
    rm -f "$artifact_root/framework-sync-feed.json"
  fi
  if ! remote_eval "curl -fsS 'http://127.0.0.1:$remote_http_port/api/local/documents/$document_id/sync?since=0&limit=256'" >"$artifact_root/cdint-sync-feed.json"; then
    rm -f "$artifact_root/cdint-sync-feed.json"
  fi
  if [ -f "$local_log" ]; then
    cp "$local_log" "$artifact_root/logs/framework-relay.log"
  fi
  if ! scp -q "$DTLS_REMOTE_SSH:$remote_log" "$artifact_root/logs/cdint-relay.log"; then
    echo "could not collect cdint relay log" >&2
  fi
  # Preserve remote browser screenshots and DOM snapshots even when Framework
  # fails first; cross-host proof failures need evidence from both windows.
  if remote_eval "test -d $(shell_quote "$remote_artifacts")"; then
    mkdir -p "$artifact_root/cdint-incomplete"
    if ! scp -rq "$DTLS_REMOTE_SSH:$remote_artifacts/." "$artifact_root/cdint-incomplete"; then
      echo "could not collect incomplete cdint browser artifacts" >&2
    fi
  fi
  if [ -d "$local_data/dtls/peers" ]; then
    mkdir -p "$artifact_root/framework-delivery-ledger"
    local_ledger_files=("$local_data/dtls/peers/"*.json)
    if [ -e "${local_ledger_files[0]}" ]; then
      cp "${local_ledger_files[@]}" "$artifact_root/framework-delivery-ledger/"
    fi
  fi
  if remote_eval "test -d $(shell_quote "$remote_data/dtls/peers")"; then
    mkdir -p "$artifact_root/cdint-delivery-ledger"
    if ! scp -q "$DTLS_REMOTE_SSH:$remote_data/dtls/peers/*.json" "$artifact_root/cdint-delivery-ledger/"; then
      echo "could not collect cdint delivery ledger" >&2
    fi
  fi
}

cleanup() {
  local status=$?
  set +e
  record_cleanup_artifacts
  if [ -n "$local_pid" ] && kill -0 "$local_pid" 2>/dev/null; then
    kill -- "-$local_pid"
  fi
  if ! remote_eval "if test -f $(shell_quote "$remote_pid_file"); then relay_pid=\$(cat $(shell_quote "$remote_pid_file")); if kill -0 \"\$relay_pid\" 2>/dev/null; then kill -- \"-\$relay_pid\"; fi; fi"; then
    echo "could not stop cdint relay process" >&2
  fi
  if [ -d "$local_runtime" ]; then
    rm -rf "$local_runtime"
  fi
  if ! remote_eval "if test -d $(shell_quote "$remote_runtime"); then rm -rf $(shell_quote "$remote_runtime"); fi"; then
    echo "could not remove cdint runtime directory" >&2
  fi
  echo "visible-browser artifacts retained at $artifact_root" >&2
  exit "$status"
}
trap cleanup EXIT

wait_for_local_node() {
  for _ in $(seq 1 45); do
    if curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >/dev/null; then
      return 0
    fi
    sleep 1
  done
  echo "Framework relay did not become ready; see $local_log" >&2
  return 1
}

wait_for_remote_node() {
  for _ in $(seq 1 45); do
    if remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state >/dev/null"; then
      return 0
    fi
    sleep 1
  done
  echo "cdint relay did not become ready" >&2
  return 1
}

start_local_relay() {
  local peer_invitation=${1:-}
  local arguments=("$local_relay" --listen "127.0.0.1:$local_http_port" --dtls-listen ":$local_dtls_port" --dtls-advertise "$local_ip:$local_dtls_port" --data-root "$local_data")
  if [ -n "$peer_invitation" ]; then
    arguments+=(--dtls-peer "$peer_invitation")
  fi
  setsid "${arguments[@]}" >"$local_log" 2>&1 < /dev/null &
  local_pid=$!
}

start_remote_relay() {
  local peer_invitation=${1:-}
  local arguments="setsid $(shell_quote "$remote_relay") --listen 127.0.0.1:$remote_http_port --dtls-listen :$remote_dtls_port --dtls-advertise $(shell_quote "$remote_ip:$remote_dtls_port") --data-root $(shell_quote "$remote_data")"
  if [ -n "$peer_invitation" ]; then
    arguments+=" --dtls-peer $(shell_quote "$peer_invitation")"
  fi
  remote_eval "$arguments >$(shell_quote "$remote_log") 2>&1 < /dev/null & echo \$! >$(shell_quote "$remote_pid_file")"
}

wait_for_remote_browser() {
  local stage=$1
  local status_file="$remote_artifacts/$stage/status"
  # Intent: Wait for the configured browser proof deadline plus a small
  # artifact-write allowance. A fixed shorter shell deadline can terminate a
  # healthy headed peer just before its DTLS-delivered edit arrives. Source: DI-pirov.
  local wait_seconds=$((browser_timeout_seconds + 15))
  for _ in $(seq 1 "$wait_seconds"); do
    remote_status=$(remote_eval "if test -f $(shell_quote "$status_file"); then cat $(shell_quote "$status_file"); else echo running; fi")
    if [ "$remote_status" = "0" ]; then
      return 0
    fi
    if [ "$remote_status" != "running" ]; then
      echo "cdint visible browser proof failed in $stage; see retained artifacts" >&2
      remote_eval "cat $(shell_quote "$remote_artifacts/$stage/stderr.log")" >&2
      return 1
    fi
    sleep 1
  done
  echo "cdint visible browser proof timed out in $stage" >&2
  return 1
}

start_remote_browser() {
  local stage=$1
  local set_text=$2
  local expect_text=$3
  local remote_stage="$remote_artifacts/$stage"
  remote_browser_platform=${DTLS_REMOTE_OZONE_PLATFORM:-wayland}
  local arguments="$(shell_quote "$remote_bridge") -url http://127.0.0.1:$remote_http_port -doc $(shell_quote "$document_id") -participant $(shell_quote "$cdint_participant") -display-name $(shell_quote "$cdint_name") -color $(shell_quote "$cdint_color") -artifacts $(shell_quote "$remote_stage") -ready-file $(shell_quote "$remote_stage/ready") -timeout-seconds $(shell_quote "$browser_timeout_seconds") -ozone-platform $(shell_quote "$remote_browser_platform") -expect-peer-name $(shell_quote "$framework_name") -expect-peer-color $(shell_quote "$framework_color") -require-peer-cursor -require-converged"
  if [ -n "$set_text" ]; then
    arguments+=" -set-text $(shell_quote "$set_text")"
  fi
  if [ -n "$expect_text" ]; then
    arguments+=" -expect-text $(shell_quote "$expect_text")"
  fi
  # DTLS_REMOTE_BROWSER_ENV may set DISPLAY/XAUTHORITY or Wayland variables
  # for cdint's normal desktop session. Its default matches a standard local
  # Wayland login for the SSH account.
  remote_browser_environment=${DTLS_REMOTE_BROWSER_ENV:-"XDG_RUNTIME_DIR=/run/user/$remote_uid WAYLAND_DISPLAY=wayland-0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$remote_uid/bus"}
  local browser_command="env $remote_browser_environment $arguments >$(shell_quote "$remote_stage/stdout.json") 2>$(shell_quote "$remote_stage/stderr.log"); bridge_status=\$?; printf '%s\\n' \"\$bridge_status\" >$(shell_quote "$remote_stage/status")"
  # Intent: Detach the headed cdint Chrome process from SSH completely. An
  # inherited SSH session keeps this function blocked until the receiver exits,
  # serializing the two browser starts and invalidating a direct-DTLS timing
  # proof. Source: DI-pirov.
  remote_eval "mkdir -p $(shell_quote "$remote_stage"); printf '%s\\n' $(shell_quote "env $remote_browser_environment $arguments") >$(shell_quote "$remote_stage/command"); setsid bash -lc $(shell_quote "$browser_command") </dev/null >/dev/null 2>&1 & echo \$! >$(shell_quote "$remote_stage/pid")"
}

run_local_browser() {
  local stage=$1
  local set_text=$2
  local expect_text=$3
  local local_stage="$artifact_root/$stage"
  local arguments=("$local_bridge" -url "http://127.0.0.1:$local_http_port" -doc "$document_id" -participant "$framework_participant" -display-name "$framework_name" -color "$framework_color" -artifacts "$local_stage" -ready-file "$local_stage/ready" -timeout-seconds "$browser_timeout_seconds" -expect-peer-name "$cdint_name" -expect-peer-color "$cdint_color" -require-peer-cursor -require-converged)
  if [ -n "$set_text" ]; then
    arguments+=(-set-text "$set_text")
  fi
  if [ -n "$expect_text" ]; then
    arguments+=(-expect-text "$expect_text")
  fi
  mkdir -p "$local_stage"
  if [ -n "${DTLS_LOCAL_BROWSER_ENV:-}" ]; then
    env $DTLS_LOCAL_BROWSER_ENV "${arguments[@]}" >"$local_stage/stdout.json" 2>"$local_stage/stderr.log"
  else
    "${arguments[@]}" >"$local_stage/stdout.json" 2>"$local_stage/stderr.log"
  fi
}

collect_remote_browser_artifacts() {
  local stage=$1
  local destination="$artifact_root/$stage"
  mkdir -p "$destination"
  scp -rq "$DTLS_REMOTE_SSH:$remote_artifacts/$stage/." "$destination"
}

wait_for_remote_browser_ready() {
  local stage=$1
  local ready_file="$remote_artifacts/$stage/ready"
  for _ in $(seq 1 100); do
    if remote_eval "test -f $(shell_quote "$ready_file")"; then
      return 0
    fi
    if remote_eval "test -f $(shell_quote "$remote_artifacts/$stage/status")"; then
      echo "cdint browser did not become ready in $stage" >&2
      remote_eval "cat $(shell_quote "$remote_artifacts/$stage/stderr.log")" >&2
      return 1
    fi
    sleep 1
  done
  echo "cdint browser did not publish its ready marker in $stage" >&2
  return 1
}

wait_for_local_browser_ready() {
  local stage=$1
  local ready_file="$artifact_root/$stage/ready"
  for _ in $(seq 1 100); do
    if [ -f "$ready_file" ]; then
      return 0
    fi
    sleep 1
  done
  echo "Framework browser did not publish its ready marker in $stage" >&2
  return 1
}

snapshot_value() {
  local path=$1
  local field=$2
  jq -er "$field" "$path"
}

assert_equal() {
  local description=$1
  local actual=$2
  local expected=$3
  if [ "$actual" != "$expected" ]; then
    echo "$description mismatch: got $actual, want $expected" >&2
    return 1
  fi
}

remote_uid=$(remote_eval 'id -u')
remote_ip=$(remote_eval 'tailscale ip -4')
local_ip=$(tailscale ip -4)
if [ -z "$remote_ip" ] || [ -z "$local_ip" ]; then
  echo "both hosts need a Tailscale IPv4 address" >&2
  exit 1
fi

go build -o "$local_relay" ./cmd/grid-relay
go build -o "$local_bridge" ./cmd/grid-dtls-bridge
scp -q "$local_relay" "$local_bridge" "$DTLS_REMOTE_SSH:$remote_runtime/"

start_remote_relay
wait_for_remote_node
remote_invitation=$(remote_eval "sed -n 's/.*dtls invitation=//p' $(shell_quote "$remote_log") | head -1")
if [ -z "$remote_invitation" ]; then
  echo "cdint relay did not publish a DTLS invitation" >&2
  exit 1
fi

start_local_relay "$remote_invitation"
wait_for_local_node
local_invitation=$(sed -n 's/.*dtls invitation=//p' "$local_log" | head -1)
if [ -z "$local_invitation" ]; then
  echo "Framework relay did not publish a DTLS invitation" >&2
  exit 1
fi

remote_existing_pid=$(remote_eval "cat $(shell_quote "$remote_pid_file")")
remote_eval "kill -- -$remote_existing_pid"
sleep 1
start_remote_relay "$local_invitation"
wait_for_remote_node

# Hold cdint's normal browser open while Framework makes the first visible
# CodeMirror edit. Both browser proof commands require the other peer's name,
# color, and rendered cursor before they can pass.
start_remote_browser "cdint-after-framework" "" "$framework_text"
wait_for_remote_browser_ready "cdint-after-framework"
run_local_browser "framework-first" "$framework_text" "$framework_text"
wait_for_remote_browser "cdint-after-framework"
collect_remote_browser_artifacts "cdint-after-framework"

assert_equal "Framework-to-cdint rendered text hash" \
  "$(snapshot_value "$artifact_root/framework-first/browser.json" '.editor_text_sha256')" \
  "$(snapshot_value "$artifact_root/cdint-after-framework/browser.json" '.editor_text_sha256')"
assert_equal "Framework-to-cdint replica hash" \
  "$(snapshot_value "$artifact_root/framework-first/browser.json" '.replica_sha256')" \
  "$(snapshot_value "$artifact_root/cdint-after-framework/browser.json" '.replica_sha256')"

# Reverse the roles for the second visible edit, preserving the same direct
# DTLS node pair and asserting the other normal browser observes it.
start_local_browser_wait_pid=""
local_wait_stage="$artifact_root/framework-after-cdint"
mkdir -p "$local_wait_stage"
(
  run_local_browser "framework-after-cdint" "" "$cdint_text"
) &
start_local_browser_wait_pid=$!
wait_for_local_browser_ready "framework-after-cdint"
start_remote_browser "cdint-second" "$cdint_text" "$cdint_text"
wait_for_remote_browser "cdint-second"
wait "$start_local_browser_wait_pid"
collect_remote_browser_artifacts "cdint-second"

assert_equal "cdint-to-Framework rendered text hash" \
  "$(snapshot_value "$artifact_root/framework-after-cdint/browser.json" '.editor_text_sha256')" \
  "$(snapshot_value "$artifact_root/cdint-second/browser.json" '.editor_text_sha256')"
assert_equal "cdint-to-Framework replica hash" \
  "$(snapshot_value "$artifact_root/framework-after-cdint/browser.json" '.replica_sha256')" \
  "$(snapshot_value "$artifact_root/cdint-second/browser.json" '.replica_sha256')"

echo "two-host visible-browser bidirectional direct DTLS proof passed"
echo "artifacts: $artifact_root"
