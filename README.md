# One Route (Monorepo)

Repositorio oficial unificado de **One Route**: aplicacion movil de transporte compartido por tramos (**Kotlin + Jetpack Compose M3**), backend modular (**Go 1.23+**), base de datos centralizada (**Neon Serverless PostgreSQL 18 + PostGIS**), almacenamiento de objetos (**Cloudflare R2 / S3**). El panel web de revisión operativa vive en el repositorio independiente `dashboard_oneroute`.

---

## Estructura del monorepo

```text
oneroute/
├── AGENTS.md                 # Reglas globales para agentes de IA y flujo del equipo
├── CLAUDE.md                 # Puntero de compatibilidad hacia AGENTS.md y .agents/skills/
├── .sops.yaml                # Reglas SOPS + age para secretos compartidos de dev (solo dev)
├── .agents/skills/           # Workflows reutilizables bajo demanda para agentes
├── android/                  # App movil Kotlin + Jetpack Compose (abrir esta subcarpeta en Android Studio)
│   └── AGENTS.md             # Reglas especificas para pantallas, recursos y builds Android
├── backend/                  # Esquema SQL, migraciones goose, seeds, deploy y backend modular Go
│   ├── AGENTS.md             # Reglas especificas para modulos Go, shared/, Neon y PostGIS
│   ├── db_oneroute.sql       # Esquema base de datos PostgreSQL 18 + PostGIS
│   ├── seed_bd.sql           # Catalogos iniciales obligatorios (PEN, PE, roles, categorias)
│   ├── seed_dev.sql          # Usuarios, revisores, vehiculos y viajes de prueba en dev
│   ├── migrations/           # Migraciones SQL versionadas con goose
│   ├── deploy/compose.yaml   # Docker Compose de la API Go para EC2
│   ├── docker-compose.yml    # Utilidades locales opcionales (Mailpit, OSRM local)
│   ├── .env.example          # Plantilla de variables de entorno
│   └── OneRoute_Documentacion_Avance.docx
├── contexto_OR/              # Documentacion tecnica para el equipo de 6 integrantes y agentes
└── README.md
```

---

## Inicio rapido

### 1. Base de datos centralizada en Neon (`dev`) + Cloudflare R2 + Backend Go (`backend/`)
Todos los integrantes trabajan contra la rama **`dev`** centralizada de **Neon Serverless PostgreSQL 18 + PostGIS** (`oneroute_db`) y almacenamiento compatible con S3 (`public-media` y `private-docs`), con secretos compartidos mediante **SOPS + `age`** (`backend/.env.dev.enc`).

#### Comandos diarios del proyecto (`backend/Makefile`)
Se ejecutan desde `backend/` (`make <comando>`) o desde la raiz (`make -C backend <comando>`):

| Comando | Proposito |
|---|---|
| `make run-dev` | Levanta el API Go en `:8080` inyectando `backend/.env.dev.enc` en memoria RAM (sin `.env` en disco). |
| `make build` | Compila todos los paquetes Go (`go build ./...`). |
| `make test` | Ejecuta pruebas unitarias con detector de carreras (`go test -v -race ./...`). |
| `make test-neon` | Valida conectividad a Neon `dev` (`SELECT 1` + buckets `public-media` y `private-docs`). |
| `make test-integration` | Ejecuta la suite completa de integracion contra Neon `dev`. |
| `make sops-edit` | Edita variables en `backend/.env.dev.enc` re-cifrando automaticamente al guardar. |
| `make sops-updatekeys` | Re-cifra `backend/.env.dev.enc` cuando se agregan o retiran llaves `age1...` en `.sops.yaml`. |
| `make tidy` | Sincroniza `go.mod` y `go.sum`. |

*(Si aun no configuras tu llave `age`, consulta la seccion 7 de [contexto_OR/02_DOCKER_BD_Y_ENTORNO.md](./contexto_OR/02_DOCKER_BD_Y_ENTORNO.md).)*

**Docker auxiliar opcional** (Mailpit para OTPs dev en `http://localhost:8025` o OSRM local):
```bash
cd backend
docker compose up -d
docker compose --profile osrm-local up -d
```

### 2. Aplicacion movil Android (`android/`)
En Android Studio abre la subcarpeta `oneroute/android/` (no la raiz del monorepo). Todo usuario inicia como **pasajero**; para habilitar el modo conductor debe completar la verificacion de DNI (numero y fotos anverso/reverso) y el registro vehicular (placa, licencia, SOAT y tarjeta de propiedad) sujetos a revision en el panel.

