# Ola P1 de Optimizaciones: Backend Go, Android Compose y Dashboard Operativo

- **Ola:** P1 (`perf`)
- **Commit:** `1f5cfebdaa36e7e5cea1caedc60459195402bc00` (`1f5cfeb`)
- **Mensaje de commit:** `perf: apply P1 optimization wave across backend, android, and dashboard`
- **Fecha del commit:** `2026-12-08 08:38:48 -0500`
- **Rama:** `develop`
- **Alcance:** 27 archivos modificados (`+2823` inserciones, `-741` eliminaciones) en `backend/`, `android/` y `dashboard/`.

## Resumen e Impacto

La Ola P1 ataca cuellos de botella de latencia, contencion de conexiones y locks en PostgreSQL/Neon, sobrecarga de red en el arranque movil y re-composiciones innecesarias en Jetpack Compose, ademas de hardening y eficiencia en el dashboard administrativo:

1. **Consultas PostGIS y fechas SARGable:** habilita el uso efectivo de indices B-Tree en `viaje.salida_programada_at` e indices GIST en `viaje.ruta_operativa`, eliminando evaluaciones geometricas redundantes (`ST_LineLocatePoint`).
2. **Transacciones cortas sin CPU ni red externa dentro de `FOR UPDATE`:** extrae lecturas de cotizacion (`QuoteTrip`), cobros a pasarela externa (`ChargeDigital`) y hashing/verificacion `bcrypt` fuera de `db.WithTx`.
3. **Auth Snapshot consolidado con cache TTL de 15 s:** reduce de multiples round-trips SQL por request autenticado (sesion, roles, identidad, conductor, restricciones) a una sola consulta `queryAuthSnapshot` cacheada hasta 15 s en memoria (maximo 2048 entradas) e invalidable por sesion o usuario.
4. **Descompresion de rafagas HTTP en Android y single-flight en Dashboard:** evita peticiones duplicadas en login, busquedas recientes (TTL 10 s), re-lanzamiento accidental de `markArrived`, refreshes concurrentes de JWT (`refreshSessionPromise`) y dobles envios en formularios (`state.busy`).
5. **Estabilidad Compose y Shimmer sin overdraw:** elimina `Modifier.composed`, centraliza la animacion del skeleton en `LocalShimmerProgress` con `drawBehind`, agrega `@Stable` + 7 `derivedStateOf` en `AppState`, memoriza `openAppMenu` y oculta el contenido subyacente con `graphicsLayer { alpha = ... }`.
6. **SQL administrativo en una pasada y Nginx sin privilegios:** consolida 14 subconsultas de resumen en 5 CTEs con `COUNT(*) FILTER`, elimina `INSERT` en `GET /admin/availability`, factoriza cargas en `CROSS JOIN LATERAL` y migra el contenedor del dashboard a `nginxinc/nginx-unprivileged:1.27-alpine` en el puerto `8080`.
7. **Fluidez y limpieza PII en Dashboard:** aplica debounce de 180 ms al buscador, muta la seleccion `.selected` sin reconstruir todo el `tbody` y limpia nodos DOM e inputs sensibles en `clearSession()`.

---

## Indice de Optimizaciones

| ID | Titulo | Modulos / Capas Afectadas | Archivos Clave en `1f5cfeb` |
|---|---|---|---|
| P1-1 | PostGIS SearchTrips e Indices GIST / Fechas SARGable | Backend (`search_bookings`) | `backend/internal/modules/search_bookings/repository.go`, `service_test.go` |
| P1-2 | Sacar `QuoteTrip`, `ChargeDigital` y `bcrypt` fuera de transacciones `FOR UPDATE` | Backend (`search_bookings`, `payments_wallets`, `auth_identity`) | `search_bookings/repository.go`, `search_bookings/service.go`, `payments_wallets/payments.go`, `auth_identity/service.go`, `account.go`, `google.go` |
| P1-3 | Auth Snapshot Consolidado + Cache TTL 15 s | Backend (`shared/auth`) | `backend/internal/shared/auth/middleware.go`, `auth_test.go` |
| P1-4 | Rafaga HTTP en Login Android y Guardas/Single-flight en Dashboard | Android (`core/navigation`, `data/remote`, `feature/*`), Dashboard | `PaymentsController.kt`, `AppNavHost.kt`, `BookingsController.kt`, `HomeScreen.kt`, `SearchTripsScreen.kt`, `RoutesController.kt`, `TripOperationsModals.kt`, `dashboard/app.js` |
| P1-5 | Compose Stability y Shimmer Sin Overdraw | Android (`core/navigation`, `core/components`) | `AppNavHost.kt`, `AppState.kt`, `SkeletonLoading.kt` |
| P1-6 | Admin SQL Consolidado + Nginx Unprivileged No-Root | Backend (`auth_identity`), Dashboard, Deploy | `admin_review.go`, `reviewer_queue.go`, `dashboard/Dockerfile`, `nginx-main.conf`, `nginx.conf`, `backend/deploy/compose.yaml` |
| P1-7 | Dashboard Debounce, Seleccion Incremental y Limpieza PII/DOM | Dashboard | `dashboard/app.js` |

---

## P1-1: PostGIS SearchTrips e Indices GIST / Fechas SARGable

### Problema que existia

Las consultas de busqueda de viajes (`listSearchSpatialSQL` y `listSearchOpenSQL`) aplicaban transformaciones de zona horaria directamente sobre la columna indexada (`DATE(v.salida_programada_at AT TIME ZONE 'America/Lima')`), dependian de un radio dinamico `v.desvio_maximo_km * 1000.0` que dificultaba que el planificador aprovechara el indice espacial GIST como prefiltro rapido, y calculaban `ST_LineLocatePoint(...)` tres veces por fila en `candidates` (una para `p_frac`, otra para `d_frac` y cuatro llamadas repetidas dentro de `ST_LineSubstring`).

### Como se manifestaba

- Escaneos secuenciales o filtrados costosos sobre `viaje` al buscar por fecha en `America/Lima`.
- Mayor uso de CPU en PostgreSQL al recalcular `ST_LineLocatePoint` multiples veces sobre `v.ruta_operativa::geometry` por cada viaje candidato, incluso antes de descartar viajes cuyo orden de recogida/descenso era invalido.
- Presion de latencia en el endpoint de busqueda espacial (`GET /api/v1/trips/search`).

### Como se soluciono

1. Se agrego `parseLimaDateRange(raw string)` usando `sync.Once` (`getLimaLocation()`) para convertir `YYYY-MM-DD` en un rango semicerrado SARGable `[inicio, fin)` en zona `America/Lima` (`salida_programada_at >= $6 AND salida_programada_at < $7` en espacial; `$2` y `$3` en busqueda abierta).
2. En `listSearchSpatialSQL` se anadieron dos predicados `ST_DWithin` con cota constante `50000.0` metros (50 km) para habilitar el prefiltro por indice GIST antes del filtro fino con `v.desvio_maximo_km * 1000.0`.
3. Se dividio el CTE `candidates` en dos pasos: `geo_matched` (que proyecta `p_frac` y `d_frac` una sola vez) y `candidates` (que filtra `g.p_frac >= g.fraccion_avance_ruta AND g.d_frac > g.p_frac` y reutiliza `LEAST(g.p_frac, g.d_frac)` y `GREATEST(g.p_frac, g.d_frac)` dentro de `ST_LineSubstring`).

### Antes y Despues (archivos y lineas exactas del commit `1f5cfeb`)

**Archivo:** [repository.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/search_bookings/repository.go)

- Hunk `@@ -18,13 +19,53 @@`: incorporacion de `parseLimaDateRange` y cache de zona horaria con `sync.Once`:

```go
var (
	limaLocationOnce sync.Once
	limaLocation     *time.Location
	limaLocationErr  error
)

func getLimaLocation() (*time.Location, error) {
	limaLocationOnce.Do(func() {
		limaLocation, limaLocationErr = time.LoadLocation(limaTimezone)
	})
	return limaLocation, limaLocationErr
}

// parseLimaDateRange convierte una fecha YYYY-MM-DD en el rango SARGable [inicio, fin)
// en zona horaria America/Lima para consultar viaje.salida_programada_at.
func parseLimaDateRange(raw string) (*time.Time, *time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil, nil
	}
	loc, err := getLimaLocation()
	if err != nil {
		return nil, nil, err
	}
	start, err := time.ParseInLocation("2006-01-02", trimmed, loc)
	if err != nil {
		return nil, nil, err
	}
	end := start.AddDate(0, 0, 1)
	return &start, &end, nil
}
```

- Hunks `@@ -75,7 +116,7 @@`, `@@ -106,23 +147,11 @@`, `@@ -132,10 +161,58 @@`, `@@ -164,8 +241,6 @@`, `@@ -206,11 +281,15 @@` (Antes vs Despues en `listSearchSpatialSQL` y `searchTripsSpatial`):

