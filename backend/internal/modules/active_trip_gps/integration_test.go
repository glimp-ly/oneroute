//go:build integration

package activegps

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// IDs del seed_dev de la rama Neon dev. Solo se usan como padres de las filas
// del Modulo 4; todas las escrituras ocurren dentro de una transaccion que se
// revierte en t.Cleanup, por lo que no se alteran datos compartidos.
const (
	seedViajeID     = "32000000-0000-0000-0000-000000000001"
	seedConductorID = "10000000-0000-0000-0000-000000000002"
	seedReservaID   = "42000000-0000-0000-0000-000000000001"
	seedPasajeroID  = "10000000-0000-0000-0000-000000000003"
)

func integrationRepo(t *testing.T) (*Repository, *pgxpool.Pool) {
	t.Helper()
	databaseURL := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if databaseURL == "" {
		t.Skip("make test-integration requiere DATABASE_URL inyectada por SOPS")
	}
	pool, err := db.NewPool(context.Background(), databaseURL, db.DefaultTimezone)
	if err != nil {
		t.Fatalf("no se pudo conectar a Neon dev: %v", err)
	}
	t.Cleanup(pool.Close)
	return NewRepository(pool), pool
}

func rollbackTx(t *testing.T, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()
	tx, err := pool.BeginTx(context.Background(), pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		t.Fatalf("no se pudo iniciar la transaccion de prueba: %v", err)
	}
	t.Cleanup(func() {
		_ = tx.Rollback(context.Background())
	})
	return tx
}

// requireSeed verifica que los padres del seed_dev existan antes de insertar
// filas del Modulo 4. Solo lee: nunca crea datos de otros modulos.
func requireSeed(t *testing.T, tx pgx.Tx) {
	t.Helper()
	var listo bool
	err := tx.QueryRow(context.Background(), `
SELECT EXISTS (SELECT 1 FROM viaje WHERE id = $1)
   AND EXISTS (SELECT 1 FROM reserva WHERE id = $2)`,
		uuid.MustParse(seedViajeID), uuid.MustParse(seedReservaID)).Scan(&listo)
	if err != nil {
		t.Fatalf("no se pudo verificar el seed_dev: %v", err)
	}
	if !listo {
		t.Skip("la rama dev no tiene cargado seed_dev")
	}
}

