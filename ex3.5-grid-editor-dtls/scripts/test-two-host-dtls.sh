#!/usr/bin/env bash
# Proves direct DTLS delivery across two isolated node environments. The ssh
# mode exercises a supplied private-network host; docker mode exercises two
# network namespaces on one machine. Source: DI-pirov.
set -euo pipefail

mode="${1:-ssh}"

run_ssh_proof() {
  if [ -z "${DTLS_REMOTE_SSH:-}" ] || [ -z "${DTLS_REMOTE_ROOT:-}" ]; then
    echo "DTLS_REMOTE_SSH and DTLS_REMOTE_ROOT are required for ssh mode" >&2
    exit 64
  fi

  local_root=$(mktemp -d /tmp/ex3.5-dtls-two-host.XXXXXX)
  remote_runtime=$(ssh "$DTLS_REMOTE_SSH" "mktemp -d /tmp/ex3.5-dtls-two-host.XXXXXX")
  remote_log="$remote_runtime/relay.log"
  remote_pid="$remote_runtime/relay.pid"
  remote_data="$remote_runtime/data"
  start_remote_relay() {
    local remote_peer="${1:-}"
    local peer_argument=""
    if [ -n "$remote_peer" ]; then
      peer_argument="--dtls-peer '$remote_peer'"
    fi
    ssh "$DTLS_REMOTE_SSH" "cd '$DTLS_REMOTE_ROOT'; setsid go run ./cmd/grid-relay --listen 127.0.0.1:17525 --dtls-listen :17526 --dtls-advertise '$remote_ip:17526' $peer_argument --data-root '$remote_data' >'$remote_log' 2>&1 < /dev/null & echo \$! > '$remote_pid'; exit 0"
  }
  wait_remote_relay() {
    for _ in $(seq 1 40); do
      if ssh "$DTLS_REMOTE_SSH" "curl -fsS http://127.0.0.1:17525/api/local/documents/demo/state >/dev/null"; then
        return
      fi
      sleep 1
    done
    return 1
  }
  cleanup() {
    local status=$?
    if [ -n "${local_pid:-}" ] && kill -0 "$local_pid" 2>/dev/null; then kill -- "-$local_pid"; fi
    if ! ssh "$DTLS_REMOTE_SSH" "if test -f '$remote_pid'; then proof_pid=\$(cat '$remote_pid'); if kill -0 \"\$proof_pid\" 2>/dev/null; then kill -- \"-\$proof_pid\"; fi; fi; if test -d '$remote_runtime'; then find '$remote_runtime' -mindepth 1 -delete; rmdir '$remote_runtime'; fi"; then
      echo "remote proof cleanup failed" >&2
    fi
    if [ -d "$local_root" ]; then
      find "$local_root" -mindepth 1 -delete
      rmdir "$local_root"
    fi
    exit "$status"
  }
  trap cleanup EXIT

  remote_ip=$(ssh "$DTLS_REMOTE_SSH" "tailscale ip -4")
  local_ip=$(tailscale ip -4)
  start_remote_relay

  for _ in $(seq 1 40); do
    invite=$(ssh "$DTLS_REMOTE_SSH" "sed -n 's/.*dtls invitation=//p' '$remote_log' | head -1")
    if [ -n "$invite" ]; then break; fi
    sleep 1
  done
  test -n "${invite:-}"

  setsid go run ./cmd/grid-relay --listen 127.0.0.1:17625 --dtls-listen :17626 --dtls-advertise "$local_ip:17626" --dtls-peer "$invite" --data-root "$local_root" >"$local_root/local.log" 2>&1 &
  local_pid=$!
  for _ in $(seq 1 40); do
    if curl -fsS http://127.0.0.1:17625/api/local/documents/demo/state >/dev/null; then break; fi
    sleep 1
  done
  local_invite=$(sed -n 's/.*dtls invitation=//p' "$local_root/local.log" | head -1)
  test -n "${local_invite:-}"
  ssh "$DTLS_REMOTE_SSH" "proof_pid=\$(cat '$remote_pid'); kill -- \"-\$proof_pid\"; sleep 1"
  start_remote_relay "$local_invite"
  wait_remote_relay
  curl -fsS -X POST "http://127.0.0.1:17625/api/local/documents/demo/sync" -H 'Content-Type: application/json' --data '{"participant_id":"two-host","recipient_id":"remote","message_base64":"AQID","embodiment":"browser"}' >/dev/null
  for _ in $(seq 1 40); do
    if ssh "$DTLS_REMOTE_SSH" "curl -fsS 'http://127.0.0.1:17525/api/local/documents/demo/sync?since=0' | grep -q AQID"; then break; fi
    sleep 1
  done
  ssh "$DTLS_REMOTE_SSH" "curl -fsS -X POST 'http://127.0.0.1:17525/api/local/documents/demo/sync' -H 'Content-Type: application/json' --data '{\"participant_id\":\"remote\",\"recipient_id\":\"two-host\",\"message_base64\":\"BAUG\",\"embodiment\":\"browser\"}' >/dev/null"
  for _ in $(seq 1 40); do
    if curl -fsS 'http://127.0.0.1:17625/api/local/documents/demo/sync?since=0' | grep -q BAUG; then
      echo "two-host bidirectional direct DTLS ssh proof passed"
      return
    fi
    sleep 1
  done
  echo "local node did not receive the remote direct-DTLS envelope" >&2
  return 1
}

