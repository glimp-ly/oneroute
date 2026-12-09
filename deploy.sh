#!/usr/bin/env bash
set -euo pipefail

d=$(mktemp -d)
cleanup() {
    rm -f "$d/dev.env"
    rmdir "$d" 2>/dev/null || true
}
trap cleanup EXIT

ln -s "$(realpath backend/.env.dev.enc)" "$d/dev.env"

sops exec-env "$d/dev.env" '
set -euo pipefail
sudo -E docker compose -f backend/deploy/compose.yaml build api
sudo -E docker compose -f backend/deploy/compose.yaml run --rm --no-deps api -migrate
sudo -E docker compose -f backend/deploy/compose.yaml up -d api
'
