//go:build integration

package routestrips

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

// vehiculoSeedID es el vehiculo aprobado ABC-782 del conductor de seed_dev.sql.
const placaSeed = "ABC-782"

// stubWallet simula el puerto de payments_wallets mientras ese modulo no existe.
type stubWallet struct {
	suficiente bool
	contracts.WalletPort
}

func (s stubWallet) HasSufficientCommissionBalance(context.Context, uuid.UUID) (bool, error) {
	return s.suficiente, nil
}

// vehiculoAprobadoID obtiene el vehiculo aprobado del conductor sembrado.
func vehiculoAprobadoID(t *testing.T, pool *pgxpool.Pool, conductorID uuid.UUID) uuid.UUID {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var id uuid.UUID
	err := pool.QueryRow(ctx, `
        SELECT v.id
        FROM vehiculo v
        JOIN perfil_conductor pc ON pc.id = v.perfil_conductor_id
        WHERE pc.usuario_id = $1 AND v.estado = 'aprobado' AND v.placa = $2`,
		conductorID, placaSeed).Scan(&id)
	if err != nil {
		t.Fatalf("no se encontro el vehiculo aprobado del conductor: %v", err)
	}
	return id
}

// liberarViajeActivo cancela los viajes activos del conductor para que el
// indice uq_conductor_viaje_activo no bloquee la prueba, y los restaura al final.
func liberarViajeActivo(t *testing.T, pool *pgxpool.Pool, conductorID uuid.UUID) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	rows, err := pool.Query(ctx,
		`SELECT id, estado FROM viaje WHERE conductor_id = $1 AND estado IN ('publicado','en_curso')`,
		conductorID)
	if err != nil {
		t.Fatalf("no se pudieron leer los viajes activos: %v", err)
	}

	type previo struct {
		id     uuid.UUID
		estado string
	}
	var previos []previo
	for rows.Next() {
		var p previo
		if err := rows.Scan(&p.id, &p.estado); err != nil {
			rows.Close()
			t.Fatalf("no se pudo leer el viaje activo: %v", err)
		}
		previos = append(previos, p)
	}
	rows.Close()

	for _, p := range previos {
		if _, err := pool.Exec(ctx, `UPDATE viaje SET estado = 'completado' WHERE id = $1`, p.id); err != nil {
			t.Fatalf("no se pudo liberar el viaje activo %s: %v", p.id, err)
		}
	}

	t.Cleanup(func() {
		ctxRestore, cancelRestore := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancelRestore()
		for _, p := range previos {
			if _, err := pool.Exec(ctxRestore, `UPDATE viaje SET estado = $2 WHERE id = $1`, p.id, p.estado); err != nil {
				t.Logf("no se pudo restaurar el viaje %s a %s: %v", p.id, p.estado, err)
			}
		}
	})
}

func cleanupTrip(t *testing.T, pool *pgxpool.Pool, viajeID string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, "DELETE FROM viaje WHERE id = $1", viajeID); err != nil {
			t.Logf("no se pudo limpiar el viaje %s: %v", viajeID, err)
		}
	})
}

// nuevaRutaDePrueba crea una ruta propia para no depender de las sembradas.
func nuevaRutaDePrueba(t *testing.T, svc *Service, pool *pgxpool.Pool, creatorID uuid.UUID) *CreateRouteResponse {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ruta, err := svc.CreateRoute(ctx, creatorID, CreateRouteRequest{
		Nombre:  "Ruta viaje " + uuid.NewString()[:8],
		Origen:  chiclayo,
		Destino: pimentel,
	})
	if err != nil {
		t.Fatalf("no se pudo crear la ruta de prueba: %v", err)
	}
	cleanupRoute(t, pool, ruta.ID)
	return ruta
}

func nuevoRequestDeViaje(rutaID, vehiculoID string) CreateTripRequest {
	precio := 8.00
	return CreateTripRequest{
		RutaID:             rutaID,
		VehiculoID:         vehiculoID,
		SalidaProgramadaAt: time.Now().Add(3 * time.Hour).Format(time.RFC3339),
		CapacidadTotal:     3,
		TipoTarifa:         tarifaPorAsiento,
		// tarifa_km se completa desde configuracion: se omite a proposito.
		PrecioAsientoCompleto: &precio,
		ReglasAbordo:          []string{"No fumar", "Sin mascotas"},
	}
}

