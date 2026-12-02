---
name: verify-local-env
description: >-
  Use this skill when verifying Neon dev connectivity (PostgreSQL 18 + PostGIS
  and S3 Object Storage), optional Mailpit, Android Gradle build, or Go backend
  build and tests.
---

# Verify Development Environment (OneRoute)

Ejecuta esta lista de comprobacion para validar que la conexion a Neon `dev`, los secretos SOPS, las utilidades Docker opcionales y los builds Go/Android funcionen correctamente.

## Steps

1. **Verificar conectividad y objetos en Neon `dev` (PostgreSQL 18 + S3 Object Storage):**
   ```bash
   cd backend && make test-neon
   ```
   Confirma `SELECT 1` en Neon `dev` y `PUT/GET/DELETE` en `public-media` y `private-docs`.
   Para validar esquema, extensiones y tablas sin mutar datos en `dev` (sin imprimir secretos):
   ```bash
   sops exec-env --input-type dotenv backend/.env.dev.enc 'psql "$DATABASE_URL" -v ON_ERROR_STOP=1 -c "
   SELECT extname, extversion FROM pg_extension ORDER BY extname;
   SELECT table_type, count(*) FROM information_schema.tables WHERE table_schema='\''public'\'' GROUP BY table_type ORDER BY table_type;
   SELECT conname FROM pg_constraint WHERE connamespace='\''public'\''::regnamespace AND NOT convalidated;
   SELECT indexrelid::regclass FROM pg_index WHERE NOT indisvalid OR NOT indisready;
   "'
   ```

2. **Verificar Docker auxiliar opcional (Mailpit / OSRM si estan activos):**
   ```bash
   cd backend && docker compose ps
   ```
   - Si `rutacompartida_mailpit` esta levantado, verifica Web UI / API: `curl --noproxy '*' -sf http://127.0.0.1:8025/api/v1/info`.

3. **Verificar Android (`android/`):**
   ```bash
   cd android && ./gradlew testDebugUnitTest assembleDebug --no-daemon
   ```

4. **Verificar Backend Go (build, unitarias e integracion en Neon `dev`):**
   ```bash
   cd backend && make build && make test && make test-integration
   ```
