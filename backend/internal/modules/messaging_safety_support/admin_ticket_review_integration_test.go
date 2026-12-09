//go:build integration

package messagingsafetysupport

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/google/uuid"
)

func TestIntegrationUpdateTicketReviewState(t *testing.T) {
	databaseURL := os.Getenv("DATABASE_URL")
	if os.Getenv("APP_ENV") != "development" || databaseURL == "" {
		t.Skip("La prueba requiere Neon dev con APP_ENV=development")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	pool, err := db.NewPool(ctx, databaseURL, db.DefaultTimezone)
	if err != nil {
		t.Fatal("No se pudo conectar a Neon dev")
	}
	defer pool.Close()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())

	var owner, reviewer uuid.UUID
	err = tx.QueryRow(ctx, `
		SELECT owner.id, reviewer.id
		FROM usuario owner CROSS JOIN usuario reviewer
		WHERE owner.id <> reviewer.id LIMIT 1`).Scan(&owner, &reviewer)
	if err != nil {
		t.Fatalf("No se encontraron dos usuarios de dev: %v", err)
	}
	ticketID := uuid.New()
	_, err = tx.Exec(ctx, `
		INSERT INTO ticket_soporte (id, usuario_id, categoria, asunto, descripcion)
		VALUES ($1, $2, 'otro', 'Prueba de revisión', 'Ticket temporal')`, ticketID, owner)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		estado  string
		cerrado bool
	}{
		{"en_proceso", false},
		{"resuelto", true},
	} {
		if _, err := tx.Exec(ctx, updateTicketReviewStateSQL, ticketID, tc.estado, reviewer); err != nil {
			t.Fatalf("Estado %s: %v", tc.estado, err)
		}
		var estado string
		var asignado uuid.UUID
		var cerrado bool
		err := tx.QueryRow(ctx, `SELECT estado, asignado_a, cerrado_at IS NOT NULL
			FROM ticket_soporte WHERE id = $1`, ticketID).Scan(&estado, &asignado, &cerrado)
		if err != nil || estado != tc.estado || asignado != reviewer || cerrado != tc.cerrado {
			t.Fatalf("Estado %s: persistencia incorrecta (estado=%s, cerrado=%t, err=%v)", tc.estado, estado, cerrado, err)
		}
	}
	notification, err := NewRepository(pool).CreateNotification(ctx, tx, owner,
		ticketReviewNotificationCategory, "Ticket resuelto", "Respuesta de prueba", "alta",
		map[string]any{"ticket_id": ticketID.String()})
	if err != nil {
		t.Fatalf("Notificación de revisión: %v", err)
	}
	if notification.UsuarioID != owner || notification.Datos["ticket_id"] != ticketID.String() {
		t.Fatal("La notificación no corresponde al ticket y su solicitante")
	}
}
