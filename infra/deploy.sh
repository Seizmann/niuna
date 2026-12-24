#!/usr/bin/env bash
# Deploy script for the Niuna backend on the home server.
# Pulls the GHCR image, pins it by digest, health-checks /readyz, and
# rolls back to the previously deployed image on failure.
# Never prints secret values from .env. The owner fills .env personally.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ENV_FILE="${ENV_FILE:-$ROOT/.env}"
COMPOSE_FILE="${COMPOSE_FILE:-$ROOT/infra/docker-compose.yml}"
STATE_FILE="${STATE_FILE:-$ROOT/infra/.deploy-state}"
LOCK_FILE="${LOCK_FILE:-$ROOT/infra/.deploy.lock}"
IMAGE_REPO="${IMAGE_REPO:-ghcr.io/seizmann/niuna-backend}"
HEALTH_RETRIES="${HEALTH_RETRIES:-30}"
HEALTH_DELAY="${HEALTH_DELAY:-2}"

REQUIRED_ENV=(DATABASE_URL PORT)

usage() {
  cat >&2 <<'USAGE'
Usage: ./infra/deploy.sh <command> [tag]

Commands:
  pull [tag]   Pull the GHCR image (default tag: latest) and deploy
  build        Build the image locally on the home server and deploy
  rollback     Return to the previously deployed image
  status       Show current/previous image and health
  logs         Follow backend logs
USAGE
}

die() {
  echo "error: $*" >&2
  exit 1
}

env_value() {
  local key="$1"
  awk -F= -v k="$key" '$1 == k { v = substr($0, length(k) + 2) } END { gsub(/\r$/, "", v); print v }' "$ENV_FILE"
}

state_value() {
  local key="$1"
  [[ -f "$STATE_FILE" ]] || return 0
  awk -F= -v k="$key" '$1 == k { v = substr($0, length(k) + 2) } END { print v }' "$STATE_FILE"
}

