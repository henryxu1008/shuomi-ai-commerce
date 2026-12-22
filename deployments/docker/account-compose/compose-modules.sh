#!/bin/sh
# The daily command for a fresh full business installation and its subsequent restarts.
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"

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
test "$#" -gt 0 || { echo 'Usage: compose-modules.sh [--chat | --acquisition-plans | --store-observations] [--public] {start|stop|status|check|-- <compose arguments>}' >&2; exit 1; }

# Daily operations always reuse the prepared private image selection. Never build a
# replacement or silently switch a retained project to an unpinned image.
if test "$raw" = 0 && test "$#" = 1; then
    case "$1" in
        start|stop|status|check)
            test -f docker-compose.images.yml || { echo "Missing docker-compose.images.yml. Prepare the release images first (see modules.md); nothing started." >&2; exit 1; }
            case "$1" in
                start) set -- up -d --no-build --wait ;;
                stop) set -- stop ;;
                status) set -- ps --all ;;
                check) set -- config --quiet ;;
            esac
            set -- -f docker-compose.images.yml "$@" ;;
    esac
fi

# Select the producer, service graph and organization guard together, not from an inherited environment.
case "$depth" in
    0) ACCOUNT_CAPACITY_INPUT=ecoservices; ACCOUNT_CHAT_SELECTED= ;;
    1) ACCOUNT_CAPACITY_INPUT=chat ;;
    2) ACCOUNT_CAPACITY_INPUT=acquisition-plans ;;
    3) ACCOUNT_CAPACITY_INPUT=store-observations ;;
esac
if test "$depth" -gt 0; then
    ACCOUNT_CHAT_SELECTED=1
fi
COMPOSE_PROFILES=
export ACCOUNT_CAPACITY_INPUT COMPOSE_PROFILES ACCOUNT_CHAT_SELECTED

# A separately authorized public origin and the operator's private release override remain explicit.
if test "$public" = 1; then set -- -f docker-compose.public-trial.yml "$@"; fi
if test "$depth" -gt 0; then set -- --profile "$ACCOUNT_CAPACITY_INPUT" "$@"; fi
exec docker compose --env-file .env -f docker-compose.full.yml "$@"
