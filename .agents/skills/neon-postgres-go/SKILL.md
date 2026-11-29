---
name: neon-postgres-go
description: >-
  Use this skill when configuring pgxpool for Neon Serverless PostgreSQL 18,
  managing DATABASE_URL vs DATABASE_URL_DIRECT, writing or promoting goose SQL
  migrations across Neon branches (dev to production), or resetting dev from
  production in the OneRoute Go backend.
---

# Neon Serverless PostgreSQL 18 + Go (`pgxpool` & `goose`)

Sigue estas reglas en toda interaccion con Neon Serverless PostgreSQL 18 (`oneroute_db`, region `aws-us-east-1`, Project ID `bold-sun-20695701`) desde `backend/`.

## 1. Driver y configuracion de `pgxpool` para Serverless

- Usa **exclusivamente** `github.com/jackc/pgx/v5/pgxpool` via `backend/internal/shared/db`. **Prohibido usar `lib/pq`.**
- Usa `DATABASE_URL` (endpoint **pooled** con `-pooler` y `sslmode=require`) para todas las consultas en runtime.
- Limites y timeouts recomendados para scale-to-zero (implementados en `internal/shared/db/db.go`):
  - `MaxConns = 10` (evita saturar conexiones en Free Tier / pooler).
  - `MinConns = 0` (**critico:** permite que el compute de Neon haga scale-to-zero cuando no hay trafico).
  - `MaxConnIdleTime = 5 * time.Minute` y `MaxConnLifetime = 30 * time.Minute`.
  - `HealthCheckPeriod = 1 * time.Minute`.
  - `ConnConfig.ConnectTimeout = 10 * time.Second` (margen suficiente para cold start de Neon).
  - `AfterConnect`: ejecuta `SET TIME ZONE 'America/Lima'` para consistencia con plazos calendario y triggers.
- Verifica conectividad con `db.Ping(ctx, pool)` al arrancar o bajo demanda en `/healthz` (sin polling agresivo periodico que mantenga el compute despierto innecesariamente).

```go
pool, err := db.NewPool(ctx, cfg.DB.DatabaseURL, cfg.App.Timezone)
if err != nil {
    return err
}
defer pool.Close()

if err := db.Ping(ctx, pool); err != nil {
    return err
}
```

## 2. Flujo obligatorio de ramas y migraciones (`goose`)

- **Nunca hagas "merge" de ramas Neon:** las ramas de Neon son clones copy-on-write independientes y **no se fusionan** hacia `production`.
- **Rama de trabajo:** todo desarrollo local, pruebas automatizadas, seeds y pruebas ad-hoc deben apuntar **siempre a `dev`** (`br-shiny-math-bcrdw0cz`). **NUNCA** ejecutes pruebas ni SQL exploratorio contra `production`.
- **Migraciones versionadas en Git (`goose`):**
  - Todo cambio de esquema debe residir en archivos `.sql` raw dentro de `backend/migrations/` con marcadores `-- +goose Up` y `-- +goose Down`.
  - Prohibido aplicar cambios de esquema manuales desde DBeaver, pgAdmin o la consola web.
  - Ejecuta migraciones **siempre con `DATABASE_URL_DIRECT`** (sin `-pooler`), nunca a traves del pooler de transacciones:
    ```bash
    # 1. Crear nueva migracion versionada
    goose -dir backend/migrations create add_example_index sql

    # 2. Probar primero en rama dev (usando DATABASE_URL_DIRECT de backend/.env)
    goose -dir backend/migrations postgres "$DATABASE_URL_DIRECT" up
    goose -dir backend/migrations postgres "$DATABASE_URL_DIRECT" status

    # 3. Promover a production ejecutando la MISMA migracion versionada en despliegue
    #    (nunca intentando mezclar la rama dev sobre production)
    goose -dir backend/migrations postgres "$PROD_DATABASE_URL_DIRECT" up
    ```

## 3. Compatibilidad PostgreSQL 18 y refresco de `dev`

- **Version de cliente CLI:** `oneroute_db` corre en **PostgreSQL 18**. Usa clientes `psql` y `pg_dump` **version 18** cuando te conectes directamente con `DATABASE_URL_DIRECT` para evitar errores de incompatibilidad de servidor/cliente en `pg_dump`.
- **Refrescar `dev` desde `production`:** cuando `dev` quede desactualizado respecto a `production`, usa **Reset from parent** (desde la consola Neon o CLI con `pnpm`):
  ```bash
  pnpm dlx neon@latest branches reset dev --parent --project-id bold-sun-20695701
  ```
  Luego vuelve a aplicar las migraciones pendientes y `seed_dev.sql` sobre `dev`.

## 4. Guardrails de seguridad y costo (Free Tier)

- **Nunca imprimas `DATABASE_URL` ni `DATABASE_URL_DIRECT`** en logs, tests ni respuestas de agente; nunca commitees `backend/.env`.
- En desarrollo inactivo contra Neon Free Tier, desactiva o espacia el scheduler (`SCHEDULER_ENABLED=false`) para evitar queries cada 5 s / 60 s que impidan scale-to-zero.
