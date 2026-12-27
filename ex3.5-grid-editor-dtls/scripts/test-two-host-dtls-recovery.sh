#!/usr/bin/env bash
# Proves packet-loss, node-restart, durable-retry, and browser-refresh recovery
# across Framework and cdint direct-DTLS nodes. Source: DI-pirov.
set -euo pipefail

if [ -z "${DTLS_REMOTE_SSH:-}" ]; then
  echo "DTLS_REMOTE_SSH is required (for example: cdint)" >&2
  exit 64
fi
for command in base64 curl go jq scp sha256sum ssh tailscale; do
  if ! command -v "$command" >/dev/null 2>&1; then echo "$command is required" >&2; exit 64; fi
done

repo_root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$repo_root"
shell_quote() { printf '%q' "$1"; }
remote_eval() { ssh "$DTLS_REMOTE_SSH" "bash -lc $(shell_quote "$1")"; }

local_runtime=$(mktemp -d /tmp/ex3.5-dtls-recovery-runtime.XXXXXX)
remote_runtime=$(remote_eval 'mktemp -d /tmp/ex3.5-dtls-recovery-runtime.XXXXXX')
artifact_root=${DTLS_RECOVERY_ARTIFACTS:-$(mktemp -d /tmp/ex3.5-dtls-recovery-proof.XXXXXX)}
mkdir -p "$artifact_root"
chmod 700 "$artifact_root"

local_relay="$local_runtime/grid-relay"
local_bridge="$local_runtime/grid-dtls-bridge"
local_proxy="$local_runtime/grid-dtls-loss-proxy"
local_replayer="$local_runtime/grid-dtls-envelope-replay"
local_data="$local_runtime/data"
local_log="$local_runtime/relay.log"
local_pid=""
proxy_log="$local_runtime/loss-proxy.log"
proxy_pid=""
remote_relay="$remote_runtime/grid-relay"
remote_bridge="$remote_runtime/grid-dtls-bridge"
remote_data="$remote_runtime/data"
remote_log="$remote_runtime/relay.log"
remote_pid_file="$remote_runtime/relay.pid"
remote_artifacts="$remote_runtime/artifacts"

document_id="two-host-dtls-recovery"
framework_participant="framework-recovery-browser"
framework_name="Framework Recovery"
framework_color="#1d6fd6"
cdint_name="cdint"
cdint_color="#d66f1d"
before_restart_text=$'# DTLS loss recovery\n\nThis browser edit crosses a dropped direct-DTLS datagram.'
during_restart_text=$'# DTLS restart recovery\n\nThis browser edit persisted while cdint\x27s node was stopped.'
local_http_port=${DTLS_LOCAL_HTTP_PORT:-29025}
local_dtls_port=${DTLS_LOCAL_DTLS_PORT:-29026}
local_proxy_port=${DTLS_LOCAL_PROXY_PORT:-29027}
remote_http_port=${DTLS_REMOTE_HTTP_PORT:-29125}
remote_dtls_port=${DTLS_REMOTE_DTLS_PORT:-29126}
browser_timeout_seconds=${DTLS_BROWSER_TIMEOUT_SECONDS:-120}
case "$browser_timeout_seconds" in ''|*[!0-9]*) echo "DTLS_BROWSER_TIMEOUT_SECONDS must be positive" >&2; exit 64 ;; esac
if [ "$browser_timeout_seconds" -le 0 ]; then echo "DTLS_BROWSER_TIMEOUT_SECONDS must be positive" >&2; exit 64; fi

