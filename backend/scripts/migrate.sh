#!/usr/bin/env bash
# Evita exponer la URL si el script se invoca con bash -x.
set +x
set -euo pipefail

fail() {
    printf '%s\n' "$1" >&2
    exit 1
}

if [[ $# -ne 1 || $1 != @(validate|status|up) ]]; then
    fail 'Uso: bash backend/scripts/migrate.sh {validate|status|up}'
fi
operation=$1
migration_dir=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)/migrations

shopt -s nullglob
migrations=("$migration_dir"/[0-9]*_*.sql)
if (( ${#migrations[@]} == 0 )); then
    fail 'No hay migraciones Goose versionadas en backend/migrations/.'
fi
command -v goose >/dev/null || fail 'Instala Goose v3.29.0 para ejecutar migraciones.'
unset GOOSE_MIGRATION_DIR GOOSE_TABLE GOOSE_DRIVER GOOSE_DBSTRING

if [[ $operation == validate ]]; then
    unset DATABASE_URL DATABASE_URL_DIRECT
    exec goose -env=none -dir "$migration_dir" validate
fi

# El host esperado se configura por separado de la URL secreta de cada entorno.
expected_host=${NEON_MIGRATION_HOST:-}
neon_host='ep-[a-z0-9-]+(\.[a-z0-9-]+)+\.neon\.tech'
tls_query='sslmode=(require|verify-full)(&channel_binding=require)?|channel_binding=require&sslmode=(require|verify-full)'
neon_url="^postgres(ql)?://[^/@:?#[:space:]]+:[^/@?#[:space:]]+@($neon_host)(:5432)?/[^/?#[:space:]]+\?($tls_query)$"

if [[ ! ${DATABASE_URL_DIRECT:-} =~ $neon_url ]]; then
    fail 'DATABASE_URL_DIRECT debe ser una URL de Neon con TLS y credenciales codificadas.'
fi
host=${BASH_REMATCH[2]}
if [[ ${host%%.*} == *-pooler || $host != "$expected_host" ]]; then
    fail 'DATABASE_URL_DIRECT debe apuntar al host directo configurado en NEON_MIGRATION_HOST.'
fi

# Goose recibe la URL mediante el entorno para que no aparezca en argv.
export GOOSE_DRIVER=postgres GOOSE_DBSTRING=$DATABASE_URL_DIRECT
unset DATABASE_URL DATABASE_URL_DIRECT
unset PGHOST PGHOSTADDR PGPORT PGSERVICE PGSERVICEFILE PGOPTIONS
goose_args=(-env=none -dir "$migration_dir" -table public.goose_db_version)

if [[ $operation == status ]]; then
    if ! status=$(goose "${goose_args[@]}" status 2>&1); then
        fail 'Goose no pudo consultar el estado. Revisa conectividad, permisos y migraciones.'
    fi
    printf '%s\n' "$status"
else
    if ! goose "${goose_args[@]}" validate >/dev/null 2>&1; then
        fail 'Las migraciones no son válidas. Ejecuta validate para revisar los archivos.'
    fi
    if ! goose "${goose_args[@]}" up >/dev/null 2>&1; then
        fail 'Goose no pudo aplicar las migraciones. Revisa el estado de las versiones y la base de datos.'
    fi
    printf '%s\n' 'Goose confirmó la aplicación de las migraciones pendientes.'
fi