```sql
-- ANTES (candidates):
		ST_LineLocatePoint(v.ruta_operativa::geometry, pts.pickup_geog::geometry)::double precision AS p_frac,
		ST_LineLocatePoint(v.ruta_operativa::geometry, pts.dropoff_geog::geometry)::double precision AS d_frac,
		(ST_Distance(v.ruta_operativa, pts.pickup_geog) / 1000.0)::double precision AS p_detour_km,
		(ST_Distance(v.ruta_operativa, pts.dropoff_geog) / 1000.0)::double precision AS d_detour_km,
		(ST_Length(
			ST_LineSubstring(
				v.ruta_operativa::geometry,
				LEAST(
					ST_LineLocatePoint(v.ruta_operativa::geometry, pts.pickup_geog::geometry),
					ST_LineLocatePoint(v.ruta_operativa::geometry, pts.dropoff_geog::geometry)
				),
				GREATEST(
					ST_LineLocatePoint(v.ruta_operativa::geometry, pts.pickup_geog::geometry),
					ST_LineLocatePoint(v.ruta_operativa::geometry, pts.dropoff_geog::geometry)
				)
			)::geography
		) / 1000.0)::double precision AS seg_km
...
	  AND ($6 = '' OR DATE(v.salida_programada_at AT TIME ZONE 'America/Lima') = NULLIF($6, '')::date)
	  AND ST_DWithin(v.ruta_operativa, pts.pickup_geog, v.desvio_maximo_km * 1000.0)
	  AND ST_DWithin(v.ruta_operativa, pts.dropoff_geog, v.desvio_maximo_km * 1000.0)
...
LIMIT $7 OFFSET $8;
```

```sql
-- DESPUES (geo_matched -> candidates):
geo_matched AS (
	SELECT
		...
		v.ruta_operativa,
		ST_LineLocatePoint(v.ruta_operativa::geometry, pts.pickup_geog::geometry)::double precision AS p_frac,
		ST_LineLocatePoint(v.ruta_operativa::geometry, pts.dropoff_geog::geometry)::double precision AS d_frac,
		(ST_Distance(v.ruta_operativa, pts.pickup_geog) / 1000.0)::double precision AS p_detour_km,
		(ST_Distance(v.ruta_operativa, pts.dropoff_geog) / 1000.0)::double precision AS d_detour_km
	FROM viaje v
	...
	WHERE v.estado IN ('publicado', 'en_curso')
	  AND v.acepta_reservas = TRUE
	  AND v.ruta_operativa IS NOT NULL
	  AND ($6::timestamptz IS NULL OR (v.salida_programada_at >= $6 AND v.salida_programada_at < $7))
	  AND ST_DWithin(v.ruta_operativa, pts.pickup_geog, 50000.0)
	  AND ST_DWithin(v.ruta_operativa, pts.dropoff_geog, 50000.0)
	  AND ST_DWithin(v.ruta_operativa, pts.pickup_geog, v.desvio_maximo_km * 1000.0)
	  AND ST_DWithin(v.ruta_operativa, pts.dropoff_geog, v.desvio_maximo_km * 1000.0)
),
candidates AS (
	SELECT
		...,
		(ST_Length(
			ST_LineSubstring(
				g.ruta_operativa::geometry,
				LEAST(g.p_frac, g.d_frac),
				GREATEST(g.p_frac, g.d_frac)
			)::geography
		) / 1000.0)::double precision AS seg_km
	FROM geo_matched g
	WHERE g.p_frac >= g.fraccion_avance_ruta
	  AND g.d_frac > g.p_frac
),
...
LIMIT $8 OFFSET $9;
```

- Hunks `@@ -286,7 +365,7 @@` y `@@ -327,10 +406,14 @@` en `listSearchOpenSQL` y `searchTripsOpen`:

```sql
-- ANTES:
	  AND ($2 = '' OR DATE(v.salida_programada_at AT TIME ZONE 'America/Lima') = NULLIF($2, '')::date)
...
LIMIT $3 OFFSET $4;

-- DESPUES:
	  AND ($2::timestamptz IS NULL OR (v.salida_programada_at >= $2 AND v.salida_programada_at < $3))
...
LIMIT $4 OFFSET $5;
```

```go
// DESPUES (searchTripsOpen, lineas 406-419):
func (r *Repository) searchTripsOpen(ctx context.Context, q SearchTripsQuery) ([]tripSearchRow, int, error) {
	dateStart, dateEnd, err := parseLimaDateRange(q.Date)
	if err != nil {
		return nil, 0, err
	}
	rows, err := r.pool.Query(ctx, listSearchOpenSQL, q.Seats, dateStart, dateEnd, q.Limit, q.Offset())
```

### Por que mejora la eficiencia y el rendimiento

- Un predicado de rango `salida_programada_at >= $start AND salida_programada_at < $end` es SARGable y permite al planificador usar un Index Scan sobre `viaje.salida_programada_at` sin evaluar `AT TIME ZONE` fila por fila.
- Las cotas constantes `ST_DWithin(..., 50000.0)` habilitan el uso del indice espacial GIST para descartar geografias lejanas en O(log N) antes de calcular distancias exactas y proyecciones lineales.
- Separar `geo_matched` de `candidates` reduce las invocaciones a `ST_LineLocatePoint` de 6 por fila candidata a exactamente 2 por fila geograficamente valida, y evita ejecutar `ST_LineSubstring` / `ST_Length` sobre viajes cuya direccion `d_frac <= p_frac` o tramo ya superado se descarta primero.

---

## P1-2: Sacar `QuoteTrip`, `ChargeDigital` y `bcrypt` fuera de transacciones `FOR UPDATE`

### Problema que existia

Tres flujos criticos retenian conexiones de `pgxpool` y locks de fila (`FOR UPDATE`) mientras realizaban operaciones de solo lectura, llamadas de red a pasarela o computo intensivo de CPU:

1. `QuoteTrip` (`search_bookings/service.go`) abria `db.WithTx` y llamaba a `LockTripForBooking` (`FOR UPDATE OF v`) solo para cotizar un viaje en lectura.
2. En `payments_wallets/payments.go`, `SettleRidePayment`, `ProcessTipPayment` y `RetryPayment` invocaban `p.gatewayOrDefault().ChargeDigital(...)` dentro de `db.WithExistingOrNewTx` / `db.WithTx` mientras mantenian bloqueadas las filas de `reserva` y `pago`.
3. En `auth_identity`, `login` (`service.go`) ejecutaba `auth.VerifyPassword` dentro de `db.WithTx` tras `lockCredentials`; `verifyOTP` (`account.go`) y `googleAuth` (`google.go`) ejecutaban `auth.HashPassword` dentro de `db.WithTx`.

### Como se manifestaba

- Contencion de locks entre pasajeros que cotizan un mismo viaje y pasajeros que confirman reservas reales.
- Agotamiento del pool de conexiones PostgreSQL bajo latencia de pasarela de pagos o picos de logins concurrentes (bcrypt consume decenas/cientos de milisegundos de CPU por llamada mientras bloqueaba fila y conexion DB).
- Transacciones de escritura abiertas innecesariamente aun cuando el cobro digital de propina o el hash/verificacion fallaba.

### Como se soluciono

1. **Cotizacion sin transaccion ni lock (`search_bookings`):**
   - En `repository.go` se unifico la consulta en `selectTripForBookingSQL` con dos variantes: `getTripForQuoteSQL` (sin `FOR UPDATE`) y `lockTripForBookingSQL` (con `FOR UPDATE OF v`), expuestas mediante `GetTripForQuote` y `LockTripForBooking`. Se anadio `reader geo.QueryRower` para pruebas unitarias sin pool real.
   - En `service.go`, `QuoteTrip` dejo de usar `db.WithTx` y consulta directamente con `GetTripForQuote` y `s.quoteQueryRower()`.
2. **Cobros de pago en 3 fases (`payments_wallets/payments.go`):**
   - Cuando el llamador no aporta una transaccion (`tx == nil`), `SettleRidePayment`, `ProcessTipPayment` y `RetryPayment` operan en 3 fases:
     - **Fase 1 (solo lectura, sin `FOR UPDATE`):** valida reserva/pago/idempotencia, calcula montos/split (`readReservationSnapshot`, `readPaymentAction`, `computeSettleAmounts(..., false)`).
     - **Fase 2 (fuera de transaccion DB):** ejecuta `p.executeDigitalCharge(...)` contra la pasarela externa. En `ProcessTipPayment`, si el cargo falla, retorna `PAYMENT_FAILED` sin abrir ninguna transaccion de escritura.
     - **Fase 3 (transaccion corta con `FOR UPDATE`):** abre `pdb.runTx`, vuelve a tomar el lock (`loadLockedReservation` / `lockPaymentAction`), revalida idempotencia y consistencia de `digitalAmount` (`CONCURRENCY_CONFLICT` si cambio respecto a `precharged.digitalAmount`) y persiste el resultado y movimientos contables.
   - Cuando `tx != nil`, `SettleRidePayment` y `ProcessTipPayment` preservan el flujo atomico dentro de la transaccion del llamador (`settleRidePaymentInTx` / `processTipPaymentInTx`).