record_artifacts() {
  mkdir -p "$artifact_root/logs"
  if [ -f "$local_log" ]; then cp "$local_log" "$artifact_root/logs/framework-relay.log"; fi
  if [ -f "$proxy_log" ]; then cp "$proxy_log" "$artifact_root/logs/framework-loss-proxy.log"; fi
  if ! scp -q "$DTLS_REMOTE_SSH:$remote_log" "$artifact_root/logs/cdint-relay.log"; then echo "could not collect cdint relay log" >&2; fi
  if ! curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >"$artifact_root/framework-node-state.json"; then rm -f "$artifact_root/framework-node-state.json"; fi
  if ! remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state" >"$artifact_root/cdint-node-state.json"; then rm -f "$artifact_root/cdint-node-state.json"; fi
  if remote_eval "test -d $(shell_quote "$remote_artifacts")"; then
    mkdir -p "$artifact_root/cdint-incomplete"
    if ! scp -rq "$DTLS_REMOTE_SSH:$remote_artifacts/." "$artifact_root/cdint-incomplete"; then echo "could not collect cdint browser artifacts" >&2; fi
  fi
  if [ -d "$local_data/dtls/peers" ]; then cp -r "$local_data/dtls/peers" "$artifact_root/framework-delivery-ledger-final"; fi
}
cleanup() {
  local status=$?
  set +e
  record_artifacts
  if [ -n "$proxy_pid" ] && kill -0 "$proxy_pid" 2>/dev/null; then kill "$proxy_pid"; fi
  if [ -n "$local_pid" ] && kill -0 "$local_pid" 2>/dev/null; then kill -- "-$local_pid"; fi
  remote_eval "if test -f $(shell_quote "$remote_pid_file"); then relay_pid=\$(cat $(shell_quote "$remote_pid_file")); if kill -0 \"\$relay_pid\" 2>/dev/null; then kill -- \"-\$relay_pid\"; fi; fi" || echo "could not stop cdint relay" >&2
  if [ -d "$local_runtime" ]; then rm -rf "$local_runtime"; fi
  remote_eval "if test -d $(shell_quote "$remote_runtime"); then rm -rf $(shell_quote "$remote_runtime"); fi" || echo "could not remove cdint runtime" >&2
  echo "DTLS recovery artifacts retained at $artifact_root" >&2
  exit "$status"
}
trap cleanup EXIT

