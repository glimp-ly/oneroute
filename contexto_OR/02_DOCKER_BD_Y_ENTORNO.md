# Entorno Centralizado en Neon (BD + S3), Seeds, SOPS y Docker Auxiliar

Este documento explica cómo trabaja todo el equipo contra la base de datos centralizada **Neon Serverless PostgreSQL 18 + PostGIS** y **Neon Object Storage (S3)** en la rama **`dev`**, los datos precargados en `backend/seed_bd.sql` y `backend/seed_dev.sql`, los servicios locales opcionales en `backend/docker-compose.yml` (Mailpit y OSRM), la gestión de secretos con **`SOPS` + `age`** y cómo conectarse desde **teléfonos Android físicos**.

---

## 1. Infraestructura centralizada en Neon (`dev`) y Docker auxiliar opcional

Ya **no se ejecuta PostgreSQL ni MinIO local en Docker**. Todo el equipo de 6 integrantes comparte una única rama **`dev`** centralizada en Neon (`oneroute_db`, PostgreSQL 18 + PostGIS + `pgcrypto`, región `aws-us-east-1`):

| Componente | Proveedor / Ubicación | Propósito |
|---|---|---|
| **Base de Datos (`dev`)** | **Neon Serverless PostgreSQL 18 + PostGIS** | Base centralizada compartida por todo el equipo (73 tablas, 17 índices `GIST`, 23 triggers, 16 funciones, 4 vistas). Runtime con `DATABASE_URL` (`-pooler`); migraciones con `DATABASE_URL_DIRECT`. |
| **Bucket público S3** | **Neon Object Storage (`public-media`)** | Avatares y fotos públicas de vehículo mediante URLs firmadas PUT y descarga pública HTTPS. |
| **Bucket privado S3** | **Neon Object Storage (`private-docs`)** | DNI, documentos de conductor, evidencias y adjuntos privados, accesibles solo mediante presigned GET URLs cortas (`1–5 min`, `Content-Disposition: attachment`). |
| `mailpit` *(opcional en Docker)* | `axllent/mailpit:latest` (`1025`, `8025`) | Servidor SMTP local opcional para inspeccionar correos/OTP en UI web (`http://localhost:8025`). Sin Mailpit, Go igual imprime los códigos en logs (`DEV_OTP_GENERATED`). |
| `osrm` *(opcional en Docker)* | `ghcr.io/project-osrm/osrm-backend:latest` (`5000`) | Motor de ruteo local bajo `profiles: ["osrm-local"]`. Por defecto el proyecto usa `ROUTING_PROVIDER=osrm_public`. |

---

## 2. Esquema inicial, seeds y migraciones (`goose`)

El esquema base y los datos iniciales ya viven cargados de forma centralizada en la rama **`dev`** de Neon (y el esquema + catálogos base en `production`):

1. `backend/db_oneroute.sql`: extensiones (`pgcrypto`, `postgis`), funciones, **73 tablas**, **60 índices** (17 `GIST` + 43 B-tree), **23 triggers** y **4 vistas**.
2. `backend/seed_bd.sql`: catálogos base obligatorios (`PEN`, `PE`, 5 roles, 4 métodos de pago, categorías de incidentes/reportes/notificaciones, tarifa de comisión inicial 10% y 19 parámetros en `configuracion`).
3. `backend/seed_dev.sql`: usuarios, vehículos, documentos, 3 billeteras, rutas en Lima, un viaje publicado, reserva confirmada, solicitud pendiente, chat y cupón `BIENVENIDO20`.

> **Importante:**
> - **Nunca** ejecutar `seed_dev.sql` ni pruebas contra `production`.
> - **Nunca** reiniciar ni borrar datos ajenos en la rama compartida `dev`; todo test de integración debe ejecutarse dentro de una transacción con `ROLLBACK` o crear fixtures con UUID único y eliminarlos en `t.Cleanup`.
> - Todo cambio futuro de esquema debe crearse como migración SQL versionada con **`goose`** en `backend/migrations/*.sql` usando `DATABASE_URL_DIRECT` (nunca ediciones manuales por GUI/DBeaver).

