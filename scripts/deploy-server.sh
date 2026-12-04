#!/usr/bin/env bash
set -euo pipefail

HOST="${DAYLOOM_SSH_HOST:-ncDE}"
REMOTE_DIR="${DAYLOOM_REMOTE_DIR:-/srv/dayloom}"
IMAGE="${DAYLOOM_IMAGE:-ghcr.io/yy4382/dayloom-server:latest}"

echo "==> Syncing docker-compose.yml to ${HOST}:${REMOTE_DIR}"
ssh "$HOST" "mkdir -p '$REMOTE_DIR'"
scp deploy/docker-compose.yml "${HOST}:${REMOTE_DIR}/docker-compose.yml"

echo "==> Pulling ${IMAGE} and restarting stack on ${HOST}"
ssh "$HOST" "cd '$REMOTE_DIR' && DAYLOOM_IMAGE='$IMAGE' docker compose pull dayloomd && DAYLOOM_IMAGE='$IMAGE' docker compose up -d --remove-orphans"

echo "==> Verifying /healthz on ${HOST}"
ssh "$HOST" 'for i in $(seq 1 20); do if curl -fsS http://127.0.0.1:8790/healthz; then echo ""; exit 0; fi; sleep 1; done; exit 1'