wait_for_local_node() {
  for _ in $(seq 1 45); do if curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >/dev/null; then return 0; fi; sleep 1; done
  echo "Framework relay did not become ready" >&2; return 1
}
wait_for_remote_node() {
  for _ in $(seq 1 45); do if remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state >/dev/null"; then return 0; fi; sleep 1; done
  echo "cdint relay did not become ready" >&2; return 1
}
start_local_relay() {
  local invitation=$1
  setsid "$local_relay" --listen "127.0.0.1:$local_http_port" --dtls-listen ":$local_dtls_port" --dtls-advertise "$local_ip:$local_dtls_port" --dtls-peer "$invitation" --data-root "$local_data" >"$local_log" 2>&1 < /dev/null &
  local_pid=$!
}
start_remote_relay() {
  remote_eval "setsid $(shell_quote "$remote_relay") --listen 127.0.0.1:$remote_http_port --dtls-listen :$remote_dtls_port --dtls-advertise $(shell_quote "$remote_ip:$remote_dtls_port") --data-root $(shell_quote "$remote_data") >$(shell_quote "$remote_log") 2>&1 < /dev/null & echo \$! >$(shell_quote "$remote_pid_file")"
}
stop_remote_relay() {
  local remote_pid
  remote_pid=$(remote_eval "cat $(shell_quote "$remote_pid_file")")
  remote_eval "kill -- -$remote_pid"
}
run_local_browser() {
  local stage=$1
  local text=$2
  local stage_root="$artifact_root/$stage"
  mkdir -p "$stage_root"
  "$local_bridge" -url "http://127.0.0.1:$local_http_port" -doc "$document_id" -participant "$framework_participant" -display-name "$framework_name" -color "$framework_color" -artifacts "$stage_root" -timeout-seconds "$browser_timeout_seconds" -set-text "$text" >"$stage_root/stdout.json" 2>"$stage_root/stderr.log"
}
start_remote_browser() {
  local stage=$1
  local expected=$2
  local local_replica_id=$3
  local peer_replica_id=$4
  local stage_root="$remote_artifacts/$stage"
  local arguments="$(shell_quote "$remote_bridge") -url http://127.0.0.1:$remote_http_port -doc $(shell_quote "$document_id") -participant cdint-recovery-browser -display-name $(shell_quote "$cdint_name") -color $(shell_quote "$cdint_color") -artifacts $(shell_quote "$stage_root") -timeout-seconds $(shell_quote "$browser_timeout_seconds") -ozone-platform $(shell_quote "${DTLS_REMOTE_OZONE_PLATFORM:-wayland}") -expect-text $(shell_quote "$expected") -expect-local-replica-id $(shell_quote "$local_replica_id") -expect-peer-replica-id $(shell_quote "$peer_replica_id")"
  local environment=${DTLS_REMOTE_BROWSER_ENV:-"XDG_RUNTIME_DIR=/run/user/$remote_uid WAYLAND_DISPLAY=wayland-0 DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/$remote_uid/bus"}
  local browser_command="env $environment $arguments >$(shell_quote "$stage_root/stdout.json") 2>$(shell_quote "$stage_root/stderr.log"); status=\$?; printf '%s\\n' \"\$status\" >$(shell_quote "$stage_root/status")"
  remote_eval "mkdir -p $(shell_quote "$stage_root"); setsid bash -lc $(shell_quote "$browser_command") </dev/null >/dev/null 2>&1 & echo \$! >$(shell_quote "$stage_root/pid")"
}
wait_for_remote_browser() {
  local stage=$1
  local status_file="$remote_artifacts/$stage/status"
  for _ in $(seq 1 $((browser_timeout_seconds + 15))); do
    local status
    status=$(remote_eval "if test -f $(shell_quote "$status_file"); then cat $(shell_quote "$status_file"); else echo running; fi")
    if [ "$status" = "0" ]; then
      if remote_eval "test -s $(shell_quote "$remote_artifacts/$stage/browser.json") && test -s $(shell_quote "$remote_artifacts/$stage/browser.png")"; then
        return 0
      fi
      sleep 1
      continue
    fi
    if [ "$status" != "running" ]; then remote_eval "cat $(shell_quote "$remote_artifacts/$stage/stderr.log")" >&2; return 1; fi
    sleep 1
  done
  echo "cdint recovery browser timed out" >&2; return 1
}
copy_remote_stage() { mkdir -p "$artifact_root/$1"; scp -rq "$DTLS_REMOTE_SSH:$remote_artifacts/$1/." "$artifact_root/$1"; }
read_local_replica_id() {
  jq -er '.local_replica_cid | select(startswith("local replica: ")) | ltrimstr("local replica: ") | select(length > 0 and . != "-")' "$artifact_root/$1/browser.json"
}
publish_recovery_awareness() {
  local stage=$1
  local replica_id=$2
  local awareness_url="http://127.0.0.1:$local_http_port/api/local/documents/$document_id/awareness"
  local observation="$artifact_root/$stage-framework-awareness.json"
  # Intent: The synchronous Framework browser invocations have exited before
  # the runner takes over their participant. Publish only one observation at
  # a time through the normal relay, using a replica ID they actually rendered.
  # Source: DI-hubis.
  if ! jq -nc --arg participant "$framework_participant" --arg name "$framework_name" \
      --arg color "$framework_color" --arg replica "$replica_id" \
      '{participant_id:$participant,display_name:$name,color:$color,embodiment:"browser",replica_cid:$replica}' |
      curl -fsS --max-time 5 -H 'Content-Type: application/json' --data-binary @- "$awareness_url" >/dev/null ||
      ! curl -fsS --max-time 5 "$awareness_url" >"$observation"; then
    echo "fixture setup: could not publish or read Framework awareness for $stage" >&2
    return 1
  fi
  if ! jq -er --arg participant "$framework_participant" --arg replica "$replica_id" \
      '.awareness[] | select(.participant_id == $participant and .replica_cid == $replica) | .message_cid | select(type == "string" and length > 0)' "$observation"; then
    echo "fixture setup: Framework did not retain the controlled observation for $stage" >&2
    return 1
  fi
}
wait_for_recovery_awareness() {
  local stage=$1
  local replica_id=$2
  local message_cid=$3
  local observation="$artifact_root/$stage-cdint-awareness-before.json"
  for _ in $(seq 1 45); do
    if remote_eval "curl -fsS --max-time 5 http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/awareness" >"$observation" &&
        jq -e --arg participant "$framework_participant" --arg replica "$replica_id" --arg message "$message_cid" \
          'any(.awareness[]; .participant_id == $participant and .replica_cid == $replica and .message_cid == $message)' "$observation" >/dev/null; then
      return 0
    fi
    sleep 1
  done
  echo "fixture setup: cdint did not observe Framework replica $replica_id with awareness message $message_cid for $stage" >&2
  return 1
}
assert_recovery_replica_pair() {
  local stage=$1
  local local_replica_id=$2
  local peer_replica_id=$3
  local message_cid=$4
  local observation="$artifact_root/$stage-cdint-awareness-after.json"
  # Intent: Confirm the browser captured the intended pair and the same signed
  # observation survived capture before judging the status. Source: DI-hubis.
  if ! jq -e --arg local "local replica: $local_replica_id" --arg peer "peer observed replica: $peer_replica_id" \
      '.local_replica_cid == $local and .peer_replica_cid == $peer' "$artifact_root/$stage/browser.json" >/dev/null; then
    echo "fixture setup: $stage did not capture local replica $local_replica_id and peer replica $peer_replica_id" >&2
    return 1
  fi
  if ! remote_eval "curl -fsS --max-time 5 http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/awareness" >"$observation" ||
      ! jq -e --arg participant "$framework_participant" --arg replica "$peer_replica_id" --arg message "$message_cid" \
        'any(.awareness[]; .participant_id == $participant and .replica_cid == $replica and .message_cid == $message)' "$observation" >/dev/null; then
    echo "fixture setup: the controlled awareness observation did not survive $stage capture" >&2
    return 1
  fi
}
assert_equal() { if [ "$2" != "$3" ]; then echo "$1 mismatch: got $2, want $3" >&2; return 1; fi; }
decode_raw_url_invitation() {
  local invitation=$1
  local padded=$invitation
  padded=${padded//-/+}
  padded=${padded//_/\/}
  case $((${#padded} % 4)) in
    0) ;;
    2) padded="${padded}==" ;;
    3) padded="${padded}=" ;;
    *) echo "invalid raw URL invitation length" >&2; return 1 ;;
  esac
  printf '%s' "$padded" | base64 -d
}

remote_uid=$(remote_eval 'id -u')
remote_ip=$(remote_eval 'tailscale ip -4')
local_ip=$(tailscale ip -4)
if [ -z "$remote_ip" ] || [ -z "$local_ip" ]; then echo "both hosts need Tailscale IPv4" >&2; exit 1; fi
go build -o "$local_relay" ./cmd/grid-relay
go build -o "$local_bridge" ./cmd/grid-dtls-bridge
go build -o "$local_proxy" ./cmd/grid-dtls-loss-proxy
go build -o "$local_replayer" ./cmd/grid-dtls-envelope-replay
scp -q "$local_relay" "$local_bridge" "$DTLS_REMOTE_SSH:$remote_runtime/"

start_remote_relay
wait_for_remote_node
remote_invitation=$(remote_eval "sed -n 's/.*dtls invitation=//p' $(shell_quote "$remote_log") | head -1")
if [ -z "$remote_invitation" ]; then echo "cdint relay did not publish invitation" >&2; exit 1; fi
setsid "$local_proxy" --listen ":$local_proxy_port" --upstream "$remote_ip:$remote_dtls_port" --drop-first 1 --duplicate-first-forwarded >"$proxy_log" 2>&1 < /dev/null &
proxy_pid=$!
sleep 1
# The relay prints RawURLEncoding invitations. Preserve that format when routing
# Framework through the deterministic loss proxy. Source: DI-pirov.
proxy_invitation=$(decode_raw_url_invitation "$remote_invitation" | jq --arg endpoint "$local_ip:$local_proxy_port" '.Endpoint = $endpoint' | base64 -w 0 | tr '+/' '-_' | tr -d '=')
start_local_relay "$proxy_invitation"
wait_for_local_node

run_local_browser "framework-before-restart" "$before_restart_text"
for _ in $(seq 1 45); do
  if remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state" | jq -e '.message_count >= 1' >/dev/null; then break; fi
  sleep 1
done
if ! rg -q 'dropped client datagram' "$proxy_log"; then echo "loss proxy did not drop a DTLS datagram" >&2; exit 1; fi
if ! rg -q 'duplicated client datagram' "$proxy_log"; then echo "loss proxy did not duplicate a DTLS datagram" >&2; exit 1; fi
# Intent: Re-send the exact accepted document envelope over a fresh DTLS
# session, so the proof exercises application-level envelope deduplication in
# addition to duplicate encrypted datagrams at the UDP boundary. Source: DI-pirov.
document_pcid=$(curl -fsS "http://127.0.0.1:$local_http_port/api/meta" | jq -er '.document_pcid')
replayed_envelope=$(jq -r --arg pcid "$document_pcid" 'select(.pcid == $pcid) | .raw_base64' "$local_data/message-log.jsonl" | head -n 1)
if [ -z "$replayed_envelope" ]; then echo "Framework did not retain a document envelope for duplicate replay" >&2; exit 1; fi
remote_endpoint=$(decode_raw_url_invitation "$remote_invitation" | jq -er '.Endpoint')
remote_certificate=$(decode_raw_url_invitation "$remote_invitation" | jq -er '.CertificateBase64')
remote_fingerprint=$(decode_raw_url_invitation "$remote_invitation" | jq -er '.CertificateFingerprint')
"$local_replayer" --data-root "$local_data" --endpoint "$remote_endpoint" --certificate-base64 "$remote_certificate" --certificate-fingerprint "$remote_fingerprint" --raw-base64 "$replayed_envelope" >"$artifact_root/framework-envelope-replay.log"
if ! remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state" | jq -e '.message_count == 1' >/dev/null; then
  echo "cdint accepted duplicate document envelope instead of deduplicating it" >&2
  exit 1
fi

stop_remote_relay
run_local_browser "framework-during-restart" "$during_restart_text"
for _ in $(seq 1 45); do
  if curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" | jq -e '.peer_delivery[0].failed >= 1 and .peer_delivery[0].pending >= 1' >/dev/null; then break; fi
  sleep 1
done
curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >"$artifact_root/framework-node-before-restart-state.json"
if ! jq -e '.peer_delivery[0].failed >= 1 and .peer_delivery[0].pending >= 1' "$artifact_root/framework-node-before-restart-state.json" >/dev/null; then
  echo "Framework node did not expose durable failed delivery while cdint was stopped" >&2
  exit 1
fi
mkdir -p "$artifact_root/framework-before-restart-ledger"
cp "$local_data/dtls/peers/"*.json "$artifact_root/framework-before-restart-ledger/"
if ! jq -e '(.pending | length) >= 1 and any(.pending[]; .attempts >= 1 and .last_error != "")' "$artifact_root/framework-before-restart-ledger/"*.json >/dev/null; then
  echo "Framework durable delivery ledger did not record a failed persisted retry" >&2
  exit 1
fi

start_remote_relay
wait_for_remote_node
if ! stale_replica_id=$(read_local_replica_id "framework-before-restart") ||
    ! current_replica_id=$(read_local_replica_id "framework-during-restart") ||
    [ "$stale_replica_id" = "$current_replica_id" ]; then
  echo "fixture setup: the Framework captures did not establish distinct older and current replica IDs" >&2
  exit 1
fi
stale_message_cid=$(publish_recovery_awareness "cdint-after-restart" "$stale_replica_id")
wait_for_recovery_awareness "cdint-after-restart" "$stale_replica_id" "$stale_message_cid"
start_remote_browser "cdint-after-restart" "$during_restart_text" "$current_replica_id" "$stale_replica_id"
wait_for_remote_browser "cdint-after-restart"
copy_remote_stage "cdint-after-restart"
assert_recovery_replica_pair "cdint-after-restart" "$current_replica_id" "$stale_replica_id" "$stale_message_cid"
current_message_cid=$(publish_recovery_awareness "cdint-after-browser-refresh" "$current_replica_id")
wait_for_recovery_awareness "cdint-after-browser-refresh" "$current_replica_id" "$current_message_cid"
start_remote_browser "cdint-after-browser-refresh" "$during_restart_text" "$current_replica_id" "$current_replica_id"
wait_for_remote_browser "cdint-after-browser-refresh"
copy_remote_stage "cdint-after-browser-refresh"
assert_recovery_replica_pair "cdint-after-browser-refresh" "$current_replica_id" "$current_replica_id" "$current_message_cid"

curl -fsS "http://127.0.0.1:$local_http_port/api/local/documents/$document_id/state" >"$artifact_root/framework-node-state.json"
remote_eval "curl -fsS http://127.0.0.1:$remote_http_port/api/local/documents/$(shell_quote "$document_id")/state" >"$artifact_root/cdint-node-state.json"
assert_equal "Restarted browser text hash" "$(jq -er '.editor_text_sha256' "$artifact_root/cdint-after-restart/browser.json")" "$(printf '%s' "$during_restart_text" | sha256sum | awk '{print $1}')"
assert_equal "Refreshed browser text hash" "$(jq -er '.editor_text_sha256' "$artifact_root/cdint-after-browser-refresh/browser.json")" "$(printf '%s' "$during_restart_text" | sha256sum | awk '{print $1}')"
assert_equal "Recovered persisted text" "$(jq -er '.text_base64' "$artifact_root/framework-node-state.json")" "$(jq -er '.text_base64' "$artifact_root/cdint-node-state.json")"
assert_equal "Recovered persisted replica" "$(jq -er '.replica_base64' "$artifact_root/framework-node-state.json")" "$(jq -er '.replica_base64' "$artifact_root/cdint-node-state.json")"
assert_equal "Framework deduplicated message count" "$(jq -er '.message_count' "$artifact_root/framework-node-state.json")" "2"
assert_equal "cdint deduplicated message count" "$(jq -er '.message_count' "$artifact_root/cdint-node-state.json")" "2"
if ! jq -e '.convergence_text == "not converged" and (.convergence_class | contains("status-error")) and (.status_class | contains("status-error"))' "$artifact_root/cdint-after-restart/browser.json" >/dev/null; then
  echo "UI failure: restarted browser did not visibly report the established stale peer replica as not converged" >&2
  exit 1
fi
if ! jq -e '.convergence_text == "converged with 1 peer" and (.convergence_class | contains("status-ready")) and (.status_class | contains("status-ready"))' "$artifact_root/cdint-after-browser-refresh/browser.json" >/dev/null; then
  echo "UI failure: refreshed browser did not visibly clear the convergence warning with matching replicas" >&2
  exit 1
fi

echo "two-host network recovery plus controlled stale-to-matching awareness/UI verification passed"
echo "artifacts: $artifact_root"