### Ejecución de migraciones versionadas

Con [Goose v3.29.0](https://github.com/pressly/goose/releases/tag/v3.29.0) instalado, usa `bash backend/scripts/migrate.sh validate` para revisar los archivos sin conectar a Neon. Para `status` y `up`, configura `NEON_MIGRATION_HOST` con el host directo de la rama verificado en la consola de Neon e inyecta `DATABASE_URL_DIRECT` a través de SOPS en `dev` o Secrets Manager en el job de despliegue. El script rechaza conexiones pooled y destinos que no coinciden con el host esperado. La primera ejecución de `status` puede inicializar la tabla de versiones y necesita permisos de migración.

```bash
sops exec-env --input-type dotenv backend/.env.dev.enc 'bash backend/scripts/migrate.sh status'
sops exec-env --input-type dotenv backend/.env.dev.enc 'bash backend/scripts/migrate.sh up'
```

El ejecutor requiere al menos una migración SQL aprobada en `backend/migrations/`. En las ramas inicializadas, verifica primero que el esquema y los catálogos coincidan con los archivos base y aplica solo los cambios versionados pendientes. Para una base vacía, el líder incorpora el esquema y los catálogos una sola vez según el proceso de inicialización del proyecto. En AWS, ejecuta `up` como job separado de la tarea API con las credenciales directas de la rama correspondiente y con aprobación de release. Ejecuta un solo job de migración a la vez por rama.

### Verificación rápida de conectividad contra Neon (`dev`)
```bash
cd backend
make test-neon        # Ejecuta SELECT 1 en Neon dev + prueba PUT/GET/DELETE en public-media y private-docs
make test-integration # Ejecuta la suite de integracion completa contra Neon dev
```

---

## 3. Usuarios y datos precargados en `seed_dev.sql`

Todos los usuarios de prueba comparten la contraseña **`Password123!`** (hasheada con `crypt('Password123!', gen_salt('bf', 10))`, compatible con `golang.org/x/crypto/bcrypt`).

| Correo | Nombre | Roles | Estado clave | UUID fijo |
|---|---|---|---|---|
| `admin@oneroute.pe` | Admin Plataforma | `admin`, `soporte`, `moderador` | Operador interno disponible para revision | `10000000-0000-0000-0000-000000000001` |
| `conductor@oneroute.pe` | Mateo Mendoza Valdez | `pasajero`, `conductor` | DNI y perfil conductor **aprobados**, vehículo `ABC-782` aprobado (4 plazas), licencia + SOAT + tarjeta propiedad aprobados. Billeteras: Pasajero `S/ 45`, Ganancias `S/ 845`, Comisiones `S/ 35`. | `10000000-0000-0000-0000-000000000002` |
| `pasajero1@oneroute.pe` | Lucía Paredes Quispe | `pasajero` | DNI **aprobado**, saldo pasajero `S/ 60`, tiene **1 reserva confirmada** (`RESDEV01`) con chat activo. | `10000000-0000-0000-0000-000000000003` |
| `pasajero2@oneroute.pe` | Diego Valdés Torres | `pasajero` | DNI **aprobado**, saldo pasajero `S/ 30`, tiene **1 solicitud pendiente** para probar aceptación/rechazo. | `10000000-0000-0000-0000-000000000004` |
| `nuevo@oneroute.pe` | Sofía Rojas Chávez | `pasajero` | **Sin verificar DNI** (`identidad_verificada = FALSE`) para postular como conductora. | `10000000-0000-0000-0000-000000000005` |
| `revisor1@oneroute.pe` | Carlos Salazar Rios | `moderador`, `soporte` | Revisor interno disponible (`max_pendientes = 10`) | `10000000-0000-0000-0000-000000000006` |
| `revisor2@oneroute.pe` | Valeria Quispe Leon | `moderador`, `soporte` | Revisor interno disponible (`max_pendientes = 10`) | `10000000-0000-0000-0000-000000000007` |

Otros datos listos:
- **Viaje publicado:** `32000000-0000-0000-0000-000000000001` (`RTDEV001`), ruta `Miraflores → San Isidro`, `precio_asiento_completo = 24.00`, `capacidad_total = 3`.
- **Cupón de descuento:** código `BIENVENIDO20` (20%, tope `S/ 10.00`).

---

## 4. Configuración de `.env.example` y variables de Neon

El archivo `backend/.env.example` documenta todas las variables requeridas. En equipo **`dev`**, estas variables se distribuyen cifradas en `backend/.env.dev.enc` mediante **`SOPS` + `age`** (ver sección 7) para que nadie guarde secretos en texto plano ni los suba a Git.

| Grupo | Variables clave | Descripción |
|---|---|---|
| **App** | `APP_ENV`, `APP_PORT`, `APP_TIMEZONE` | Puerto del API Go (`8080`) y zona horaria oficial (`America/Lima`) para plazos de 7 días calendario. |
| **Neon DB** | `DATABASE_URL`, `DATABASE_URL_DIRECT` | `DATABASE_URL` (`-pooler` + `sslmode=require`) para runtime en Neon; `DATABASE_URL_DIRECT` (sin `-pooler`) solo para migraciones `goose` y `pg_dump`. |
| **JWT** | `JWT_ACCESS_SECRET`, `JWT_REFRESH_SECRET`, `JWT_ACCESS_TTL_MINUTES`, `JWT_REFRESH_TTL_DAYS` | Access token corto (15 min) y refresh token rotativo (30 días). |
| **Neon S3** | `STORAGE_PROVIDER=s3`, `S3_ENDPOINT`, `S3_REGION`, `S3_ACCESS_KEY_ID`, `S3_SECRET_ACCESS_KEY`, `S3_PUBLIC_BUCKET`, `S3_PRIVATE_BUCKET`, `S3_PUBLIC_URL`, `S3_USE_PATH_STYLE` | Conexión S3 a los buckets de Neon (`public-media` y `private-docs`). |
| **OSRM** | `ROUTING_PROVIDER`, `OSRM_BASE_URL`, `OSRM_LOCAL_URL` | `osrm_public` por defecto (sin descargas). Cambiar a `osrm_local` si se levanta el contenedor opcional `osrm`. |
| **Mocks Dev** | `PAYMENT_PROVIDER`, `IDENTITY_PROVIDER`, `OTP_PROVIDER`, `PUSH_PROVIDER` | Todos configurados en modo `mock`/`mailpit_console` para trabajar sin tarjetas ni APIs de pago. |
| **Scheduler** | `SCHEDULER_ENABLED` | `false` por defecto en `dev` para permitir *scale-to-zero* en Neon Free Tier; activar `true` al probar jobs en vivo o en producción. |
| **Nube / Móvil** | `CLOUD_PUBLIC_API_URL` | URL HTTPS pública cuando se despliegue para pruebas con teléfonos físicos. |

---

## 5. Cómo activar OSRM local con mapa de Perú (Opcional post-MVP)

Para evitar límites de tasa del servidor público de OSRM en pruebas intensivas o en producción:

```bash
mkdir -p osrm-data
# 1. Descargar extracto OSM de Perú (~150 MB)
curl -L -o osrm-data/peru-latest.osm.pbf https://download.geofabrik.de/south-america/peru-latest.osm.pbf
# 2. Preprocesar con algoritmo MLD
docker run --rm -t -v "$PWD/osrm-data:/data" ghcr.io/project-osrm/osrm-backend osrm-extract -p /opt/car.lua /data/peru-latest.osm.pbf
docker run --rm -t -v "$PWD/osrm-data:/data" ghcr.io/project-osrm/osrm-backend osrm-partition /data/peru-latest.osrm
docker run --rm -t -v "$PWD/osrm-data:/data" ghcr.io/project-osrm/osrm-backend osrm-customize /data/peru-latest.osrm
# 3. Levantar perfil local y cambiar ROUTING_PROVIDER=osrm_local en .env
docker compose --profile osrm-local up -d
```

---

## 6. Pruebas con teléfonos Android físicos y despliegue en nube

- **Emulador Android:** usa `http://10.0.2.2:8080/api/v1` (apunta al `localhost` de la PC).
- **Teléfonos físicos:** configura `API_BASE_URL` y `WS_URL` con la dirección HTTPS/WSS de la demo. La configuración Android actual limita HTTP a loopback y al host del emulador. Los teléfonos acceden directamente a imágenes públicas y URLs firmadas de Neon Object Storage por HTTPS.
- **Backend en AWS:** usa la rama `dev` y sus buckets para la demo privada. Reserva la rama `production` para el entorno de producción. Sigue la [guía de despliegue en AWS](06_GUIA_AGENTES_Y_PRUEBAS.md#52-despliegue-de-oneroute-en-aws) para configurar ECS, el balanceador y la aplicación Android.

---

## 7. Gestión de secretos en equipo (`SOPS` + `age`)

Para compartir las credenciales de desarrollo (**únicamente entorno `dev`**, rama `dev` en Neon PostgreSQL 18 + S3 Object Storage) entre los 6 integrantes sin pagar un gestor SaaS ni dar acceso de consola Neon a todo el equipo, el repositorio utiliza **SOPS** + **`age`** sobre el archivo cifrado `backend/.env.dev.enc`.

### 7.1 Alcance y principio de seguridad

- **Solo `dev` va en Git (cifrado):** `backend/.env.dev.enc` contiene únicamente variables de desarrollo cifradas con AES-256-GCM y las llaves públicas `age` del equipo definidas en `.sops.yaml`.
- **Aislamiento estricto de `production`:** las credenciales de **`production` NUNCA se guardan en el repositorio** (ni siquiera cifradas con SOPS). Deben vivir exclusivamente en las variables de entorno del servidor/hosting o en *GitHub Actions Secrets* administrados por 1 o 2 responsables.
- **Cero secretos en texto plano en disco durante el uso diario:** `.env` y `.env.dev` están ignorados en `.gitignore`. Los objetivos del `Makefile` inyectan las variables descifradas directamente en memoria RAM al proceso Go o contenedor Docker.

### 7.2 Instalación de herramientas (`age` y `sops`)

| Sistema operativo | Comando de instalación |
|---|---|
| **Windows (PowerShell)** | `winget install FiloSottile.age Mozilla.SOPS` |
| **macOS (Homebrew)** | `brew install age sops` |
| **Linux (Ubuntu/Debian)** | `sudo apt-get update && sudo apt-get install -y age sops` *(si `sops` no está en `apt`, descargar el binario oficial desde GitHub Releases de `getsops/sops` en `/usr/local/bin/sops`)* |

Verificar instalación en una nueva terminal:

```bash
age --version && sops --version
```

### 7.3 Generación de llaves por integrante (una sola vez)

Cada uno de los 6 integrantes genera su propio par de llaves en su computadora personal. La llave privada permanece local y la llave pública (`age1...`) se envía al líder técnico.

**Linux / macOS:**

```bash
mkdir -p ~/.config/sops/age
age-keygen -o ~/.config/sops/age/keys.txt
chmod 600 ~/.config/sops/age/keys.txt
grep '^# public key:' ~/.config/sops/age/keys.txt
```

**Windows (PowerShell):**

```powershell
$ageDir = Join-Path $env:APPDATA "sops\age"
New-Item -ItemType Directory -Force -Path $ageDir | Out-Null
$keysFile = Join-Path $ageDir "keys.txt"
age-keygen -o $keysFile
Select-String -Path $keysFile -Pattern '^# public key:'
```

> **Advertencia:** el archivo `keys.txt` contiene tu llave privada (`AGE-SECRET-KEY-...`). **Nunca** lo compartas por chat/correo, **nunca** lo copies dentro del repositorio y realiza un respaldo personal seguro (por ejemplo en tu gestor de contraseñas). Al líder solo se le entrega la línea que empieza con `age1...`.

### 7.4 Configuración inicial y cifrado (Líder técnico)

1. Abrir `.sops.yaml` en la raíz del repositorio y reemplazar los 6 marcadores `REPLACE_WITH_AGE_PUBLIC_KEY_INTEGRANTE_N` por las llaves públicas `age1...` reales de los 6 integrantes.
2. En `backend/`, preparar el archivo temporal `.env.dev` a partir de `.env.example` con las credenciales de la rama Neon **`dev`** y las llaves S3 de `dev` (nunca `production`).
3. Cifrar el archivo en formato `dotenv` y eliminar inmediatamente el archivo en texto plano:

```bash
cd backend
make sops-encrypt
rm -f .env.dev
```

*(Equivalente sin `make`: `sops -e --input-type dotenv --output-type dotenv .env.dev > .env.dev.enc && rm -f .env.dev`.)*

4. **Verificación obligatoria antes de `git add`:** inspeccionar `backend/.env.dev.enc` (o `git diff`) para comprobar que los nombres de variables son legibles pero **todos** los valores están envueltos en `ENC[AES256_GCM,...]` y existe el bloque final `sops:` con los destinatarios `age`. Recién entonces commitear `.sops.yaml` y `backend/.env.dev.enc` en `develop`.

### 7.5 Flujo diario del equipo (en memoria, sin `.env` en disco)

Una vez que `.sops.yaml` y `backend/.env.dev.enc` están en `develop` (y cada integrante tiene su `keys.txt` en la ruta de la sección 7.3), todo el equipo usa los comandos diarios definidos a nivel de proyecto en `backend/Makefile`. Puedes ejecutarlos dentro de `backend/` (`make <comando>`) o desde la raíz del monorepo (`make -C backend <comando>`):

| Comando | Qué hace |
|---|---|
| `make run-dev` | Levanta el API Go en `:8080` inyectando `backend/.env.dev.enc` solo en RAM (sin `.env` en disco). |
| `make build` | Compila todos los paquetes Go (`go build ./...`). |
| `make test` | Ejecuta las pruebas unitarias Go con `-race`. |
| `make test-neon` | Prueba conectividad a Neon `dev` (`SELECT 1` + `public-media` y `private-docs`). |
| `make test-integration` | Ejecuta la suite completa de integración contra Neon `dev`. |
| `make sops-edit` | Abre `backend/.env.dev.enc` para editar variables y lo re-cifra al cerrar. |
| `make sops-updatekeys` | Re-cifra `backend/.env.dev.enc` al agregar o quitar llaves `age1...` en `.sops.yaml`. |

En Windows sin GNU `make` (o si tienes Go instalado directamente en tu sistema sin Docker), puedes ejecutar vía Git Bash / WSL o inyectar el entorno directo en PowerShell/terminal desde `backend/`:

```bash
sops exec-env --input-type dotenv .env.dev.enc "go run ./cmd/api"
```

### 7.6 Salida de un integrante y rotación obligatoria

Si un integrante deja el equipo o compromete su equipo personal:

1. **Retirar su acceso en `.sops.yaml`:** eliminar su llave `age1...` de `.sops.yaml` en la raíz.
2. **Re-cifrar `backend/.env.dev.enc`:**
   ```bash
   cd backend
   make sops-updatekeys
   ```
3. **Rotar obligatoriamente todos los secretos de `dev`:** restablecer la contraseña del rol en la rama Neon `dev`, rotar las llaves S3 de `dev` y generar nuevos `JWT_ACCESS_SECRET` / `JWT_REFRESH_SECRET` locales; luego actualizarlos con `make sops-edit`. Retirar una llave solo impide leer cambios futuros, por lo que rotar las credenciales existentes es obligatorio.

### 7.7 Reglas anti-filtración (equipo y agentes de IA)

- **Prohibido** ejecutar `sops -d` hacia terminal/stdout, logs de CI o archivos planos guardados dentro del proyecto.
- **Prohibido** subir o dejar sin borrar `.env`, `.env.dev`, `.env.local` o `keys.txt`.
- **Prohibido** permitir que un agente de IA lea `~/.config/sops/age/keys.txt` (`%AppData%\sops\age\keys.txt`), ejecute `sops -d` en texto visible o imprima valores de `DATABASE_URL`, `DATABASE_URL_DIRECT`, llaves S3 o secretos JWT.
- Si por error alguien ejecuta `make run-dev` sin tener `keys.txt` configurado o sin su llave en `.sops.yaml`, el proceso fallará antes de arrancar Docker sin exponer secretos.
