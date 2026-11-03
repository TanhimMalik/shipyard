#!/bin/sh
set -eu

: "${SHIPYARD_ALLOWED_REPOSITORIES:?Set SHIPYARD_ALLOWED_REPOSITORIES to a JSON array of exact approved HTTPS repository URLs before starting the engine profile.}"
: "${SHIPYARD_DATABASE_URL:?SHIPYARD_DATABASE_URL is required.}"
: "${SHIPYARD_WORKSPACE_ROOT:?SHIPYARD_WORKSPACE_ROOT is required.}"
: "${SHIPYARD_ROUTES_DIR:?SHIPYARD_ROUTES_DIR is required.}"

umask 077
install -d -m 0700 "$SHIPYARD_WORKSPACE_ROOT" "$SHIPYARD_ROUTES_DIR"
migrate up
exec shipyard
