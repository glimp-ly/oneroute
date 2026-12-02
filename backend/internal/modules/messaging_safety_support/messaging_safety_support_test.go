package messagingsafetysupport_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	messagingsafetysupport "github.com/glimp-ly/oneroute/backend/internal/modules/messaging_safety_support"
	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
)

type mockIdentityPort struct{}

func (m *mockIdentityPort) GetUserSummary(ctx context.Context, userID uuid.UUID) (*contracts.UserSummary, error) {
	return &contracts.UserSummary{
		ID:        userID,
		Nombres:   "Test",
		Apellidos: "User",
	}, nil
}

func (m *mockIdentityPort) GetEmergencyContacts(ctx context.Context, userID uuid.UUID) ([]contracts.EmergencyContactDTO, error) {
	return []contracts.EmergencyContactDTO{
		{
			ID:          uuid.New(),
			Nombre:      "Contacto Emergencia",
			Telefono:    "+51987654321",
			EsPrincipal: true,
		},
	}, nil
}

func (m *mockIdentityPort) RecalculateRatingStats(ctx context.Context, tx pgx.Tx, userID uuid.UUID, rol string) error {
	return nil
}

func TestMessagingModuleStructs(t *testing.T) {
	userID := uuid.New()
	cmd := contracts.NotifyCmd{
		UserID:   userID,
		Category: "sos",
		Title:    "Prueba SOS",
		Message:  "Mensaje de prueba",
		Priority: "critica",
		SendPush: false,
	}

	if cmd.Category != "sos" {
		t.Fatalf("expected category sos, got %s", cmd.Category)
	}

	svc := messagingsafetysupport.NewService(nil, &mockIdentityPort{}, nil, nil, nil)
	if svc == nil {
		t.Fatal("expected service instance, got nil")
	}
}