Desde terminal:
```bash
cd android
./gradlew testDebugUnitTest assembleDebug --no-daemon
```

### 3. API y dashboard en EC2 (Rocky Linux)

El repositorio `dashboard_oneroute` se clona junto a `oneroute` y se administra con su propio Compose. En el servidor, crea una sola vez la red Docker compartida:

```bash
docker network create --driver bridge --internal oneroute-dashboard
```

- **API móvil** (`api.byglip.dev`) llega por el túnel a `http://127.0.0.1:8090`, puerto `8080` del contenedor.
- **Panel** (`admin.byglip.dev`) llega por el túnel a `http://127.0.0.1:8091`. El Nginx del panel reenvía las rutas que usa a `oneroute-api:8081` en la red Docker. Go verifica la sesión y los roles. El puerto `8081` queda sin publicar en el host.
- El listener móvil devuelve `404` para `/api/v1/admin/` y `/api/v1/internal/`. El proxy del panel solo reenvía las rutas de sesión y administración.

Desde la raíz de `oneroute`, levanta la API con SOPS:

```bash
d=$(mktemp -d)
ln -s "$(realpath backend/.env.dev.enc)" "$d/dev.env"
sops exec-env "$d/dev.env" 'sudo -E docker compose -f backend/deploy/compose.yaml up -d --build api'
unlink "$d/dev.env"
rmdir "$d"
```

Desde `dashboard_oneroute`, ejecuta `docker compose up -d --build`. Si el dashboard anterior de One Route sigue activo, retira ese contenedor primero para liberar el `8091`. Sigue el README del panel para la transición.

---

## Usuarios de desarrollo (`backend/seed_dev.sql`)

Todos los usuarios de prueba en `dev` comparten la contrasena **`Password123!`**:

| Correo | Roles | Uso en pruebas |
|---|---|---|
| `admin@oneroute.pe` | `admin`, `moderador`, `soporte` | Administrador total del panel y gestion de revisores |
| `revisor1@oneroute.pe` | `moderador`, `soporte` | Revisor operativo disponible en cola |
| `revisor2@oneroute.pe` | `moderador`, `soporte` | Segundo revisor operativo disponible en cola |
| `conductor@oneroute.pe` | `pasajero`, `conductor` | Conductor aprobado con vehiculo y billeteras |
| `pasajero1@oneroute.pe` | `pasajero` | Pasajero con DNI verificado |
| `pasajero2@oneroute.pe` | `pasajero` | Pasajero con reserva en prueba |
| `nuevo@oneroute.pe` | `pasajero` | Pasajero nuevo para flujo de postulacion a conductor |

---

## Documentacion tecnica (`contexto_OR/`)

- [contexto_OR/00_README_CONTEXTO.md](./contexto_OR/00_README_CONTEXTO.md): vision general, stack en Neon, reglas de negocio y asignacion del equipo.
- [contexto_OR/01_ARQUITECTURA_Y_SHARED.md](./contexto_OR/01_ARQUITECTURA_Y_SHARED.md): arquitectura Go modular, regla anti-conflictos y propiedad de tablas.
- [contexto_OR/02_DOCKER_BD_Y_ENTORNO.md](./contexto_OR/02_DOCKER_BD_Y_ENTORNO.md): entorno Neon `dev`, usuarios de prueba, `SOPS` + `age` y migraciones `goose`.
- [contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md](./contexto_OR/03_MODULOS_Y_DIVISION_EQUIPO.md): alcance de los 6 modulos (`auth_identity`, `routes_trips`, `search_bookings`, `active_trip_gps`, `payments_wallets`, `messaging_safety_support`).
- [contexto_OR/04_CONTRATO_API_Y_TIEMPO_REAL.md](./contexto_OR/04_CONTRATO_API_Y_TIEMPO_REAL.md): contrato REST `/api/v1` y eventos WebSocket `/api/v1/ws`.
- [contexto_OR/05_INTEGRACIONES_MOCK_Y_PRODUCCION.md](./contexto_OR/05_INTEGRACIONES_MOCK_Y_PRODUCCION.md): OSRM, pasarela mock, verificacion DNI + OTP y reemplazo por produccion.
- [contexto_OR/06_GUIA_AGENTES_Y_PRUEBAS.md](./contexto_OR/06_GUIA_AGENTES_Y_PRUEBAS.md): flujo Git en paralelo, estandares Go y pruebas.
