# Instrucciones para Claude Code

Sigue estrictamente las reglas definidas en:
- `AGENTS.md` (raiz del monorepo)
- `android/AGENTS.md` (si trabajas en `android/`)
- `backend/AGENTS.md` (si trabajas en `backend/`)
- Los skills bajo `.agents/skills/*/SKILL.md` (incluyendo `neon-postgres-go` y `neon-storage-s3-go`)

**Reglas criticas:**
1. Si el usuario no indica que modulo (`auth_identity`, `routes_trips`, `search_bookings`, `active_trip_gps`, `payments_wallets`, `messaging_safety_support` o `shared/`) esta desarrollando, pregunta antes de escribir o modificar codigo.
2. Nunca uses emojis en ningun archivo, comentario, log o texto de UI.
3. En `android/`, respeta estrictamente el estilo visual, colores (`Color.kt`), tipografia (`Type.kt`) y componentes existentes (`core/components/`).
4. En `backend/`, usa Go puro (`pgxpool` + `aws-sdk-go-v2/service/s3` + `goose`), apunta siempre a la rama Neon `dev` (nunca `production`), no agregues artefactos Node.js/TypeScript (`package.json`, `node_modules`, `neon.ts`), nunca imprimas secretos ni commitees `.env`/`.env.dev` (solo `backend/.env.dev.enc` cifrado con SOPS para `dev`), y nunca ejecutes `sops -d` a stdout ni leas llaves privadas `age`.
5. Por defecto, toda implementacion o cambio de funcionalidad/endpoint en `backend/internal/modules/` debe incluir su consumo correspondiente en `android/` (modelos, red/repositorio, estado y UI Compose) siguiendo `.agents/skills/fullstack-feature-sync/SKILL.md`, salvo que el usuario indique explicitamente "solo backend" o "solo frontend".