func TestCreateTripPublicaConRutaOperativaYSegmentoInicial(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}})
	ruta := nuevaRutaDePrueba(t, svc, pool, conductorID)
	vehiculoID := vehiculoAprobadoID(t, pool, conductorID)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	out, err := svc.CreateTrip(ctx, conductorID, nuevoRequestDeViaje(ruta.ID, vehiculoID.String()))
	if err != nil {
		t.Fatalf("CreateTrip devolvio error: %v", err)
	}
	cleanupTrip(t, pool, out.ID)

	if out.Estado != "publicado" {
		t.Errorf("estado = %q, se esperaba publicado", out.Estado)
	}
	if out.Codigo == "" {
		t.Error("el codigo del viaje vino vacio: lo genera fn_generar_codigo")
	}
	if out.TarifaKm <= 0 {
		t.Errorf("tarifa_km = %v: debio completarse desde configuracion", out.TarifaKm)
	}
	if out.DesvioMaximoKm <= 0 {
		t.Errorf("desvio_maximo_km = %v: debio completarse desde configuracion", out.DesvioMaximoKm)
	}
	if out.TotalParadas != 2 {
		t.Errorf("total_paradas = %d, se esperaban 2 copiadas de la ruta", out.TotalParadas)
	}

	// ruta_operativa es obligatoria: sin ella el viaje no aparece en la busqueda
	// espacial de search_bookings.
	var (
		tieneRutaOperativa bool
		distanciaOperativa float64
		totalSegmentos     int
		capacidadSegmento  int
		fraccionInicio     float64
		fraccionFin        float64
	)
	err = pool.QueryRow(ctx, `
        SELECT v.ruta_operativa IS NOT NULL,
               COALESCE(v.distancia_operativa_km, 0),
               (SELECT COUNT(*)::int FROM viaje_segmento s WHERE s.viaje_id = v.id),
               (SELECT s.capacidad FROM viaje_segmento s WHERE s.viaje_id = v.id ORDER BY s.orden LIMIT 1),
               (SELECT s.fraccion_inicio FROM viaje_segmento s WHERE s.viaje_id = v.id ORDER BY s.orden LIMIT 1),
               (SELECT s.fraccion_fin FROM viaje_segmento s WHERE s.viaje_id = v.id ORDER BY s.orden LIMIT 1)
        FROM viaje v WHERE v.id = $1`, out.ID).
		Scan(&tieneRutaOperativa, &distanciaOperativa, &totalSegmentos, &capacidadSegmento, &fraccionInicio, &fraccionFin)
	if err != nil {
		t.Fatalf("no se pudo verificar el viaje persistido: %v", err)
	}

	if !tieneRutaOperativa {
		t.Error("ruta_operativa quedo nula: el viaje no aparecera en la busqueda espacial")
	}
	if distanciaOperativa <= 0 {
		t.Errorf("distancia_operativa_km = %v, se esperaba mayor que cero", distanciaOperativa)
	}
	if totalSegmentos != 1 {
		t.Errorf("segmentos = %d, se esperaba 1 segmento inicial", totalSegmentos)
	}
	if capacidadSegmento != 3 {
		t.Errorf("capacidad del segmento = %d, se esperaba 3", capacidadSegmento)
	}
	if fraccionInicio != 0 || fraccionFin != 1 {
		t.Errorf("segmento inicial = [%v, %v], se esperaba [0, 1]", fraccionInicio, fraccionFin)
	}

	t.Logf("viaje %s publicado: %.2f km, tarifa_km S/ %.2f, desvio %.2f km",
		out.Codigo, distanciaOperativa, out.TarifaKm, out.DesvioMaximoKm)
}

func TestCreateTripRechazaSegundoViajeActivo(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)
	liberarViajeActivo(t, pool, conductorID)

	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: true}})
	ruta := nuevaRutaDePrueba(t, svc, pool, conductorID)
	vehiculoID := vehiculoAprobadoID(t, pool, conductorID)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	primero, err := svc.CreateTrip(ctx, conductorID, nuevoRequestDeViaje(ruta.ID, vehiculoID.String()))
	if err != nil {
		t.Fatalf("el primer viaje debio publicarse: %v", err)
	}
	cleanupTrip(t, pool, primero.ID)

	_, err = svc.CreateTrip(ctx, conductorID, nuevoRequestDeViaje(ruta.ID, vehiculoID.String()))
	if err == nil {
		t.Fatal("el segundo viaje se publico: uq_conductor_viaje_activo no esta protegiendo")
	}

	var coder httpx.HTTPStatusCoder
	if !errors.As(err, &coder) {
		t.Fatalf("el error no expone estado HTTP: %T (%v)", err, err)
	}
	if coder.HTTPStatus() != http.StatusConflict {
		t.Errorf("status = %d, se esperaba 409. Codigo: %s", coder.HTTPStatus(), coder.ErrorCode())
	}
	t.Logf("segundo viaje rechazado con %d %s", coder.HTTPStatus(), coder.ErrorCode())
}

func TestCreateTripRechazaSaldoDeComisionesInsuficiente(t *testing.T) {
	pool := newTestPool(t)
	conductorID := uuid.MustParse(conductorSeedID)

	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider(), Wallet: stubWallet{suficiente: false}})
	vehiculoID := vehiculoAprobadoID(t, pool, conductorID)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	_, err := svc.CreateTrip(ctx, conductorID, nuevoRequestDeViaje(uuid.NewString(), vehiculoID.String()))
	if err == nil {
		t.Fatal("se esperaba el rechazo por saldo de comisiones insuficiente")
	}

	var appErr *httpx.AppError
	if !errors.As(err, &appErr) {
		t.Fatalf("el error no es *httpx.AppError: %T", err)
	}
	if appErr.Code != "COMMISSION_BALANCE_LOW" {
		t.Errorf("code = %q, se esperaba COMMISSION_BALANCE_LOW", appErr.Code)
	}
}