run_docker_proof() {
  if ! command -v docker >/dev/null 2>&1; then
    echo "docker is required for docker mode" >&2
    exit 64
  fi

  proof_id="ex35-dtls-proof-$RANDOM$RANDOM"
  image="$proof_id-image"
  network="$proof_id-network"
  node_a="$proof_id-node-a"
  node_b="$proof_id-node-b"
  data_a="$proof_id-data-a"
  data_b="$proof_id-data-b"
  cleanup() {
    local status=$?
    docker rm -f "$node_a" "$node_b" >/dev/null 2>&1 || status=$?
    docker network rm "$network" >/dev/null 2>&1 || status=$?
    docker volume rm "$data_a" "$data_b" >/dev/null 2>&1 || status=$?
    docker image rm "$image" >/dev/null 2>&1 || status=$?
    exit "$status"
  }
  trap cleanup EXIT

  docker build --tag "$image" .
  docker network create --internal "$network" >/dev/null
  docker volume create "$data_a" >/dev/null
  docker volume create "$data_b" >/dev/null
  docker run --detach --name "$node_a" --network "$network" --network-alias node-a --user 0:0 \
    -v "$data_a:/data" "$image" --listen 0.0.0.0:7025 --dtls-listen 0.0.0.0:7026 --dtls-advertise node-a:7026 --data-root /data >/dev/null
  for _ in $(seq 1 40); do
    invite=$(docker logs "$node_a" 2>&1 | sed -n 's/.*dtls invitation=//p' | head -1)
    if [ -n "$invite" ]; then break; fi
    sleep 1
  done
  test -n "${invite:-}"

  docker run --detach --name "$node_b" --network "$network" --network-alias node-b --user 0:0 \
    -v "$data_b:/data" "$image" --listen 0.0.0.0:7025 --dtls-listen 0.0.0.0:7026 --dtls-advertise node-b:7026 --dtls-peer "$invite" --data-root /data >/dev/null
  for _ in $(seq 1 40); do
    if docker exec "$node_b" bash -c 'exec 3<>/dev/tcp/127.0.0.1/7025; printf "GET /api/local/documents/demo/state HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" >&3; cat <&3' | grep -q '200 OK'; then break; fi
    sleep 1
  done

  invite_b=$(docker logs "$node_b" 2>&1 | sed -n 's/.*dtls invitation=//p' | head -1)
  test -n "${invite_b:-}"
  docker rm -f "$node_a" >/dev/null
  docker run --detach --name "$node_a" --network "$network" --network-alias node-a --user 0:0 \
    -v "$data_a:/data" "$image" --listen 0.0.0.0:7025 --dtls-listen 0.0.0.0:7026 --dtls-advertise node-a:7026 --dtls-peer "$invite_b" --data-root /data >/dev/null
  for _ in $(seq 1 40); do
    if docker exec "$node_a" bash -c 'exec 3<>/dev/tcp/127.0.0.1/7025; printf "GET /api/local/documents/demo/state HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" >&3; cat <&3' | grep -q '200 OK'; then break; fi
    sleep 1
  done

  docker exec "$node_b" bash -c 'exec 3<>/dev/tcp/127.0.0.1/7025; printf "POST /api/local/documents/demo/sync HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 105\r\nConnection: close\r\n\r\n{\"participant_id\":\"two-host\",\"recipient_id\":\"node-a\",\"message_base64\":\"AQID\",\"embodiment\":\"docker-proof\"}" >&3; cat <&3' | grep -q '200 OK'
  for _ in $(seq 1 80); do
    if docker exec "$node_a" bash -c 'exec 3<>/dev/tcp/127.0.0.1/7025; printf "GET /api/local/documents/demo/sync?since=0 HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" >&3; cat <&3' | grep -q 'AQID'; then
      break
    fi
    sleep 1
  done
  if ! docker exec "$node_a" bash -c 'exec 3<>/dev/tcp/127.0.0.1/7025; printf "GET /api/local/documents/demo/sync?since=0 HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" >&3; cat <&3' | grep -q AQID; then
    docker logs "$node_a" >&2
    docker logs "$node_b" >&2
    echo "node-a did not receive the node-b direct-DTLS envelope" >&2
    exit 1
  fi
  docker exec "$node_a" bash -c 'exec 3<>/dev/tcp/127.0.0.1/7025; printf "POST /api/local/documents/demo/sync HTTP/1.1\r\nHost: localhost\r\nContent-Type: application/json\r\nContent-Length: 103\r\nConnection: close\r\n\r\n{\"participant_id\":\"node-a\",\"recipient_id\":\"node-b\",\"message_base64\":\"BAUG\",\"embodiment\":\"docker-proof\"}" >&3; cat <&3' | grep -q '200 OK'
  for _ in $(seq 1 80); do
    if docker exec "$node_b" bash -c 'exec 3<>/dev/tcp/127.0.0.1/7025; printf "GET /api/local/documents/demo/sync?since=0 HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n" >&3; cat <&3' | grep -q BAUG; then
      echo "two-node Docker-network bidirectional direct DTLS proof passed"
      return
    fi
    sleep 1
  done
  docker logs "$node_a" >&2
  docker logs "$node_b" >&2
  echo "node-b did not receive the node-a direct-DTLS envelope" >&2
  exit 1
}

case "$mode" in
  ssh) run_ssh_proof ;;
  docker) run_docker_proof ;;
  *) echo "usage: $0 [ssh|docker]" >&2; exit 64 ;;
esac
