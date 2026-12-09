#!/usr/bin/env bash
set -euo pipefail

d=$(mktemp -d)
cleanup() {
    rm -f "$d/dev.env"
    rmdir "$d" 2>/dev/null || true
}
trap cleanup EXIT

ln -s "$(realpath backend/.env.dev.enc)" "$d/dev.env"

GO_CACHE_DIR="${GO_CACHE_DIR:-$HOME/.cache/oneroute-go}"
mkdir -p "$GO_CACHE_DIR/mod" "$GO_CACHE_DIR/build"

sops exec-env "$d/dev.env" '
set -euo pipefail
sudo -E docker run --rm --network host \
    -u "$(id -u):$(id -g)" \
    -e HOME=/tmp \
    -e GOMODCACHE=/cache/mod \
    -e GOCACHE=/cache/build \
    -e DATABASE_URL_DIRECT \
    -v "$(pwd)/backend:/app" \
    -v "'"$GO_CACHE_DIR"'/mod:/cache/mod" \
    -v "'"$GO_CACHE_DIR"'/build:/cache/build" \
    -w /app golang:1.23 \
    go run github.com/pressly/goose/v3/cmd/goose@v3.24.1 -dir /app/migrations postgres "$DATABASE_URL_DIRECT" up
sudo -E docker compose -f backend/deploy/compose.yaml up -d --build api
'