3. **`bcrypt` fuera de transacciones (`auth_identity`):**
   - `login` (`service.go`): consulta `id, password_hash` fuera de transaccion, verifica `auth.VerifyPassword(hash, password)` fuera de transaccion y solo abre `db.WithTx` despues para revalidar `estado == 'activo'` y crear sesion/tokens.
   - `verifyOTP` (`account.go`): valida la nueva contrasena y precalcula `auth.HashPassword(req.Password)` antes de `db.WithTx`.
   - `googleAuth` (`google.go`): verifica fuera de transaccion si existe `identidad_google` y, si es usuario nuevo, precalcula `auth.HashPassword(secret)` antes de `db.WithTx` (con fallback dentro si ocurre condicion de carrera).

### Antes y Despues (archivos y lineas exactas del commit `1f5cfeb`)

**1) `search_bookings` — Cotizacion sin `FOR UPDATE` ni `db.WithTx`:**

- [repository.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/search_bookings/repository.go) (`@@ -575,8 +658,7 @@`, `@@ -588,11 +670,16 @@`, `@@ -604,6 +691,19 @@`):

```go
// ANTES:
func (r *Repository) LockTripForBooking(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID) (*tripBookingLockRow, error) {
	const sql = `
		SELECT ...
		FROM viaje v
		JOIN ruta rt ON rt.id = v.ruta_id
		WHERE v.id = $1
		FOR UPDATE OF v;`
```

```go
// DESPUES:
const (
	getTripForQuoteSQL    = selectTripForBookingSQL + `;`
	lockTripForBookingSQL = selectTripForBookingSQL + "\n\t\tFOR UPDATE OF v;"
)

// GetTripForQuote obtiene los datos operativos del viaje en modo solo lectura para cotizar sin bloqueos.
func (r *Repository) GetTripForQuote(ctx context.Context, viajeID uuid.UUID) (*tripBookingLockRow, error) {
	qr := r.queryRower()
	if qr == nil {
		return nil, errors.New("search_bookings: pool de base de datos no configurado")
	}
	return queryTripBookingRow(ctx, qr, getTripForQuoteSQL, viajeID)
}

func (r *Repository) LockTripForBooking(ctx context.Context, tx pgx.Tx, viajeID uuid.UUID) (*tripBookingLockRow, error) {
	return queryTripBookingRow(ctx, tx, lockTripForBookingSQL, viajeID)
}
```

- [service.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/search_bookings/service.go) (`@@ -231,76 +231,76 @@`):

```go
// ANTES:
	err := db.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		viaje, err := s.repo.LockTripForBooking(ctx, tx, viajeID)
...
		pickupProj, dropoffProj, segDistKm, err := projectAndValidateSegment(
			ctx, tx, ...
		)
...
		occupied, err := s.repo.MaxOccupiedSeatsInInterval(ctx, tx, viajeID, nil, pickupProj.Fraction, dropoffProj.Fraction)
```

```go
// DESPUES:
	viaje, err := s.repo.GetTripForQuote(ctx, viajeID)
...
	pickupProj, dropoffProj, segDistKm, err := projectAndValidateSegment(
		ctx, qr, viaje.RutaOperativaEWKT,
		viaje.FraccionAvanceRuta, viaje.DesvioMaximoKm,
		req.Recogida.ToGeo(), req.Destino.ToGeo(),
	)
...
	occupied, err := s.repo.MaxOccupiedSeatsInInterval(ctx, qr, viajeID, nil, pickupProj.Fraction, dropoffProj.Fraction)
```

**2) `payments_wallets` — `ChargeDigital` en 3 fases cuando `tx == nil`:**

- [payments.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/payments_wallets/payments.go):
  - `@@ -30,8 +30,15 @@` y `@@ -42,9 +49,13 @@`: `loadReservationSnapshot(..., forUpdate bool)` con `readReservationSnapshot` y `loadLockedReservation`.
  - `@@ -235,10 +246,139 @@`: `paymentDB`, `prechargedOutcome`, `executeDigitalCharge`, `validateSettleReservation`, `findExistingSettlement`, `computeSettleAmounts`.
  - `@@ -256,243 +396,281 @@`: `SettleRidePayment` bifurca entre `settleRidePaymentInTx` (si `tx != nil`) y `settleRidePaymentOutOfTx` (si `tx == nil`):

```go
// DESPUES (SettleRidePayment, lineas 396-399):
	if tx != nil {
		return p.settleRidePaymentInTx(ctx, tx, cmd, method, nil)
	}
	return p.settleRidePaymentOutOfTx(ctx, p.defaultPaymentDB(), cmd, method)
```

```go
// DESPUES (settleRidePaymentOutOfTx, lineas 401-470):
	snap, err := readReservationSnapshot(ctx, pdb.read, cmd.ReservaID)
...
	_, digitalAmount, _, err := splitPayment(ctx, pdb.read, snap.PasajeroID, method, total)
...
	if digitalAmount > 0 {
		...
		precharged.chargeStatus, precharged.externalRef, precharged.failureReason, err = p.executeDigitalCharge(
			ctx, precharged.pagoID, snap.PasajeroID, digitalAmount, idempotencyID, cmd.SimulatedOutcome,
		)
	}

	var result *contracts.SettlePaymentResult
	if err := pdb.runTx(ctx, func(tx pgx.Tx) error {
		var txErr error
		result, txErr = p.settleRidePaymentInTx(ctx, tx, cmd, method, &precharged)
		return txErr
	}); err != nil {
		return nil, err
	}
```

  - `@@ -510,240 +688,339 @@`: `ProcessTipPayment` (`processTipPaymentOutOfTx` / `processTipPaymentInTx`) y `RetryPayment` (`retryPayment` en 3 fases), mas `@@ -751,33 +1028,10 @@`, `@@ -785,9 +1039,13 @@`, `@@ -1017,6 +1275,14 @@`, `@@ -1028,13 +1294,12 @@`, `@@ -1049,9 +1314,13 @@`:

```go
// DESPUES (retryPayment, lineas 977-1015):
	// Phase 1: read-only validation without FOR UPDATE locks.
	payment, snap, err := readPaymentAction(ctx, pdb.read, pagoID)
...
	// Phase 2: external gateway charge outside any database transaction.
	chargeStatus, externalRef, failureReason, err := p.executeDigitalCharge(
		ctx, pagoID, payment.PasajeroID, digitalAmount, idempotencyID, req.SimulatedOutcome,
	)
...
	// Phase 3: short transaction with FOR UPDATE lock to verify state and persist.
	var result *PaymentResultDTO
	err = pdb.runTx(ctx, func(tx pgx.Tx) error {
		payment, snap, err := lockPaymentAction(ctx, tx, pagoID)
...
		if math.Abs(txDigitalAmount-digitalAmount) > 0.005 {
			return httpx.Conflict("CONCURRENCY_CONFLICT", "El monto digital del pago cambio durante el reintento.")
		}
```

**3) `auth_identity` — `bcrypt` fuera de transacciones:**

- [service.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/auth_identity/service.go) (`@@ -104,16 +104,37 @@`):

```go
// ANTES:
	err := db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		user, hash, err := lockCredentials(ctx, tx, strings.ToLower(strings.TrimSpace(email)))
		...
		if !auth.VerifyPassword(hash, password) {
			return httpx.Unauthorized("Credenciales invalidas.")
		}
```

```go
// DESPUES:
	var user uuid.UUID
	var hash string
	err := s.repo.pool.QueryRow(ctx, `
		SELECT id, password_hash
		FROM usuario
		WHERE correo = $1 AND estado = 'activo'`, strings.ToLower(strings.TrimSpace(email))).Scan(&user, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.Unauthorized("Credenciales invalidas.")
	}
	if err != nil {
		return nil, err
	}
	// Verify bcrypt outside any DB transaction to avoid holding connections or locks during CPU hashing.
	if !auth.VerifyPassword(hash, password) {
		return nil, httpx.Unauthorized("Credenciales invalidas.")
	}

	var out loginResponse
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		var estado string
		if err := tx.QueryRow(ctx, `SELECT estado FROM usuario WHERE id = $1`, user).Scan(&estado); err != nil {
...
```

- [account.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/auth_identity/account.go) (`@@ -131,8 +131,20 @@` y `@@ -153,13 +165,6 @@`):

```go
// DESPUES (precalculo antes de db.WithTx):
	var passwordHash string
	if req.Proposito == "recuperar_password" {
		if !validPassword(req.Password) {
			return nil, httpx.BadRequest("Password invalido.")
		}
		// Compute bcrypt outside the DB transaction so row locks are not held during hashing.
		var err error
		passwordHash, err = auth.HashPassword(req.Password)
		if err != nil {
			return nil, err
		}
	}
	if s.repo == nil || s.repo.pool == nil {
		return nil, unavailable()
	}
```

