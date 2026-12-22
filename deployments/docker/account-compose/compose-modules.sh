#!/bin/sh
# The daily command for a fresh full business installation and its subsequent restarts.
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"

usage() {
    echo 'Usage: compose-modules.sh [--chat | --acquisition-plans | --store-observations] [--public] {start|stop|status|check|-- <compose arguments>}' >&2
    exit 2
}
depth=0
raw=0
public=0
while test "$#" -gt 0; do
    case "$1" in
        --chat) test "$depth" -ge 1 || depth=1 ;;
        --acquisition-plans) test "$depth" -ge 2 || depth=2 ;;
        --store-observations) depth=3 ;;
        --public) public=1 ;;
        --) raw=1; shift; break ;;
        *) break ;;
    esac
    shift
done
test "$#" -gt 0 || usage
if test "$raw" = 0; then
    test "$#" = 1 || usage
    case "$1" in start|stop|status|check) action=$1 ;; *) usage ;; esac
    set --
    test -f docker-compose.images.yml || { echo 'Missing docker-compose.images.yml. Prepare the release images first (see README.md); no action taken.' >&2; exit 1; }
    command -v node >/dev/null 2>&1 || { echo 'Node.js is required to check the private image selection. No Docker action taken.' >&2; exit 1; }
fi

# Select the producer, service graph and organization guard together, not from an inherited environment.
case "$depth" in
    0) ACCOUNT_CAPACITY_INPUT=ecoservices; ACCOUNT_CHAT_SELECTED= ;;
    1) ACCOUNT_CAPACITY_INPUT=chat ;;
    2) ACCOUNT_CAPACITY_INPUT=acquisition-plans ;;
    3) ACCOUNT_CAPACITY_INPUT=store-observations ;;
esac
if test "$depth" -gt 0; then ACCOUNT_CHAT_SELECTED=1; fi
COMPOSE_PROFILES=
export ACCOUNT_CAPACITY_INPUT COMPOSE_PROFILES ACCOUNT_CHAT_SELECTED

if test "$public" = 1; then set -- -f docker-compose.public-trial.yml "$@"; fi
if test "$depth" -gt 0; then set -- --profile "$ACCOUNT_CAPACITY_INPUT" "$@"; fi
if test "$raw" = 1; then exec docker compose --env-file .env -f docker-compose.full.yml "$@"; fi

# Actual selected build services come from Compose, not a second list kept in shell.
# Only config renders are allowed in the preflight. Do not resolve env_file values,
# write the model to disk, inspect/pull images, or contact the current Docker Engine.
(
    unset DOCKER_CONTEXT
    DOCKER_HOST=tcp://127.0.0.1:1
    export DOCKER_HOST
    docker compose --env-file .env -f docker-compose.full.yml "$@" config --no-env-resolution --format json &&
    printf '\n@shuomi-next-model\n' &&
    docker compose --env-file .env --profile '*' -f docker-compose.images.yml config --no-normalize --no-consistency --no-env-resolution --format json 2>/dev/null &&
    printf '\n@shuomi-next-model\n' &&
    docker compose --env-file .env -f docker-compose.full.yml "$@" -f docker-compose.images.yml config --no-env-resolution --format json 2>/dev/null &&
    printf '\n@shuomi-models-complete\n'
) | node ./verify-release-images.cjs || exit 1

case "$action" in
    check) exit 0 ;;
    start) set -- "$@" -f docker-compose.images.yml up -d --no-build --wait ;;
    stop) set -- "$@" -f docker-compose.images.yml stop ;;
    status) set -- "$@" -f docker-compose.images.yml ps --all ;;
esac
exec docker compose --env-file .env -f docker-compose.full.yml "$@"
