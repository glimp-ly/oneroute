//go:build integration

package routestrips

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// conductorSeedID es el conductor aprobado que trae seed_dev.sql.
const conductorSeedID = "10000000-0000-0000-0000-000000000002"

// newTestPool abre un pool contra la base indicada en DATABASE_URL.
// En local apunta a PostgreSQL con PostGIS; en CI apunta a la rama dev de Neon.
func newTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		t.Skip("DATABASE_URL no esta definida, se omite la prueba de integracion")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pool, err := db.NewPool(ctx, databaseURL, "America/Lima")
	if err != nil {
		t.Fatalf("no se pudo conectar a la base de datos: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// cleanupRoute borra la ruta creada por la prueba. ruta_punto cae en cascada.
func cleanupRoute(t *testing.T, pool *pgxpool.Pool, rutaID string) {
	t.Helper()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if _, err := pool.Exec(ctx, "DELETE FROM ruta WHERE id = $1", rutaID); err != nil {
			t.Logf("no se pudo limpiar la ruta %s: %v", rutaID, err)
		}
	})
}

func TestCreateRoutePersisteRutaYPuntosConFracciones(t *testing.T) {
	pool := newTestPool(t)
	creatorID := uuid.MustParse(conductorSeedID)

	// Se usa el proveedor mock para no depender de la red en esta prueba:
	// lo que se valida aqui es la persistencia y el calculo de PostGIS.
	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider()})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	paradaIntermedia := PointDTO{Lat: -6.8020, Lng: -79.8880, Nombre: "Cruce Santa Rosa"}

	out, err := svc.CreateRoute(ctx, creatorID, CreateRouteRequest{
		Nombre:  "Prueba Chiclayo - Pimentel " + uuid.NewString()[:8],
		Origen:  chiclayo,
		Destino: pimentel,
		Paradas: []PointDTO{paradaIntermedia},
	})
	if err != nil {
		t.Fatalf("CreateRoute devolvio error: %v", err)
	}
	cleanupRoute(t, pool, out.ID)

	if len(out.Puntos) != 3 {
		t.Fatalf("puntos = %d, se esperaban 3 (origen, parada, destino)", len(out.Puntos))
	}

	casos := []struct {
		indice       int
		tipoEsperado string
		fraccionMin  float64
		fraccionMax  float64
	}{
		{0, puntoTipoOrigen, 0.0, 0.001},
		{1, puntoTipoParada, 0.001, 0.999},
		{2, puntoTipoDestino, 0.999, 1.0},
	}

	for _, caso := range casos {
		t.Run(caso.tipoEsperado, func(t *testing.T) {
			punto := out.Puntos[caso.indice]
			if punto.Tipo != caso.tipoEsperado {
				t.Errorf("tipo = %q, se esperaba %q", punto.Tipo, caso.tipoEsperado)
			}
			if punto.FraccionRuta < caso.fraccionMin || punto.FraccionRuta > caso.fraccionMax {
				t.Errorf("fraccion_ruta = %v, fuera del rango [%v, %v]",
					punto.FraccionRuta, caso.fraccionMin, caso.fraccionMax)
			}
		})
	}

	// Las fracciones y las distancias acumuladas deben crecer a lo largo de la ruta.
	for i := 1; i < len(out.Puntos); i++ {
		if out.Puntos[i].FraccionRuta <= out.Puntos[i-1].FraccionRuta {
			t.Errorf("la fraccion del punto %d (%v) no supera la del punto %d (%v)",
				i, out.Puntos[i].FraccionRuta, i-1, out.Puntos[i-1].FraccionRuta)
		}
		if out.Puntos[i].DistanciaAcumuladaKm < out.Puntos[i-1].DistanciaAcumuladaKm {
			t.Errorf("la distancia acumulada del punto %d retrocede", i)
		}
	}

	if out.DistanciaKm <= 0 {
		t.Errorf("distancia_km = %v, se esperaba un valor mayor que cero", out.DistanciaKm)
	}

	t.Logf("ruta %s: %.2f km, fracciones %.4f / %.4f / %.4f",
		out.ID, out.DistanciaKm,
		out.Puntos[0].FraccionRuta, out.Puntos[1].FraccionRuta, out.Puntos[2].FraccionRuta)
}

func TestListMyRoutesDevuelveLaRutaCreadaConMeta(t *testing.T) {
	pool := newTestPool(t)
	creatorID := uuid.MustParse(conductorSeedID)
	svc := NewService(NewRepository(pool), Dependencies{Routing: geo.NewMockRoutingProvider()})

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	nombre := "Ruta listado " + uuid.NewString()[:8]
	creada, err := svc.CreateRoute(ctx, creatorID, CreateRouteRequest{
		Nombre:  nombre,
		Origen:  chiclayo,
		Destino: pimentel,
	})
	if err != nil {
		t.Fatalf("CreateRoute devolvio error: %v", err)
	}
	cleanupRoute(t, pool, creada.ID)

	rutas, meta, err := svc.ListMyRoutes(ctx, creatorID, ListRoutesQuery{})
	if err != nil {
		t.Fatalf("ListMyRoutes devolvio error: %v", err)
	}
	if meta == nil {
		t.Fatal("meta vino nil, se esperaba la paginacion")
	}
	if meta.Page != defaultPage || meta.Limit != defaultLimit {
		t.Errorf("meta = page %d limit %d, se esperaba page %d limit %d",
			meta.Page, meta.Limit, defaultPage, defaultLimit)
	}
	if meta.Total < 1 {
		t.Errorf("total = %d, se esperaba al menos 1", meta.Total)
	}

	encontrada := false
	for _, ruta := range rutas {
		if ruta.ID == creada.ID {
			encontrada = true
			if ruta.TotalPuntos != 2 {
				t.Errorf("total_puntos = %d, se esperaban 2 (origen y destino)", ruta.TotalPuntos)
			}
			if ruta.Nombre != nombre {
				t.Errorf("nombre = %q, se esperaba %q", ruta.Nombre, nombre)
			}
		}
	}
	if !encontrada {
		t.Errorf("la ruta %s no aparecio en el listado del conductor", creada.ID)
	}
}