- [google.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/auth_identity/google.go) (`@@ -368,6 +368,24 @@` y `@@ -385,13 +403,16 @@`):

```go
// DESPUES (precalculo antes de db.WithTx para usuarios Google nuevos):
	var existingGoogleUser bool
	err = s.repo.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identidad_google WHERE sujeto = $1)`, identity.Subject).Scan(&existingGoogleUser)
	if err != nil {
		return nil, googleStorageError(err)
	}
	// Precompute bcrypt password hash outside the DB transaction for new Google users.
	var precomputedHash string
	if !existingGoogleUser {
		secret, err := newGoogleNonce()
		if err != nil {
			return nil, err
		}
		precomputedHash, err = auth.HashPassword(secret)
		if err != nil {
			return nil, err
		}
	}
```

### Por que mejora la eficiencia y el rendimiento

- **Eliminacion de locks fantasma:** cotizar un viaje ya no bloquea la fila de `viaje`, eliminando serializacion entre multiples pasajeros concurrentes.
- **Reduccion drástica del tiempo de retencion de conexiones:** ni la latencia de red de una pasarela externa ni el costo de CPU de `bcrypt` mantienen abierta una conexion del pool ni bloqueos `FOR UPDATE` sobre `reserva`, `pago` o `usuario`.
- **Menos escritura innecesaria:** cargos fallidos de propina o credenciales invalidas abortan antes de iniciar transaccion.

---

## P1-3: Auth Snapshot Consolidado + Cache TTL 15 s

### Problema que existia

Cada peticion HTTP protegida ejecutaba una cadena de middlewares secuenciales (`RequireAuth` -> `RequireRoles` -> `RequireVerifiedIdentity` -> `RequireApprovedDriver` -> `CheckActiveRestrictions`), donde cada middleware disparaba su propio `queryExists` contra PostgreSQL. Un endpoint tipico de conductor podia consumir hasta 5 round-trips a Neon en cada request sin reutilizacion entre middlewares ni entre requests cercanos.

### Como se manifestaba

- Multiplicacion de consultas pequenas (`SELECT EXISTS(...)`) hacia Neon en cada llamada API, incrementando la latencia por request y el consumo de conexiones.
- Sobrecarga innecesaria cuando una pantalla movil realiza varias peticiones seguidas tras iniciar sesion.

### Como se soluciono

En `backend/internal/shared/auth/middleware.go`:
1. Se definio `AuthSnapshot` (`SessionActive`, `IdentityVerified`, `DriverApproved`, `Roles`, `RestrictionScopes`, `ExpiresAt`), `SnapshotStore`, `WithAuthSnapshot` y `AuthSnapshotFromContext`.
2. Se agrego `queryAuthSnapshot` para obtener en un unico `SELECT` el estado de sesion/usuario, verificacion de identidad, aprobacion de conductor, arreglo de roles activos y arreglo de restricciones vigentes.
3. Se incorporo un cache en memoria dentro de `Middleware` protegido por `sync.RWMutex`, con `snapshotTTL = 15 * time.Second` y tope `maxSnapshotEntries = 2048` con eviction por expiracion o entrada mas antigua (`evictSnapshotsLocked`), indexado ademas por `userSessions` para soportar invalidacion selectiva via `InvalidateSession(sessionID)` e `InvalidateUser(userID)`.
4. `RequireAuth` adjunta el snapshot al contexto cuando el store soporta snapshot (`SnapshotStore`, `*pgxpool.Pool` o `pgx.Tx`). Las sesiones inactivas (`!loaded.SessionActive`) nunca se cachean.
5. `RequireRoles`, `RequireVerifiedIdentity`, `RequireApprovedDriver` y `CheckActiveRestrictions` leen primero de `AuthSnapshotFromContext(r.Context())` (0 round-trips DB adicionales), manteniendo fallback a `queryExists` si no hay snapshot en contexto.

### Antes y Despues (archivos y lineas exactas del commit `1f5cfeb`)

**Archivo:** [middleware.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/shared/auth/middleware.go)

- `@@ -6,15 +6,63 @@`: constantes `snapshotTTL`, `maxSnapshotEntries` y `queryAuthSnapshot`.
- `@@ -70,19 +118,109 @@`: tipos `AuthSnapshot`, `SnapshotStore`, helpers de contexto, campos de cache en `Middleware` e invalidacion (`InvalidateSession`, `InvalidateUser`).
- `@@ -110,18 +249,22 @@` a `@@ -220,31 +398,221 @@`: uso de snapshot en `RequireAuth`, los 4 guards de autorizacion y gestion de cache (`authenticateToken`, `loadAuthSnapshot`, `getCachedSnapshot`, `putCachedSnapshot`, `evictSnapshotsLocked`).

```go
// DESPUES (constantes y snapshot en middleware.go, lineas 15-60):
const (
	snapshotTTL        = 15 * time.Second
	maxSnapshotEntries = 2048

	queryAuthSnapshot = `
		SELECT
			EXISTS (
				SELECT 1
				FROM usuario u
				INNER JOIN usuario_sesion s ON s.usuario_id = u.id
				WHERE u.id = $1
				  AND s.id = $2
				  AND u.estado = 'activo'
				  AND s.revocado_at IS NULL
				  AND s.expira_at > NOW()
			) AS session_active,
			COALESCE((
				SELECT u.identidad_verificada
				FROM usuario u
				WHERE u.id = $1
				  AND u.estado = 'activo'
			), FALSE) AS identidad_verificada,
			EXISTS (
				SELECT 1
				FROM perfil_conductor pc
				WHERE pc.usuario_id = $1
				  AND pc.estado = 'aprobado'
			) AS driver_approved,
			COALESCE(ARRAY(
				SELECT DISTINCT r.codigo::text
				FROM usuario_rol ur
				INNER JOIN rol r ON r.id = ur.rol_id
				WHERE ur.usuario_id = $1
				  AND ur.activo = TRUE
				  AND r.activo = TRUE
				ORDER BY r.codigo::text
			), ARRAY[]::text[]) AS active_roles,
			COALESCE(ARRAY(
				SELECT DISTINCT rp.alcance::text
				FROM restriccion_preventiva rp
				WHERE rp.usuario_id = $1
				  AND rp.activa = TRUE
				  AND (rp.termina_at IS NULL OR rp.termina_at > NOW())
				ORDER BY rp.alcance::text
			), ARRAY[]::text[]) AS active_restrictions`
```

```go
// ANTES (ejemplo en RequireRoles):
			allowed, err := m.queryExists(r.Context(), queryHasAnyActiveRole, claims.UserID, normalized)
			if err != nil {
				httpx.WriteError(w, httpx.Internal(err))
				return
			}

// DESPUES (ejemplo en RequireRoles, lineas 281-294):
			var (
				allowed bool
				err     error
			)
			if snap, hasSnap := AuthSnapshotFromContext(r.Context()); hasSnap {
				allowed = hasAnyMatch(snap.Roles, normalized)
			} else {
				allowed, err = m.queryExists(r.Context(), queryHasAnyActiveRole, claims.UserID, normalized)
				if err != nil {
					httpx.WriteError(w, httpx.Internal(err))
					return
				}
			}
```

### Por que mejora la eficiencia y el rendimiento

- Reduce de hasta 5 consultas SQL por request autenticado a **1 sola consulta** en cache miss y **0 consultas DB** en cache hits durante la ventana de 15 segundos.
- Disminuye la latencia tail de extremo a extremo sobre conexiones TLS/cloud hacia Neon y acota la huella de memoria con un limite estricto de 2048 sesiones cacheadas.

---

## P1-4: Rafaga HTTP en Login Android y Guardas/Single-flight en Dashboard

### Problema que existia

1. **Rafaga de wallets al autenticar en Android:** `AppNavHost.kt` llamaba `paymentsController?.syncWallets()` al pasar `state.isAuthenticated` a `true`, disparando simultaneamente multiples endpoints de detalle de billetera/transacciones cuando el usuario apenas entraba a Home. Ademas `syncWallets()` no deduplicaba llamadas en vuelo.
2. **Busquedas duplicadas y desincronizacion de chip de fecha:** `BookingsController.searchTrips` no deduplicaba busquedas identicas en vuelo ni recien completadas, y `SearchTripsScreen.kt` iniciaba `selectedDate` siempre en `0` sin reflejar `HomeScreen.kt`.
3. **Carga secuencial de solicitudes pendientes del conductor:** `RoutesController.kt` iteraba con `.forEach` secuencial sobre los viajes publicados/en curso con solicitudes pendientes, acumulando la latencia N veces.
4. **Re-disparo de `markArrived` en `NoShowWaitDialog`:** `TripOperationsModals.kt` ejecutaba `markArrived` dentro del mismo `LaunchedEffect(trip.id, trip.waitExtendedMinutes)` del contador, volviendo a llamar al endpoint de llegada cada vez que el conductor extendia la espera.
5. **Concurrencia en Dashboard:** `tryRefreshSession` en `dashboard/app.js` podia disparar multiples `POST /auth/refresh` en paralelo ante respuestas 401 concurrentes, y los botones/formularios de accion no validaban `if (state.busy) return` al inicio de sus handlers.

### Como se manifestaba

- Picos de trafico HTTP inmediatamente tras el login en Android y tras abrir la pestana de conductor.
- Duplicacion de requests `/trips/search` y `/arrived` innecesarios.
- Posible rotacion conflictiva de refresh tokens en el dashboard web y dobles envios por clic rapido.

### Como se soluciono

1. **Android Payments (`PaymentsController.kt` y `AppNavHost.kt`):**
   - Se agrego `syncWalletOverviewOnly()` (que solo consulta `repository.getWallets()`) y controles de concurrencia con `syncJob` y `overviewJob`.
   - `AppNavHost.kt` invoca `paymentsController?.syncWalletOverviewOnly()` tras autenticarse en lugar de `syncWallets()`, y `syncWallets(force = true)` se reserva para mutaciones o carga explicita de la pantalla de billetera. `resetSession()` cancela ambos jobs.
2. **Android Bookings (`BookingsController.kt`, `AppState.kt`, `HomeScreen.kt`, `SearchTripsScreen.kt`):**
   - Se agrego deduplicacion con `activeSearchSignature`, `activeSearchSection`, `lastSearchCompletedAtMs` y ventana `SEARCH_DEDUP_TTL_MS = 10_000L` (10 s) en `BookingsController.kt`, ademas de guardia `if (searchJob === currentJob)` en `finally` para evitar que un job cancelado pise estado nuevo.
   - Se anadio `searchDateIndex` en `AppState.kt` y se sincronizo desde `HomeScreen.kt` y `SearchTripsScreen.kt`.
3. **Android Routes (`RoutesController.kt`):**
   - Se paralelizaron las llamadas `repository.pendingRequests(trip.id)` usando `coroutineScope { tripsWithPending.map { async { loadPendingRequests(...) } }.awaitAll() }`.
4. **Android Tracking Modal (`TripOperationsModals.kt`):**
   - Se separo `LaunchedEffect(trip.id)` (solo para `markArrived`) de `LaunchedEffect(trip.id, trip.waitExtendedMinutes)` (solo para el countdown).
5. **Dashboard Single-flight y Guardas (`dashboard/app.js`):**
   - Se introdujo `refreshSessionPromise` compartida en `tryRefreshSession()`.
   - Se anadio `if (state.busy) return` al inicio de `assignBtn` click, `submitDecision`, `submitReportDecision`, `availabilityToggleBtn` click y `createReviewerForm` submit.

### Antes y Despues (archivos y lineas exactas del commit `1f5cfeb`)

- [AppNavHost.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/core/navigation/AppNavHost.kt) (`@@ -82,7 +83,7 @@`):

```kotlin
// ANTES:
            paymentsController?.syncWallets()
// DESPUES:
            paymentsController?.syncWalletOverviewOnly()
```

- [PaymentsController.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/data/remote/payments/PaymentsController.kt) (`@@ -41,9 +42,39 @@`, `@@ -82,6 +113,7 @@`, `@@ -117,7 +149,7 @@`, `@@ -172,7 +204,7 @@`, `@@ -266,7 +298,7 @@`, `@@ -303,7 +335,7 @@`, `@@ -334,7 +366,7 @@`, `@@ -353,6 +385,10 @@`):

```kotlin
// DESPUES (lineas 42-77):
    private var syncJob: Job? = null
    private var overviewJob: Job? = null

    fun syncWalletOverviewOnly() {
        if (!state.isAuthenticated) return
        if (overviewJob?.isActive == true || syncJob?.isActive == true) return
        overviewJob = scope.launch {
            errorMessage = null
            try {
                when (val overviewRes = repository.getWallets()) {
                    is ApiResult.Success -> {
                        applyOverview(overviewRes.data)
                        loadedFromBackend = true
                    }
                    is ApiResult.Failure -> {
                        errorMessage = overviewRes.error.message
                    }
                }
            } finally {
                overviewJob = null
            }
        }
    }

    fun syncWallets(force: Boolean = false) {
        if (!state.isAuthenticated) return
        if (!force && syncJob?.isActive == true) return
        if (force) {
            syncJob?.cancel()
        }
        overviewJob?.cancel()
        overviewJob = null
        syncJob = scope.launch {
```

- [BookingsController.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/data/remote/bookings/BookingsController.kt) (`@@ -25,7 +25,14 @@`, `@@ -59,13 +66,30 @@`, `@@ -81,6 +105,7 @@`, `@@ -88,6 +113,7 @@`, `@@ -99,8 +125,12 @@`):

```kotlin
// DESPUES (deduplicacion 10s, lineas 69-83):
        val nowMs = System.currentTimeMillis()
        val sameSearchInFlight = searchJob?.isActive == true && activeSearchSignature == signature
        val completedRecently = lastSearchSignature == signature &&
            lastSearchCompletedAtMs > 0L &&
            (nowMs - lastSearchCompletedAtMs) < SEARCH_DEDUP_TTL_MS
        if (!forceSkeleton && sameSearchInFlight) {
            if (activeSearchSection != section) {
                state.finishSectionLoad(section, markLoaded = state.availableTrips.isNotEmpty())
            }
            return
        }
        if (!forceSkeleton && completedRecently && state.availableTrips.isNotEmpty()) {
            state.finishSectionLoad(section, markLoaded = true)
            return
        }
```

- [RoutesController.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/data/remote/routes/RoutesController.kt) (`@@ -81,10 +84,21 @@` y `@@ -95,13 +109,18 @@`):

```kotlin
// ANTES:
                        result.data
                            .filter { it.estado == "publicado" || it.estado == "en_curso" }
                            .filter { it.solicitudesPendientes > 0 }
                            .forEach { loadPendingRequests(it.id, "${it.origenNombre} - ${it.destinoNombre}") }

// DESPUES:
                        val tripsWithPending = result.data
                            .filter { it.estado == "publicado" || it.estado == "en_curso" }
                            .filter { it.solicitudesPendientes > 0 }
                        val pendingResults = coroutineScope {
                            tripsWithPending.map { trip ->
                                async {
                                    loadPendingRequests(trip.id, "${trip.origenNombre} - ${trip.destinoNombre}")
                                }
                            }.awaitAll()
                        }
                        pendingResults.forEach { (tripId, requests) ->
                            if (requests != null) {
                                state.applyIncomingRequests(tripId, requests)
                            }
                        }
```

- [HomeScreen.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/feature/home/HomeScreen.kt) (`@@ -314,6 +314,7 @@`, `@@ -333,7 +334,10 @@`) y [SearchTripsScreen.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/feature/home/SearchTripsScreen.kt) (`@@ -86,7 +86,7 @@`, `@@ -230,7 +230,14 @@`): sincronizan `state.searchDateIndex`.

- [TripOperationsModals.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/feature/trips/TripOperationsModals.kt) (`@@ -485,12 +485,15 @@`):

```kotlin
// ANTES:
    LaunchedEffect(trip.id, trip.waitExtendedMinutes) {
        if (state.isAuthenticated && trackingController != null) {
            trackingController.markArrived(reservationId)
        } else {
            state.markDriverArrived(trip.id)
        }
        while (totalSeconds > 0) { ... }
    }

// DESPUES:
    LaunchedEffect(trip.id) {
        if (state.isAuthenticated && trackingController != null) {
            trackingController.markArrived(reservationId)
        } else {
            state.markDriverArrived(trip.id)
        }
    }

    LaunchedEffect(trip.id, trip.waitExtendedMinutes) {
        while (totalSeconds > 0) { ... }
    }
```

- [app.js](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/dashboard/app.js) (`@@ -79,6 +79,9 @@`, `@@ -254,23 +270,31 @@`, `@@ -696,6 +724,7 @@`, `@@ -1219,6 +1248,7 @@`, `@@ -1260,6 +1290,7 @@`, `@@ -1455,6 +1486,7 @@`, `@@ -1487,6 +1519,7 @@`):

```javascript
// DESPUES (tryRefreshSession single-flight, lineas 271-298):
async function tryRefreshSession() {
  if (!state.refreshToken) return false;
  if (refreshSessionPromise) return refreshSessionPromise;

  const base = normalizeApiBase(state.apiBase);
  refreshSessionPromise = (async () => {
    try {
      const resp = await fetch(`${base}/auth/refresh`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ refresh_token: state.refreshToken })
      });
      if (!resp.ok) return false;
      const payload = await resp.json();
      if (!payload?.success || !payload?.data?.access_token) return false;
      state.accessToken = payload.data.access_token;
      state.refreshToken = payload.data.refresh_token || state.refreshToken;
      saveSession();
      return true;
    } catch {
      return false;
    } finally {
      refreshSessionPromise = null;
    }
  })();

  return refreshSessionPromise;
}
```

### Por que mejora la eficiencia y el rendimiento

- Menor trafico HTTP en el arranque post-login de Android y eliminacion de peticiones repetidas en menos de 10 s o por extension del temporizador de espera.
- La paralelizacion de `pendingRequests` cambia la latencia de `O(N * RTT)` a `O(max(RTT))`.
- El patron single-flight en `tryRefreshSession` impide carreras de refresh de tokens y protege al backend de invalidaciones cruzadas de sesion.

---

## P1-5: Compose Stability y Shimmer Sin Overdraw

### Problema que existia

1. `AppState` no estaba anotado como `@Stable` y sus 7 propiedades calculadas usaban getters planos de Kotlin (`get() = ...`), lo que impedia al compilador de Compose inferir estabilidad fuerte o memoizar lecturas y disparaba recomposiciones o reevaluaciones completas de colecciones (`filter`, `count`, `sumOf`) en cada lectura.
2. En `AppNavHost.kt`, la lambda `if (isAuth) null else ({ scope.launch { drawerState.open() } })` se creaba inline en cada recomposicion para `LocalOpenAppMenu`.
3. En `SkeletonLoading.kt`, `Modifier.shimmerEffect()` usaba `Modifier.composed { ... }` instanciando un `rememberInfiniteTransition` distinto por cada caja/linea/circulo del esqueleto y recomponiendo el modificador `background(...)` en cada frame de animacion. Ademas, `SkeletonContentHost` renderizaba `content()` visible debajo del overlay durante `isLoading`, generando overdraw completo de pantalla.

### Como se manifestaba

- Alto costo de recomposicion por frame mientras se mostraban pantallas skeleton.
- Overdraw innecesario en GPU al dibujar la pantalla real detras de un skeleton opaco.
- Recomposiciones en cascada al cambiar estados de `AppState` no relacionados con una pantalla concreta.

### Como se soluciono

1. **`AppState.kt`:** se anoto la clase con `@Stable` y se convirtieron 7 propiedades derivadas a `derivedStateOf`: `canUseDriverMode`, `activeTripRole`, `scheduledTripsForActiveRole`, `unreadNotifications`, `unreadMessages`, `incomingPendingRequests` y `passengerActiveRequests`.
2. **`AppNavHost.kt`:** se memorizo `openAppMenu` con `remember(isAuth, scope, drawerState)`.
3. **`SkeletonLoading.kt`:**
   - Se elimino `Modifier.composed` y se creo `LocalShimmerProgress = compositionLocalOf<() -> Float> { { 0f } }` junto con `shimmerColors` constante.
   - `SkeletonFrame` crea una unica animacion `progressState` compartida via `CompositionLocalProvider(LocalShimmerProgress provides progressProvider)`.
   - `Modifier.shimmerEffect()` ahora usa `Modifier.drawBehind`, leyendo `progressProvider()` directamente en fase de dibujo (`Draw`) sin recomponer en cada frame.
   - `SkeletonContentHost` envuelve `content()` en un `Box` con `.graphicsLayer { alpha = if (isLoading) 0f else 1f }` para evitar overdraw cuando el skeleton esta activo.

### Antes y Despues (archivos y lineas exactas del commit `1f5cfeb`)

- [AppState.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/core/navigation/AppState.kt) (`@@ -1,11 +1,15 @@`, `@@ -54,14 +58,17 @@`, `@@ -104,14 +113,16 @@`):

```kotlin
// DESPUES:
@Stable
class AppState {
...
    val canUseDriverMode: Boolean by derivedStateOf {
        !isAuthenticated || driverApproved
    }

