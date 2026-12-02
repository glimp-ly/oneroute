//go:build integration

package routestrips

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// conductorDePrueba es un conductor aprobado creado solo para una prueba.
//
// Existe para no tocar los datos sembrados de la rama dev compartida de Neon:
// el conductor de seed_dev.sql tiene el viaje RTDEV001 publicado, y como el
// indice uq_conductor_viaje_activo permite un solo viaje activo, probar con el
// obligaba a desactivar RTDEV001, que otros integrantes usan al mismo tiempo.
type conductorDePrueba struct {
	ID         uuid.UUID
	VehiculoID uuid.UUID
}

// nuevoConductorDePrueba crea usuario, perfil de conductor aprobado y vehiculo
// aprobado con identificadores propios, y los elimina al terminar la prueba.
//
// usuario, perfil_conductor y vehiculo pertenecen a auth_identity: se escriben
// aqui unicamente como fixture de prueba, nunca desde el codigo de produccion.
func nuevoConductorDePrueba(t *testing.T, pool *pgxpool.Pool) conductorDePrueba {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	c := conductorDePrueba{ID: uuid.New(), VehiculoID: uuid.New()}
	perfilID := uuid.New()
	sufijo := strings.ToUpper(strings.ReplaceAll(c.ID.String(), "-", "")[:6])

	correo := "prueba." + c.ID.String() + "@routes-trips.test"
	_, err := pool.Exec(ctx, `
        INSERT INTO usuario (id, nombres, apellidos, correo, password_hash)
        VALUES ($1, 'Conductor', $2, $3, 'sin-login')`,
		c.ID, "Prueba "+sufijo, correo)
	if err != nil {
		t.Fatalf("no se pudo crear el usuario de prueba: %v", err)
	}

	// La limpieza se registra apenas existe el usuario: t.Cleanup corre en
	// orden inverso, asi que esta funcion se ejecuta despues de limpiar los
	// viajes, rutas, sesiones y solicitudes que la prueba registre luego.
	t.Cleanup(func() { borrarConductorDePrueba(t, pool, c) })

	if _, err := pool.Exec(ctx, `
        INSERT INTO perfil_conductor (id, usuario_id, estado, aprobado_at)
        VALUES ($1, $2, 'aprobado', NOW())`, perfilID, c.ID); err != nil {
		t.Fatalf("no se pudo crear el perfil de conductor de prueba: %v", err)
	}

	if _, err := pool.Exec(ctx, `
        INSERT INTO vehiculo (id, perfil_conductor_id, placa, marca, modelo, capacidad_pasajeros, estado)
        VALUES ($1, $2, 'T' || $3, 'Toyota', 'Yaris', 4, 'aprobado')`,
		c.VehiculoID, perfilID, sufijo); err != nil {
		t.Fatalf("no se pudo crear el vehiculo de prueba: %v", err)
	}

	return c
}

// borrarConductorDePrueba elimina todo lo que cuelga del conductor de prueba,
// de hijos a padres, por si alguna prueba fallo antes de su propia limpieza.
func borrarConductorDePrueba(t *testing.T, pool *pgxpool.Pool, c conductorDePrueba) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	pasos := []struct {
		que string
		sql string
	}{
		{"solicitudes", `DELETE FROM solicitud_reserva WHERE viaje_id IN (SELECT id FROM viaje WHERE conductor_id = $1)`},
		{"viajes", `DELETE FROM viaje WHERE conductor_id = $1`},
		{"rutas", `DELETE FROM ruta WHERE creado_por = $1`},
		{"sesiones", `DELETE FROM usuario_sesion WHERE usuario_id = $1`},
		{"vehiculos", `DELETE FROM vehiculo WHERE perfil_conductor_id IN (SELECT id FROM perfil_conductor WHERE usuario_id = $1)`},
		{"perfil", `DELETE FROM perfil_conductor WHERE usuario_id = $1`},
		{"usuario", `DELETE FROM usuario WHERE id = $1`},
	}

	for _, paso := range pasos {
		if _, err := pool.Exec(ctx, paso.sql, c.ID); err != nil {
			t.Logf("no se pudo limpiar %s del conductor de prueba %s: %v", paso.que, c.ID, err)
		}
	}
}