write_state() {
  local current="$1" previous="$2" tmp="${STATE_FILE}.tmp"
  {
    printf 'CURRENT_IMAGE=%s\n' "$current"
    printf 'PREVIOUS_IMAGE=%s\n' "$previous"
    printf 'DEPLOYED_AT=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  } >"$tmp"
  mv "$tmp" "$STATE_FILE"
}

validate_env() {
  [[ -f "$ENV_FILE" ]] || die "$ENV_FILE not found; copy .env.example to .env and fill it on the server"
  local missing=() name value
  for name in "${REQUIRED_ENV[@]}"; do
    value="$(env_value "$name")"
    if [[ -z "$value" ]]; then
      missing+=("$name")
    fi
  done
  if (( ${#missing[@]} > 0 )); then
    die "missing or empty variables in $ENV_FILE: ${missing[*]}"
  fi
  local port
  port="$(env_value PORT)"
  if ! [[ "$port" =~ ^[0-9]+$ ]] || (( port < 1 || port > 65535 )); then
    die "PORT in $ENV_FILE must be an integer between 1 and 65535"
  fi
}

acquire_lock() {
  exec 9>"$LOCK_FILE"
  if ! flock -n 9; then
    die "another deploy is already running (lock: $LOCK_FILE)"
  fi
}

wait_for_health() {
  local url="http://127.0.0.1:$(env_value PORT)/readyz" attempt
  for (( attempt = 1; attempt <= HEALTH_RETRIES; attempt++ )); do
    if curl -fsS --max-time 3 "$url" >/dev/null 2>&1; then
      return 0
    fi
    sleep "$HEALTH_DELAY"
  done
  return 1
}

resolve_image_ref() {
  local ref="$1" raw digest image_id
  raw="$(docker image inspect --format '{{range .RepoDigests}}{{println .}}{{end}}' "$ref")" \
    || die "could not inspect image $ref"
  digest="$(printf '%s\n' "$raw" | awk -v p="${IMAGE_REPO}@" 'index($0, p) == 1 && length($0) > length(p) { print; exit }')"
  if [[ -n "$digest" ]]; then
    printf '%s\n' "$digest"
    return 0
  fi
  image_id="$(docker image inspect --format '{{.Id}}' "$ref")" \
    || die "could not resolve image ID for $ref"
  [[ -n "$image_id" ]] || die "could not resolve immutable image reference for $ref"
  printf '%s\n' "$image_id"
}

compose_up() {
  local image="$1"
  BACKEND_IMAGE_REF="$image" \
    docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" up -d --no-build --pull missing backend
}

deploy_with_rollback() {
  local target="$1" old_current old_previous new_previous
  old_current="$(state_value CURRENT_IMAGE)"
  old_previous="$(state_value PREVIOUS_IMAGE)"

  if ! compose_up "$target" || ! wait_for_health; then
    echo "error: deployment of $target failed health check" >&2
    if [[ -z "$old_current" ]]; then
      echo "no previous image recorded; stopping backend" >&2
      docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" rm -sf backend \
        || echo "error: failed to stop backend after failed first deploy" >&2
    elif [[ "$old_current" != "$target" ]]; then
      echo "rolling back to $old_current" >&2
      if compose_up "$old_current" && wait_for_health; then
        echo "rolled back to $old_current" >&2
      else
        echo "error: rollback to $old_current also failed health check; deploy state was not updated and service may be unhealthy" >&2
      fi
    else
      echo "error: failed target matches recorded current image $old_current; deploy state was not updated" >&2
    fi
    exit 1
  fi

  new_previous="$old_current"
  if [[ -z "$new_previous" || "$new_previous" == "$target" ]]; then
    new_previous="$old_previous"
  fi
  write_state "$target" "$new_previous"
  echo "deployed $target"
}

cmd_pull() {
  local tag="${1:-latest}" image image_ref
  validate_env
  acquire_lock
  image="$IMAGE_REPO:$tag"
  docker pull "$image"
  image_ref="$(resolve_image_ref "$image")"
  deploy_with_rollback "$image_ref"
}

cmd_build() {
  validate_env
  acquire_lock
  local image image_ref commit
  image="$IMAGE_REPO:local-$(date -u +%Y%m%dT%H%M%SZ)"
  commit="$(git -C "$ROOT" rev-parse HEAD 2>/dev/null || echo unknown)"
  docker build \
    --build-arg VERSION=local \
    --build-arg "COMMIT=$commit" \
    -t "$image" \
    "$ROOT/apps/niuna-backend"
  image_ref="$(resolve_image_ref "$image")"
  deploy_with_rollback "$image_ref"
}

cmd_rollback() {
  validate_env
  acquire_lock
  local current previous
  current="$(state_value CURRENT_IMAGE)"
  previous="$(state_value PREVIOUS_IMAGE)"
  [[ -n "$previous" ]] || die "no previous image recorded in $STATE_FILE"
  if ! compose_up "$previous" || ! wait_for_health; then
    die "rollback to $previous failed health check; deploy state was not updated and service may be unhealthy"
  fi
  write_state "$previous" "$current"
  echo "rolled back to $previous"
}

cmd_status() {
  [[ -f "$ENV_FILE" ]] || die "$ENV_FILE not found"
  local current previous deployed_at url
  current="$(state_value CURRENT_IMAGE)"
  previous="$(state_value PREVIOUS_IMAGE)"
  deployed_at="$(state_value DEPLOYED_AT)"
  echo "current_image: ${current:-none}"
  echo "previous_image: ${previous:-none}"
  echo "deployed_at: ${deployed_at:-none}"
  docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" ps backend
  url="http://127.0.0.1:$(env_value PORT)/readyz"
  if curl -fsS --max-time 3 "$url" >/dev/null 2>&1; then
    echo "health: ok ($url)"
  else
    echo "health: failing ($url)"
    return 1
  fi
}

cmd_logs() {
  [[ -f "$ENV_FILE" ]] || die "$ENV_FILE not found"
  exec docker compose --env-file "$ENV_FILE" -f "$COMPOSE_FILE" logs -f backend
}

case "${1:-}" in
  pull)
    shift
    [[ $# -le 1 ]] || die "pull accepts at most one tag"
    cmd_pull "${1:-latest}"
    ;;
  build)
    shift
    [[ $# -eq 0 ]] || die "build takes no arguments"
    cmd_build
    ;;
  rollback)
    shift
    [[ $# -eq 0 ]] || die "rollback takes no arguments"
    cmd_rollback
    ;;
  status)
    shift
    [[ $# -eq 0 ]] || die "status takes no arguments"
    cmd_status
    ;;
  logs)
    shift
    [[ $# -eq 0 ]] || die "logs takes no arguments"
    cmd_logs
    ;;
  *)
    usage
    exit 2
    ;;
esac
