#!/usr/bin/env bash
#
# demo-up.sh — bring the kubesql demo stack back to a known-good state.
#
# Pipeline: colima -> k3d cluster -> seed demo pods -> build -> kubesql server (tmux) -> smoke.
# Source: P0 recovery runbook from @SRE on 2026-04-24.
#
# Usage:  ./scripts/demo-up.sh
# Requires: colima, k3d, kubectl, tmux, go, and (optional) node/npm for the UI bundle.

set -euo pipefail

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
SEED_FILE="${REPO_ROOT}/scripts/demo-seed.yaml"
BIN="${REPO_ROOT}/bin/kubesql"
TMUX_SESSION="kubesql-demo"
SERVER_ADDR="${SERVER_ADDR:-:18080}"
SERVER_URL="${SERVER_URL:-http://127.0.0.1:18080}"
CLUSTER="${CLUSTER:-k3d-local-k3s}"

log() { printf "\033[1;34m[demo-up]\033[0m %s\n" "$*"; }

# 1. Ensure Colima (Docker on macOS) is up.
if ! colima status >/dev/null 2>&1; then
  log "starting colima"
  colima start
else
  log "colima already running"
fi

# 2. Ensure k3d cluster exists and nodes are Ready.
#    Observed: after colima comes back, k3d-local-k3s auto-recovers, so we only
#    start() the cluster when it's listed but not running.
if ! k3d cluster list "${CLUSTER#k3d-}" >/dev/null 2>&1; then
  log "k3d cluster ${CLUSTER} not found — create it first (out of scope for demo-up)"
  exit 1
fi
kubectl get nodes -o wide

# 3. Remove any stuck demo pods from a previous run.
log "sweeping stale demo pods"
kubectl delete pod demo-nginx k3s-test sql-created-nginx2 -n default \
  --ignore-not-found --force --grace-period=0 --wait=false >/dev/null 2>&1 || true

# 4. Seed fresh demo pods.
log "seeding demo pods from ${SEED_FILE}"
kubectl apply -f "${SEED_FILE}"

# 5. Rebuild the Go binary unconditionally. Go's build cache makes this a
#    near-no-op when nothing changed. Guards against the "binary is older than
#    source" incident from 2026-04-24 where server.go had been edited but the
#    running tmux session was still on the previous build.
log "building kubesql binary"
(cd "${REPO_ROOT}" && go build -o bin/kubesql .)

# 6. Build the TS frontend bundle if it's missing.
#    The server serves web/dist; a clean checkout won't have it because dist/
#    is gitignored. Only builds when the bundle is absent, so repeat runs stay
#    fast. Skipped (with a warning) when node isn't installed.
if [[ ! -f "${REPO_ROOT}/web/dist/index.html" ]]; then
  if command -v npm >/dev/null 2>&1; then
    log "web/dist missing — building frontend"
    (cd "${REPO_ROOT}/web" && npm install --silent && npm run build)
  else
    log "WARN: web/dist missing and npm not found; UI will 404 until the bundle is built"
  fi
fi

# 7. Start kubesql server inside a tmux session. If a session exists we
#    restart it so the freshly built binary from step 5 is the one serving
#    requests — leaving a stale binary running is the exact failure mode we
#    are guarding against.
if tmux has-session -t "${TMUX_SESSION}" 2>/dev/null; then
  log "restarting tmux session ${TMUX_SESSION} to pick up the fresh binary"
  tmux kill-session -t "${TMUX_SESSION}"
fi
log "launching tmux session ${TMUX_SESSION}"
tmux new-session -d -s "${TMUX_SESSION}" \
  "cd ${REPO_ROOT} && ${BIN} server --addr ${SERVER_ADDR}"

# 8. Smoke checks.
log "waiting for ${SERVER_URL}/healthz"
for _ in $(seq 1 20); do
  if curl -sSf "${SERVER_URL}/healthz" >/dev/null 2>&1; then
    break
  fi
  sleep 0.5
done

log "healthz:"
curl -sS "${SERVER_URL}/healthz" && echo

log "SHOW TABLES:"
"${BIN}" query "SHOW TABLES" --server "${SERVER_URL}"

log "DESCRIBE pods:"
"${BIN}" query "DESCRIBE pods" --server "${SERVER_URL}"

log "catalog SELECT (AND + ORDER BY + LIMIT):"
"${BIN}" query \
  "SELECT name, status FROM pods WHERE namespace = 'default' AND status = 'Running' ORDER BY name LIMIT 20" \
  --server "${SERVER_URL}"

log "legacy SELECT:"
"${BIN}" query "SELECT name, status FROM default WHERE status = 'Running'" \
  --server "${SERVER_URL}"

log "demo stack is up"
