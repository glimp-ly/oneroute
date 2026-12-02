# RutaCompartida / OneRoute (Monorepo)

Repositorio unificado del proyecto **RutaCompartida (OneRoute)**: aplicacion movil de transporte compartido por tramos (**Kotlin + Jetpack Compose M3**), base de datos centralizada (**Neon Serverless PostgreSQL 18 + PostGIS**), almacenamiento de objetos (**Neon Object Storage S3**) y backend modular (**Go**).

---

## Estructura del monorepo

```text
oneroute/
├── AGENTS.md         # Reglas globales para agentes de IA y flujo del equipo
├── CLAUDE.md         # Puntero de compatibilidad hacia AGENTS.md y .agents/skills/
├── .sops.yaml        # Reglas SOPS + age para secretos compartidos de dev (solo dev)
├── .agents/skills/   # Workflows reutilizables bajo demanda para agentes
├── android/          # App movil Kotlin + Jetpack Compose (abrir esta subcarpeta en Android Studio)
│   └── AGENTS.md     # Reglas especificas para pantallas, recursos y builds Android
├── backend/          # Esquema SQL, seeds, utilidades Docker opcionales y backend modular Go
│   ├── AGENTS.md     # Reglas especificas para modulos Go, shared/, Neon y PostGIS
│   ├── db_rutaCompartida.sql
│   ├── seed_bd.sql
│   ├── seed_dev.sql
│   ├── docker-compose.yml
│   ├── .env.example
│   └── RutaCompartida_Documentacion_Avance.docx
├── contexto_OR/      # Documentacion tecnica para el equipo de 6 integrantes y agentes de codigo
└── README.md
```

---

## Inicio rapido

### 1. Base de datos y almacenamiento centralizados en Neon (`dev`) + Backend Go
Ya no se utiliza PostgreSQL ni MinIO local en Docker: todos los integrantes trabajan contra la rama **`dev`** centralizada de **Neon PostgreSQL 18 + PostGIS** y los buckets S3 de Neon (`public-media` y `private-docs`), con secretos compartidos mediante **SOPS + `age`** (`backend/.env.dev.enc`).

#### Comandos diarios del proyecto (`backend/Makefile`)
Todos estos comandos están versionados a nivel de proyecto en [backend/Makefile](./backend/Makefile) para todo el equipo. Se ejecutan desde `backend/` (`make <comando>`) o desde la raíz del monorepo (`make -C backend <comando>`):

| Comando | Propósito |
|---|---|
| `make run-dev` | Levanta el API Go en `:8080` inyectando `backend/.env.dev.enc` en memoria RAM (sin `.env` en disco). |
| `make build` | Compila todos los paquetes Go (`go build ./...`). |
| `make test` | Ejecuta pruebas unitarias con detector de carreras (`go test -v -race ./...`). |
| `make test-neon` | Valida conectividad a Neon `dev` (`SELECT 1` + buckets `public-media` y `private-docs`). |
| `make test-integration` | Ejecuta la suite completa de integración contra Neon `dev`. |
| `make sops-edit` | Edita variables en `backend/.env.dev.enc` re-cifrando automáticamente al guardar. |
| `make sops-updatekeys` | Re-cifra `backend/.env.dev.enc` cuando se agregan o retiran llaves `age1...` en `.sops.yaml`. |
| `make tidy` | Sincroniza `go.mod` y `go.sum`. |

*(Si aún no configuras tu llave `age`, sigue primero la sección 7 de [contexto_OR/02_DOCKER_BD_Y_ENTORNO.md](./contexto_OR/02_DOCKER_BD_Y_ENTORNO.md). En Windows sin GNU `make`, puedes usar Git Bash / WSL o ejecutar `sops exec-env --input-type dotenv .env.dev.enc "go run ./cmd/api"` directamente desde `backend/`.)*

**Docker auxiliar opcional** (solo si necesitas capturar OTPs por correo en UI web o levantar OSRM local):
```bash
cd backend
docker compose up -d                      # Mailpit SMTP (:1025) + Web UI (http://localhost:8025)
docker compose --profile osrm-local up -d # OSRM local opcional (:5000)
```

### 2. Aplicacion movil Android (`android/`)
**Importante:** en Android Studio abrir la subcarpeta `oneroute/android/` (no la raiz del monorepo) para que Gradle reconozca el proyecto.

Desde terminal:
```bash
cd android
./gradlew testDebugUnitTest assembleDebug
```

---

## Documentacion tecnica y trabajo en paralelo

Para alinear automaticamente a cualquier agente de codigo (Antigravity, Claude Code, Codex, etc.) con el flujo del equipo, la raiz y las carpetas `android/` y `backend/` incluyen archivos `AGENTS.md`, `CLAUDE.md` y workflows reutilizables en `.agents/skills/`.

Todo el equipo (6 integrantes: Lider en `backend/internal/shared/` + 1 modulo por persona) y los agentes de codigo deben consultar primero la carpeta `contexto_OR/`:

- [contexto_OR/00_README_CONTEXTO.md](./contexto_OR/00_README_CONTEXTO.md): vision general, stack en Neon, reglas de negocio y asignacion del equipo.
- [contexto_OR/01_ARQUITECTURA_Y_SHARED.md](./contexto_OR/01_ARQUITECTURA_Y_SHARED.md): arquitectura Go modular, regla anti-conflictos, matriz de propiedad de las 73 tablas y especificacion de `internal/shared/`.
- [contexto_OR/02_DOCKER_BD_Y_ENTORNO.md](./contexto_OR/02_DOCKER_BD_Y_ENTORNO.md): entorno centralizado en Neon (`dev`), usuarios de prueba (`Password123!`), gestion de secretos (`SOPS` + `age`), Docker auxiliar (Mailpit/OSRM) y pruebas con telefonos fisicos.
- [contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md](./contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md): alcance detallado de los 6 modulos (`auth_identity`, `routes_trips`, `search_bookings`, `active_trip_gps`, `payments_wallets`, `messaging_safety_support`).
- [contexto_OR/04_CONTRATO_API_Y_TIEMPO_REAL.md](./contexto_OR/04_CONTRATO_API_Y_TIEMPO_REAL.md): contrato REST `/api/v1` y eventos WebSocket `/api/v1/ws`.
- [contexto_OR/05_INTEGRACIONES_MOCK_Y_PRODUCCION.md](./contexto_OR/05_INTEGRACIONES_MOCK_Y_PRODUCCION.md): OSRM, pasarela de pagos mock, verificacion DNI + OTP mock y reemplazo por servicios reales.
- [contexto_OR/06_GUIA_AGENTES_Y_PRUEBAS.md](./contexto_OR/06_GUIA_AGENTES_Y_PRUEBAS.md): flujo Git en paralelo, estandares Go, pruebas de concurrencia contra Neon `dev` y despliegue en la nube.

---

## Nota para despliegue en la nube (Backend)

Al conectar este monorepo con Railway, Render, Fly.io o VPS:
- Configurar **Root Directory = `backend`** (y *watch path* `backend/**`) para que los commits dentro de `android/` o `contexto_OR/` no disparen redeploys innecesarios del servidor.