    val activeTripRole: TripRole by derivedStateOf {
        if (driverModeEnabled && canUseDriverMode) TripRole.DRIVER else TripRole.PASSENGER
    }

    val scheduledTripsForActiveRole: List<ScheduledTrip> by derivedStateOf {
        scheduledTrips.filter { it.role == activeTripRole }
    }
...
    val unreadNotifications: Int by derivedStateOf { notifications.count { !it.read } }
    val unreadMessages: Int by derivedStateOf { conversations.sumOf { it.unread } }
    val incomingPendingRequests: List<RideRequest> by derivedStateOf {
        rideRequests.filter { it.isIncomingForDriver && it.status == RideRequestStatus.PENDIENTE }
    }
    val passengerActiveRequests: List<RideRequest> by derivedStateOf {
        rideRequests.filter {
            !it.isIncomingForDriver && (it.status == RideRequestStatus.PENDIENTE || it.status == RideRequestStatus.ACEPTADA_HOLD)
        }
    }
```

- [AppNavHost.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/core/navigation/AppNavHost.kt) (`@@ -98,6 +99,10 @@` y `@@ -112,7 +117,7 @@`):

```kotlin
// DESPUES:
    val openAppMenu: (() -> Unit)? = remember(isAuth, scope, drawerState) {
        if (isAuth) null else { { scope.launch { drawerState.open() }; Unit } }
    }
...
        CompositionLocalProvider(
            LocalOpenAppMenu provides openAppMenu,
```

- [SkeletonLoading.kt](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/android/app/src/main/java/com/oneroute/core/components/SkeletonLoading.kt) (`@@ -29,14 +29,16 @@`, `@@ -55,21 +57,22 @@`, `@@ -106,39 +109,50 @@`, `@@ -281,7 +295,13 @@`):

```kotlin
// ANTES:
fun Modifier.shimmerEffect(): Modifier = composed {
    val transition = rememberInfiniteTransition(label = "shimmer")
    val offset by transition.animateFloat(
        initialValue = -600f,
        targetValue = 1400f,
        animationSpec = infiniteRepeatable(tween(1200, easing = LinearEasing), RepeatMode.Restart),
        label = "shimmerOffset"
    )
    background(
        Brush.linearGradient(
            colors = listOf(ShimmerBase, ShimmerHighlight, ShimmerBase),
            start = Offset(offset, 0f),
            end = Offset(offset + 500f, 300f)
        )
    )
}
```

```kotlin
// DESPUES:
private val LocalShimmerProgress = compositionLocalOf<() -> Float> { { 0f } }
private val shimmerColors = listOf(ShimmerBase, ShimmerHighlight, ShimmerBase)

@Composable
fun Modifier.shimmerEffect(): Modifier {
    val progressProvider = LocalShimmerProgress.current
    return drawBehind {
        val offset = -600f + 2000f * progressProvider()
        drawRect(
            brush = Brush.linearGradient(
                colors = shimmerColors,
                start = Offset(offset, 0f),
                end = Offset(offset + 500f, 300f)
            )
        )
    }
}
```

```kotlin
// DESPUES (SkeletonContentHost anti-overdraw, lineas 295-305):
    Box(modifier = modifier.fillMaxSize()) {
        Box(
            modifier = Modifier
                .fillMaxSize()
                .graphicsLayer { alpha = if (isLoading) 0f else 1f }
        ) {
            content()
        }
```

### Por que mejora la eficiencia y el rendimiento

- Un solo `rememberInfiniteTransition` anima toda la pantalla skeleton y los cambios de frame solo ejecutan la fase `Draw` (`drawBehind`) sin recomposicion ni re-layout.
- `@Stable` + `derivedStateOf` permite a Compose omitir recomposiciones cuando los valores derivados no cambian y evita recalcular filtros sobre listas completas en cada lectura.
- `graphicsLayer { alpha = 0f }` suprime el dibujado de la capa subyacente durante la carga inicial sin desmontar el arbol ni perder su estado.

---

## P1-6: Admin SQL Consolidado + Nginx Unprivileged No-Root

### Problema que existia

1. **`admin_review.go`:** `getAdminSummary` ejecutaba 14 subconsultas `SELECT COUNT(*)` independientes dentro de un mismo `SELECT`, recorriendo varias veces las mismas 5 tablas (`verificacion_identidad` 4 veces, `solicitud_conductor` 5 veces, `investigacion` 2 veces, `reporte` 2 veces, `usuario` 1 vez).
2. **`reviewer_queue.go`:**
   - `getReviewerAvailability` (`GET /admin/availability`) ejecutaba un `INSERT INTO empleado_revisor ... ON CONFLICT DO NOTHING` antes del `SELECT`, violando la naturaleza read-only de un GET y generando escrituras/wal/contencion innecesarias.
   - `pickAvailableReviewerTx` repetia exactamente las mismas 3 subconsultas de conteo de carga activa en la clausula `WHERE` y en el `ORDER BY`.
3. **Contenedor Nginx del Dashboard:** `dashboard/Dockerfile` usaba `nginx:1.27-alpine` ejecutando como `root` (`user nginx;` en `nginx-main.conf`, puerto `80`, pid en `/var/run/nginx.pid`).

### Como se manifestaba

- Escaneos multiples sobre tablas operativas cada vez que el dashboard consultaba el resumen administrativo o asignaba revisores.
- Operaciones `INSERT` ejecutadas en cada lectura de disponibilidad de revisores sin fila previa en `empleado_revisor`.
- Contenedor dashboard corriendo procesos maestros como `root` y usando rutas privilegiadas del sistema de archivos.

### Como se soluciono

1. **`admin_review.go`:** se consolido la consulta en `adminSummarySQL` con 5 CTEs de una sola pasada (`vi_stats`, `sc_stats`, `inv_stats`, `rep_stats`, `usr_stats`) usando `COUNT(*) FILTER (WHERE ...)` para calcular las 14 metricas leyendo cada tabla una sola vez.
2. **`reviewer_queue.go`:**
   - `pickAvailableReviewerSQL` ahora calcula `carga_activa` una sola vez por fila en `CROSS JOIN LATERAL (...) carga` y la reutiliza tanto en `WHERE carga.carga_activa < er.max_pendientes` como en `ORDER BY carga.carga_activa ASC`.
   - `getReviewerAvailabilityWithRunner` elimina el `INSERT ... ON CONFLICT` y usa `reviewerAvailabilitySelectSQL`; si `empleado_revisor` no tiene fila (`pgx.ErrNoRows`), construye en memoria los valores por defecto (`Disponible: true`, `MaxPendientes: 10`) y consulta solo las cargas activas mediante `reviewerDefaultLoadsSQL`.
3. **Dashboard Nginx No-Root:**
   - `dashboard/Dockerfile` cambia a `FROM nginxinc/nginx-unprivileged:1.27-alpine` y `EXPOSE 8080`.
   - `dashboard/nginx-main.conf` elimina `user nginx;`, mueve `pid` a `/tmp/nginx.pid` y dirige los cinco directorios temporales (`client_body_temp_path`, `proxy_temp_path`, `fastcgi_temp_path`, `uwsgi_temp_path`, `scgi_temp_path`) a `/tmp/*`.
   - `dashboard/nginx.conf` escucha en `listen 8080;`.
   - `backend/deploy/compose.yaml` actualiza el mapeo a `"127.0.0.1:8091:8080"`. (Nota: la imagen oficial `nginxinc/nginx-unprivileged:1.27-alpine` ejecuta con el usuario no privilegiado UID `101`).

### Antes y Despues (archivos y lineas exactas del commit `1f5cfeb`)

- [admin_review.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/auth_identity/admin_review.go) (`@@ -130,6 +130,58 @@` y `@@ -326,22 +378,7 @@`):

```sql
-- ANTES:
		SELECT
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado IN ('pendiente','en_revision')),
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado='aprobado'),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado IN ('pendiente','en_revision')),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado='aprobado'),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado='rechazado'),
			(SELECT COUNT(*) FROM usuario WHERE estado='activo'),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado IN ('pendiente','en_revision') AND asignado_a=$1),
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado IN ('pendiente','en_revision') AND asignado_a=$1),
			(SELECT COUNT(*) FROM investigacion WHERE estado IN ('abierta','en_proceso') AND responsable_id=$1),
			(SELECT COUNT(*) FROM solicitud_conductor WHERE estado IN ('pendiente','en_revision') AND asignado_a IS NULL),
			(SELECT COUNT(*) FROM verificacion_identidad WHERE estado IN ('pendiente','en_revision') AND asignado_a IS NULL),
			(SELECT COUNT(*) FROM investigacion WHERE estado IN ('abierta','en_proceso') AND responsable_id IS NULL),
			(SELECT COUNT(*) FROM reporte WHERE estado IN ('recibido','en_revision','esperando_descargo')),
			(SELECT COUNT(*) FROM reporte WHERE estado IN ('resuelto','archivado'))
```

```sql
-- DESPUES (adminSummarySQL):
		WITH vi_stats AS (
			SELECT
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision')) AS dni_pendientes,
				COUNT(*) FILTER (WHERE estado = 'aprobado') AS dni_aprobados,
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision') AND asignado_a = $1) AS mis_dni_pendientes,
				COUNT(*) FILTER (WHERE estado IN ('pendiente', 'en_revision') AND asignado_a IS NULL) AS cola_dni_sin_asignar
			FROM verificacion_identidad
		),
		sc_stats AS ( ... FROM solicitud_conductor ),
		inv_stats AS ( ... FROM investigacion ),
		rep_stats AS ( ... FROM reporte ),
		usr_stats AS ( ... FROM usuario )
		SELECT ... FROM vi_stats, sc_stats, inv_stats, rep_stats, usr_stats
```

- [reviewer_queue.go](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/internal/modules/auth_identity/reviewer_queue.go) (`@@ -81,23 +81,17 @@`, `@@ -110,21 +104,44 @@`, `@@ -156,24 +173,29 @@`):

```sql
-- DESPUES (pickAvailableReviewerSQL):
		SELECT u.id
		FROM usuario u
		JOIN empleado_revisor er ON er.usuario_id = u.id
		CROSS JOIN LATERAL (
			SELECT
				(SELECT COUNT(*) FROM solicitud_conductor sc WHERE sc.asignado_a = u.id AND sc.estado IN ('pendiente', 'en_revision')) +
				(SELECT COUNT(*) FROM verificacion_identidad vi WHERE vi.asignado_a = u.id AND vi.estado IN ('pendiente', 'en_revision')) +
				(SELECT COUNT(*) FROM investigacion inv WHERE inv.responsable_id = u.id AND inv.estado IN ('abierta', 'en_proceso')) AS carga_activa
		) carga
		WHERE ...
		  AND carga.carga_activa < er.max_pendientes
		ORDER BY carga.carga_activa ASC,
		         er.ultima_asignacion_at ASC NULLS FIRST,
		         u.created_at ASC,
		         u.id ASC
		LIMIT 1
		FOR UPDATE OF er SKIP LOCKED
```

```go
// DESPUES (getReviewerAvailabilityWithRunner, lineas 176-198):
	err := runner.QueryRow(ctx, reviewerAvailabilitySelectSQL, userID).Scan(...)
	if errors.Is(err, pgx.ErrNoRows) {
		out = reviewerAvailabilityDTO{
			UsuarioID:     userID,
			Disponible:    true,
			MaxPendientes: 10,
		}
		if err := runner.QueryRow(ctx, reviewerDefaultLoadsSQL, userID).Scan(
			&out.CargaConductor, &out.CargaDNI, &out.CargaReportes,
		); err != nil {
			return nil, err
		}
		out.CargaActiva = out.CargaConductor + out.CargaDNI + out.CargaReportes
		return &out, nil
	}
```

- [Dockerfile](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/dashboard/Dockerfile) (`@@ -1,7 +1,7 @@`), [nginx-main.conf](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/dashboard/nginx-main.conf) (`@@ -1,8 +1,7 @@`, `@@ -12,6 +11,12 @@`), [nginx.conf](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/dashboard/nginx.conf) (`@@ -4,7 +4,7 @@`) y [compose.yaml](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/backend/deploy/compose.yaml) (`@@ -64,7 +64,7 @@`):

```dockerfile
# ANTES:
FROM nginx:1.27-alpine
...
EXPOSE 80

# DESPUES:
FROM nginxinc/nginx-unprivileged:1.27-alpine
...
EXPOSE 8080
```

```yaml
# backend/deploy/compose.yaml (linea 67)
    ports:
      - "127.0.0.1:8091:8080"
```

### Por que mejora la eficiencia y el rendimiento

- `adminSummarySQL` reduce de 14 pasadas a 5 pasadas (una por tabla) para calcular todas las metricas del panel.
- `CROSS JOIN LATERAL` evita calcular dos veces las mismas subconsultas correlacionadas por cada revisor candidato.
- Eliminar el `INSERT` en `GET /admin/availability` evita escrituras en primario y locks inutiles en rutas de solo lectura.
- Ejecutar Nginx sin privilegios en puerto `8080` reduce la superficie de ataque en produccion sin impacto funcional.

---

## P1-7: Dashboard Debounce, Seleccion Incremental y Limpieza PII/DOM

### Problema que existia

1. En `dashboard/app.js`, cada pulsacion en `els.searchInput` invocaba inmediatamente `renderQueue()` y `renderInspector()`, reconstruyendo toda la tabla de cola en cada tecla.
2. Al hacer clic en una fila de la cola (`tr.addEventListener("click", ...)`), se volvia a llamar a `renderQueue()`, destruyendo y regenerando todo el `tbody` solo para mover la clase CSS `.selected`.
3. `clearSession()` vaciaba los arrays de estado en JS, pero dejaba en el DOM los nodos HTML ya renderizados con datos/PII de solicitantes (`els.inspectorContent`, `els.queueTbody`, `els.teamTbody`), los valores de `els.loginPassword` / `els.searchInput`, un posible modal de documento abierto y cualquier timer pendiente del buscador.

### Como se manifestaba

- Lag de UI al escribir en el buscador cuando la cola tenia numerosos registros y perdida de foco/scroll en la tabla al seleccionar una fila.
- Permanencia temporal de informacion personal (PII) en el DOM tras cerrar sesion.

### Como se soluciono

En `dashboard/app.js`:
1. Se introdujo `searchDebounceTimer` con retardo de `180` ms en el listener `input` de `els.searchInput`.
2. El handler de clic de cada fila de cola reemplaza la llamada a `renderQueue()` por un toggle incremental de `.selected` sobre el elemento `tr.queue-row.selected` previo y el `tr` actual antes de llamar a `renderInspector()`.
3. `clearSession()` cancela `searchDebounceTimer`, llama a `closeDocumentModal()`, limpia `state.searchQuery` y vacia explicitamente el DOM e inputs sensibles (`els.inspectorContent.replaceChildren()`, `els.queueTbody.replaceChildren()`, `els.teamTbody.replaceChildren()`, `els.loginPassword.value = ""`, `els.searchInput.value = ""`).

### Antes y Despues (archivos y lineas exactas del commit `1f5cfeb`)

**Archivo:** [app.js](file:///home/glimp/Ciclo_8/desarrollo_android/oneroute/dashboard/app.js)

- `@@ -108,6 +111,11 @@` y `@@ -122,6 +130,14 @@` (`clearSession`):

```javascript
// DESPUES (clearSession):
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer);
    searchDebounceTimer = null;
  }
  closeDocumentModal();
  ...
  state.searchQuery = "";
  els.inspectorContent.replaceChildren();
  els.inspectorContent.hidden = true;
  els.inspectorEmpty.hidden = false;
  els.queueTbody.replaceChildren();
  els.teamTbody.replaceChildren();
  els.loginPassword.value = "";
  els.searchInput.value = "";
```

- `@@ -537,7 +561,11 @@` (seleccion incremental en `renderQueue`):

```javascript
// ANTES:
    tr.addEventListener("click", () => {
      state.selectedId = item.id;
      renderQueue();
      renderInspector();
    });

// DESPUES:
    tr.addEventListener("click", () => {
      state.selectedId = item.id;
      const prevSelected = els.queueTbody.querySelector("tr.queue-row.selected");
      if (prevSelected && prevSelected !== tr) {
        prevSelected.classList.remove("selected");
      }
      tr.classList.add("selected");
      renderInspector();
    });
```

- `@@ -1591,9 +1624,16 @@` (debounce 180 ms en `searchInput`):

```javascript
// ANTES:
els.searchInput.addEventListener("input", () => {
  state.searchQuery = els.searchInput.value;
  renderQueue();
  renderInspector();
});

// DESPUES:
els.searchInput.addEventListener("input", () => {
  if (searchDebounceTimer) {
    clearTimeout(searchDebounceTimer);
  }
  const value = els.searchInput.value;
  searchDebounceTimer = setTimeout(() => {
    searchDebounceTimer = null;
    state.searchQuery = value;
    renderQueue();
    renderInspector();
  }, 180);
});
```

### Por que mejora la eficiencia y el rendimiento

- El debounce de 180 ms agrupa pulsaciones rapidas en un solo ciclo de filtrado y renderizado.
- La actualizacion incremental de `.selected` pasa de `O(N)` mutaciones DOM (recrear toda la tabla) a `O(1)` (dos operaciones `classList`), eliminando reflows completos y preservando el estado de scroll.
- La limpieza del DOM y los inputs en `clearSession()` previene filtraciones de PII en sesiones compartidas y evita timers huerfanos.

---

## Verificacion y Pruebas Ejecutadas en la Ola P1

El commit `1f5cfeb` incorpora baterias de pruebas unitarias y de regresion en los cuatro paquetes backend modificados para validar cada invariante introducida en la Ola P1:

1. **`backend/internal/modules/search_bookings/service_test.go`** (`@@ -208,4 +211,166 @@`):
   - `TestRepositorySQLFixes`: valida ausencia de `AT TIME ZONE`, presencia de rango `timestamptz` SARGable (`>= $6 AND < $7` / `>= $2 AND < $3`), prefiltro constante `50000.0` m para GIST, reutilizacion de `p_frac`/`d_frac` desde `geo_matched` hacia `candidates` sin repetir `ST_LineLocatePoint`, uso de `LIMIT $8 OFFSET $9` / `LIMIT $4 OFFSET $5`, ausencia de `FOR UPDATE` en `getTripForQuoteSQL` y conservacion de `FOR UPDATE OF v` en `lockTripForBookingSQL`.
   - `TestParseLimaDateRange`: verifica limites UTC exactos `[2026-12-02T05:00:00Z, 2026-12-03T05:00:00Z)` con zona `America/Lima`, cadena vacia y rechazo de formato invalido.
   - `TestQuoteTripReadOnlyWithoutTx`: verifica con `quoteQueryRowerStub` que `QuoteTrip` ejecuta 5 lecturas sin ningun `FOR UPDATE` y calcula correctamente disponibilidad y monto en `PEN`.

2. **`backend/internal/modules/payments_wallets/payments_test.go`** (`@@ -488,3 +493,409 @@`):
   - `TestRetryPaymentChargesDigitalOutsideTx`: confirma que `ChargeDigital` se ejecuta fuera de transaccion (`inTx=false`), que Fase 1 no usa `FOR UPDATE` y que Fase 3 abre 1 transaccion corta con `FOR UPDATE`.
   - `TestSettleRidePaymentChargesDigitalOutsideTxWhenTxIsNil`: verifica cobro digital fuera de transaccion cuando `tx == nil` y ausencia de `FOR UPDATE` en Fase 1.
   - `TestSettleRidePaymentPreservesAtomicFlowWhenTxProvided`: valida que cuando el llamador pasa `tx != nil`, `ChargeDigital` se ejecuta dentro de dicha transaccion atomica.
   - `TestProcessTipPaymentChargesDigitalOutsideTxWhenTxIsNil`: comprueba que una propina exitosa ejecuta `ChargeDigital` fuera de `tx` antes de abrir 1 transaccion corta de persistencia, y que una propina fallida (`PAYMENT_FAILED`) no abre ninguna transaccion de escritura (`txRuns == 0`).

3. **`backend/internal/shared/auth/auth_test.go`** (`@@ -804,3 +806,318 @@`):
   - `TestMiddlewareAuthSnapshotCacheAndGuards`: verifica con `snapshotStubStore` que el snapshot cacheado atiende `RequireRoles`, `RequireVerifiedIdentity`, `RequireApprovedDriver` y `CheckActiveRestrictions` con 0 queries fallback y reutiliza el cache entre requests, evalua estados negativos (`FORBIDDEN`, `IDENTITY_NOT_VERIFIED`, `DRIVER_NOT_APPROVED`, `USER_RESTRICTED`) sin queries extra y confirma que sesiones inactivas no se cachean.
   - `TestMiddlewareSnapshotTTLExpirationAndInvalidation`: verifica expiracion exacta a los 15 s (cache hit a `+14s`, recarga a `+15s`), invalidacion dirigida por `InvalidateSession` e `InvalidateUser`, eviction por tope de `2048` entradas (ejercitado con `2060` inserciones) y acceso concurrente con 8 goroutines.

4. **`backend/internal/modules/auth_identity/admin_review_test.go`** (`@@ -485,3 +486,163 @@`):
   - `TestAdminSummarySQLUsesSinglePassFilteredCTEs`: verifica los 5 CTEs (`vi_stats`, `sc_stats`, `inv_stats`, `rep_stats`, `usr_stats`), los 14 `COUNT(*) FILTER (WHERE ...)` y una unica referencia `FROM` por cada tabla.
   - `TestPickAvailableReviewerSQLUsesCrossJoinLateral`: comprueba uso de `CROSS JOIN LATERAL`, filtrado/orden por `carga.carga_activa` y calculo unico de cada tabla de carga.
   - `TestGetReviewerAvailabilityReadOnlyAndDefaults`: valida con `availabilityStubDB` que `GET /admin/availability` ejecuta 0 `Exec`/`INSERT` tanto cuando falta fila en `empleado_revisor` (devolviendo defaults `Disponible=true`, `MaxPendientes=10` y cargas calculadas) como cuando existe (1 solo `SELECT`).
   - `TestPasswordOperationsValidateAndHandleNilPoolBeforeTx`: valida deteccion temprana de `repo == nil` en `login` y validacion de contrasena antes de transaccion en `verifyOTP`.

*(Nota de verificacion en esta sesion: la inspeccion de hunks, rutas, simbolos y pruebas se realizo directamente sobre el historial Git del commit `1f5cfeb`; el binario `go` no se encuentra instalado en el entorno actual, por lo que no se ejecuto `go test` ni `./gradlew` durante la generacion de este reporte.)*
