# One Route - Panel Web de Revision (`dashboard/`)

Panel operativo por usuario para que empleados autorizados (`admin`, `moderador` o `soporte`) reciban asignaciones segun disponibilidad, inspeccionen documentos privados en Cloudflare R2 (`private-docs`) y resuelvan postulaciones de conductor, verificaciones de DNI, reclamos de viaje y tickets de soporte.

## Funcionamiento de colas y permisos

- **Asignacion automatica por disponibilidad:** Al ingresar un DNI, una postulacion de conductor, un reclamo o un ticket de soporte, el backend selecciona automaticamente al revisor activo disponible con menor carga activa (`carga_activa < max_pendientes`). Si todos estan en pausa o llenos, el caso queda en cola sin asignar y se despacha en orden FIFO en cuanto algun revisor se active o libere cupo.
- **Vista por usuario (`scope=mine`):** Cada `moderador` o `soporte` ve y dictamina unicamente las solicitudes, reclamos y tickets asignados a su cuenta, y puede pausar o reactivar su disponibilidad desde la barra superior.
- **Control administrativo (`admin`):** Ademas de revisar casos asignados, el administrador inicia por defecto viendo todos los casos (`Todas`) y puede filtrar por `Mis asignaciones` o `En cola`, reasignar solicitudes, reclamos o tickets entre revisores, y registrar nuevos empleados con permisos del panel en la pestana **Equipo revisor**.
- **Pestana `Tickets de soporte`:** Permite listar y filtrar tickets (`Pendientes`, `Resueltos`, `Cerrados`, `Todos`), inspeccionar datos del solicitante e historial de mensajes distinguiendo notas `[Interno]` y respuestas publicas, reasignar tickets (`admin`) y responder o actualizar su estado (`en_proceso`, `esperando_usuario`, `resuelto`, `cerrado`).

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

Al iniciar sesion via proxy (`admin.byglip.dev` o Docker), no se solicita URL de API: el panel se conecta automaticamente mediante `/api/v1` hacia el backend interno a traves de Nginx.

## Ejecutar localmente sin Docker

```bash
python3 -m http.server 8085 -d dashboard
```

Abre `http://localhost:8085`: al ejecutarse en el puerto `8085`, el panel apunta automaticamente a `http://localhost:8080/api/v1` (asegurate de incluir `http://localhost:8085` en `CORS_ALLOWED_ORIGINS` del backend).

## Cuentas de revisores en desarrollo (`backend/seed_dev.sql`)

Todas comparten la contrasena `Password123!`:
- `admin@oneroute.pe` (`admin`, `moderador`, `soporte`)
- `revisor1@oneroute.pe` (`moderador`, `soporte`)
- `revisor2@oneroute.pe` (`moderador`, `soporte`)
