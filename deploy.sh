d=$(mktemp -d)
ln -s "$(realpath backend/.env.dev.enc)" "$d/dev.env"
sops exec-env "$d/dev.env" 'sudo -E docker compose -f backend/deploy/compose.yaml up -d --build api'
unlink "$d/dev.env"
rmdir "$d"
