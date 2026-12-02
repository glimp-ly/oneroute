//go:build integration

package routestrips

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/geo"
)

// TestPreviewRouteContraOSRMReal verifica la vista previa contra el servidor
// publico de OSRM con una ruta real de Lambayeque (Chiclayo - Pimentel).
//
//	go test -tags=integration ./internal/modules/routes_trips/...
func TestPreviewRouteContraOSRMReal(t *testing.T) {
	baseURL := os.Getenv("OSRM_BASE_URL")
	if baseURL == "" {
		baseURL = "https://router.project-osrm.org"
	}

	provider, err := geo.NewOSRMProvider(baseURL, 8*time.Second)
	if err != nil {
		t.Fatalf("no se pudo crear el proveedor OSRM: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	out, err := NewService(nil, Dependencies{Routing: provider}).PreviewRoute(ctx, PreviewRouteRequest{
		Origen:  chiclayo,
		Destino: pimentel,
	})
	if err != nil {
		t.Skipf("OSRM publico no disponible, se omite la prueba: %v", err)
	}

	// La distancia por carretera entre Chiclayo y Pimentel ronda los 12-20 km.
	if out.DistanciaKm < 8 || out.DistanciaKm > 30 {
		t.Errorf("distancia_km = %.2f, fuera del rango esperado para Chiclayo - Pimentel", out.DistanciaKm)
	}
	if out.DuracionMin <= 0 || out.DuracionMin > 90 {
		t.Errorf("duracion_min = %d, fuera del rango esperado", out.DuracionMin)
	}
	if out.GeoJSON == nil {
		t.Fatal("geojson vino vacio")
	}

	t.Logf("Chiclayo - Pimentel: %.2f km, %d min", out.DistanciaKm, out.DuracionMin)
}