// Caso critico: reenviar el mismo client_event_id mantiene una sola fila GPS.
func TestIntegrationIdempotenciaLoteGPS(t *testing.T) {
	repo, pool := integrationRepo(t)
	tx := rollbackTx(t, pool)
	requireSeed(t, tx)
	ctx := context.Background()

	evento := uuid.New()
	parametros := gpsInsertParams{
		ViajeID:       uuid.MustParse(seedViajeID),
		ConductorID:   uuid.MustParse(seedConductorID),
		ClientEventID: evento,
		Punto:         geo.Point{Lat: -12.1191, Lng: -77.0290},
		RegistradoAt:  time.Now().UTC(),
	}

	primero, err := repo.InsertGPSPoint(ctx, tx, parametros)
	if err != nil {
		t.Fatalf("primera insercion GPS fallo: %v", err)
	}
	segundo, err := repo.InsertGPSPoint(ctx, tx, parametros)
	if err != nil {
		t.Fatalf("segunda insercion GPS fallo: %v", err)
	}
	if !primero || segundo {
		t.Fatalf("idempotencia incorrecta: primero=%v segundo=%v", primero, segundo)
	}

	var filas int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM viaje_ubicacion_gps WHERE client_event_id = $1`, evento).Scan(&filas); err != nil {
		t.Fatalf("no se pudo contar el lote GPS: %v", err)
	}
	if filas != 1 {
		t.Fatalf("se esperaba 1 fila GPS y hay %d", filas)
	}
}

// Caso critico: el no-show se rechaza antes del vencimiento de la espera.
func TestIntegrationNoShowAntesDelVencimiento(t *testing.T) {
	repo, pool := integrationRepo(t)
	tx := rollbackTx(t, pool)
	requireSeed(t, tx)
	ctx := context.Background()

	reservaID := uuid.MustParse(seedReservaID)
	llegada := time.Now().UTC()
	vencimiento := llegada.Add(5 * time.Minute)
	if _, err := repo.UpsertNoShowArrival(ctx, tx, reservaID, llegada, vencimiento, uuid.MustParse(seedConductorID)); err != nil {
		t.Fatalf("no se pudo registrar la llegada: %v", err)
	}
	marcado, err := repo.MarkNoShow(ctx, tx, reservaID, uuid.MustParse(seedConductorID), "")
	if err != nil {
		t.Fatalf("MarkNoShow fallo: %v", err)
	}
	if !marcado.IsZero() {
		t.Fatal("el no-show no debio marcarse antes del vencimiento")
	}
}

// Caso critico: la calificacion se programa a 24 horas si la contraparte no
// califico, y se consulta correctamente el estado de publicacion.
func TestIntegrationCalificacionCiega(t *testing.T) {
	repo, pool := integrationRepo(t)
	tx := rollbackTx(t, pool)
	requireSeed(t, tx)
	ctx := context.Background()

	reservaID := uuid.MustParse(seedReservaID)
	evaluadorID := uuid.MustParse(seedPasajeroID)
	programar := time.Now().UTC().Add(24 * time.Hour)
	id, err := repo.InsertCalificacion(ctx, tx, calificacionParams{
		ReservaID:   reservaID,
		EvaluadorID: evaluadorID,
		EvaluadoID:  uuid.MustParse(seedConductorID),
		RolEvaluado: "conductor",
		Puntuacion:  5,
		Etiquetas:   []byte("[]"),
		Publicada:   false,
		PublicarAt:  &programar,
	})
	if err != nil || id == uuid.Nil {
		t.Fatalf("no se pudo insertar la calificacion: %v", err)
	}

	contraparte, err := repo.CounterpartRated(ctx, tx, reservaID, evaluadorID)
	if err != nil {
		t.Fatalf("no se pudo consultar la contraparte: %v", err)
	}
	if contraparte {
		t.Fatal("no debia existir una calificacion de la contraparte")
	}
}

// Caso critico: un enlace se resuelve solo por hash de token y se puede revocar.
func TestIntegrationEnlaceSeguimiento(t *testing.T) {
	repo, pool := integrationRepo(t)
	tx := rollbackTx(t, pool)
	requireSeed(t, tx)
	ctx := context.Background()

	token := strings.Repeat("a", 64)
	suma := sha256.Sum256([]byte(token))
	hash := hex.EncodeToString(suma[:])
	conductorID := uuid.MustParse(seedConductorID)

	id, _, err := repo.InsertTrackingLink(ctx, tx, trackingLinkParams{
		ViajeID:     uuid.MustParse(seedViajeID),
		CreadoPor:   conductorID,
		TokenHash:   hash,
		TipoCreador: "conductor",
		ExpiraAt:    time.Now().UTC().Add(time.Hour),
	})
	if err != nil || id == uuid.Nil {
		t.Fatalf("no se pudo crear el enlace: %v", err)
	}

	fila, err := repo.GetPublicTracking(ctx, tx, hash)
	if err != nil || fila == nil {
		t.Fatalf("no se pudo resolver el enlace publico: %v", err)
	}
	if fila.ViajeID != uuid.MustParse(seedViajeID) || !fila.Activo {
		t.Fatalf("proyeccion publica incorrecta: %+v", fila)
	}

	revocado, err := repo.RevokeTrackingLink(ctx, tx, id, conductorID)
	if err != nil || revocado == nil || revocado.Activo {
		t.Fatalf("la revocacion del enlace fallo: %+v %v", revocado, err)
	}
}
