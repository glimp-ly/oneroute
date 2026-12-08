package authidentity

import (
	"context"
	"strings"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (p driverRequest) validate() error {
	v := p.Vehiculo
	if strings.TrimSpace(v.Placa) == "" || strings.TrimSpace(v.Marca) == "" || strings.TrimSpace(v.Modelo) == "" || strings.TrimSpace(v.Color) == "" || v.Capacidad < 1 || v.Capacidad > 20 {
		return httpx.BadRequest("Placa, marca, modelo, color y capacidad del vehiculo son obligatorios.")
	}
	required := map[string]bool{"licencia": true, "soat": true, "tarjeta_propiedad": true}
	for _, d := range p.Documentos {
		if !required[d.Tipo] {
			return httpx.BadRequest("Documento invalido o duplicado.")
		}
		delete(required, d.Tipo)
	}
	if len(required) != 0 {
		return httpx.BadRequest("Se requieren licencia, SOAT y tarjeta de propiedad.")
	}
	return nil
}

func (s *Service) apply(ctx context.Context, p driverRequest) (any, error) {
	if err := p.validate(); err != nil {
		return nil, err
	}
	files, err := s.uploads(ctx, p.Documentos)
	if err != nil {
		return nil, err
	}
	user, _ := auth.UserIDFromContext(ctx)
	out := applicationResult{Estado: "pendiente", Documentos: files}
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		return createDriverApplication(ctx, tx, user, p, files, &out.ID)
	})
	return out, err
}

func (s *Service) reviewDriver(ctx context.Context, p driverDecision) (any, error) {
	if err := (decision{Estado: p.Estado}).validate(); err != nil {
		return nil, err
	}
	id, err := uuid.Parse(chi.URLParamFromCtx(ctx, "solicitud_id"))
	if err != nil {
		return nil, httpx.BadRequest("Solicitud invalida.")
	}
	actor, _ := auth.UserIDFromContext(ctx)
	isAdmin, err := s.repo.userHasRole(ctx, s.repo.pool, actor, "admin")
	if err != nil {
		return nil, err
	}
	err = db.WithTx(ctx, s.repo.pool, func(tx pgx.Tx) error {
		user, err := setDriverDecision(ctx, tx, id, actor, isAdmin, p)
		if err != nil {
			return err
		}
		if p.Estado == "aprobado" {
			if s.wallet == nil {
				return unavailable()
			}
			if err = assignRole(ctx, tx, user, "conductor"); err != nil {
				return err
			}
			return s.wallet.EnsureUserWallets(ctx, tx, user)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	_, _, _, _ = s.dispatchQueuedWork(ctx)
	return nil, nil
}

func (s *Service) driverStatus(ctx context.Context) (any, error) {
	user, _ := auth.UserIDFromContext(ctx)
	status, err := s.repo.driverStatus(ctx, user)
	if err != nil || status == nil {
		return nil, err
	}
	err = s.signDownloads(ctx, status.Documentos)
	return status, err
}
