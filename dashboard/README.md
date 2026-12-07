# One Route - Panel Web de Revision (`dashboard/`)

Panel operativo por usuario para que empleados autorizados (`admin`, `moderador` o `soporte`) reciban asignaciones segun disponibilidad, inspeccionen documentos privados en Cloudflare R2 (`private-docs`) y resuelvan postulaciones de conductor, verificaciones de DNI y reclamos de viaje.

## Funcionamiento de colas y permisos

- **Asignacion automatica por disponibilidad:** Al ingresar un DNI, una postulacion de conductor o un reclamo, el backend selecciona automaticamente al revisor activo disponible con menor carga activa (`carga_activa < max_pendientes`). Si todos estan en pausa o llenos, el caso queda en cola sin asignar y se despacha en orden FIFO en cuanto algun revisor se active o libere cupo.
- **Vista por usuario (`scope=mine`):** Cada `moderador` o `soporte` ve y dictamina unicamente las solicitudes y reclamos asignados a su cuenta, y puede pausar o reactivar su disponibilidad desde la barra superior.
- **Control administrativo (`admin`):** Ademas de revisar casos asignados, el administrador puede consultar la cola sin asignar (`En cola`) y el listado global (`Todas`), reasignar solicitudes o reclamos entre revisores, y registrar nuevos empleados con permisos del panel en la pestana **Equipo revisor**.

## Ejecutar en Docker junto a la API (EC2 / Staging)

El servicio `dashboard` esta incluido en [backend/deploy/compose.yaml](../backend/deploy/compose.yaml) escuchando en `127.0.0.1:8091:80` y reenviando `/api/` al contenedor interno `api:8080`:

```bash
d=$(mktemp -d) && ln -s "$(realpath backend/.env.dev.enc)" "$d/dev.env" && sops exec-env "$d/dev.env" 'docker compose -f backend/deploy/compose.yaml up -d --build'; rm -rf "$d"
```

Para publicarlo con Cloudflare Tunnel en un subdominio separado (ejemplo `admin.byglip.dev`):
- Subdomain: `admin`
- Domain: `byglip.dev`
- Path: vacio
- Service: `HTTP` -> `127.0.0.1:8091`

Al iniciar sesion via proxy (`admin.byglip.dev`), deja vacio el campo **URL base de API**.

## Ejecutar localmente sin Docker

```bash
python3 -m http.server 8085 -d dashboard
```

Abre `http://localhost:8085` y coloca como URL base de API `http://localhost:8080` (o `https://api.byglip.dev`), asegurandote de incluir `http://localhost:8085` en `CORS_ALLOWED_ORIGINS` del backend.

## Cuentas de revisores en desarrollo (`backend/seed_dev.sql`)

Todas comparten la contrasena `Password123!`:
- `admin@oneroute.pe` (`admin`, `moderador`, `soporte`)
- `revisor1@oneroute.pe` (`moderador`, `soporte`)
- `revisor2@oneroute.pe` (`moderador`, `soporte`)
