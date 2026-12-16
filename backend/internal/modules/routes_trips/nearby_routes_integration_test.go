//go:build integration

package routestrips

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Un tramo contenido en un recorrido más largo debe coincidir aunque los
// extremos del conductor queden lejos de los extremos de los pasajeros.
func TestDriverPathMatchesNearbyRequestsInOrder(t *testing.T) {
	pool := newTestPool(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	q := ListRouteRequestsQuery{RadiusKm: 1.5, DriverPathEWKT: driverPathEWKT("-79.80,-6.77;-79.99,-6.77")}
	where, order, args := buildListRouteRequestsFilter(uuid.New(), q, nil)
	// Los casos 3 y 4 van en sentido contrario y exceden el radio respectivamente.
	query := `WITH sample(id,x1,x2,y) AS (VALUES
		(1, -79.84, -79.93, -6.78),
		(2, -79.84, -79.93, -6.771),
		(3, -79.93, -79.84, -6.77),
		(4, -79.84, -79.93, -6.80)
	), sr AS (
		SELECT id, 'abierta' AS estado, 1 AS total_esperando, now() AS created_at,
		       ST_SetSRID(ST_MakePoint(x1,y),4326)::geography AS origen_ubicacion,
		       ST_SetSRID(ST_MakePoint(x2,y),4326)::geography AS destino_ubicacion,
		       ST_MakeLine(ST_SetSRID(ST_MakePoint(x1,y),4326), ST_SetSRID(ST_MakePoint(x2,y),4326))::geography AS ruta_actual
		FROM sample
	)
	SELECT array_agg(id ORDER BY ` + order + `) FROM sr WHERE ` + where
	var ids []int32
	if err := pool.QueryRow(ctx, query, args...).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 2 || ids[0] != 2 || ids[1] != 1 {
		t.Fatalf("se esperaba [2 1], se obtuvo %v", ids)
	}
}
