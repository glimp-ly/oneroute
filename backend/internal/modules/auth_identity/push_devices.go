package authidentity

import (
	"context"
	"errors"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func (r *Repository) registerSessionDevice(ctx context.Context, user, session uuid.UUID, device Device) error {
	return db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var locked uuid.UUID
		err := tx.QueryRow(ctx, `
			SELECT id FROM usuario_sesion
			WHERE id=$1 AND usuario_id=$2 AND revocado_at IS NULL AND expira_at>now()
			FOR UPDATE`, session, user).Scan(&locked)
		if errors.Is(err, pgx.ErrNoRows) {
			return httpx.Unauthorized("La sesión del dispositivo ya no está activa.")
		}
		if err != nil {
			return err
		}
		id, err := saveDevice(ctx, tx, user, device)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE usuario_sesion SET dispositivo_id=$2 WHERE id=$1`, session, id)
		return err
	})
}

func (r *Repository) ActiveAndroidPushTokens(ctx context.Context, user uuid.UUID) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT d.token_push
		FROM dispositivo d JOIN usuario u ON u.id=d.usuario_id
		WHERE d.usuario_id=$1 AND u.estado='activo' AND d.plataforma='android'
		  AND d.activo AND d.token_push IS NOT NULL AND d.token_push <> ''
		  AND EXISTS (
		    SELECT 1 FROM usuario_sesion s
		    WHERE s.dispositivo_id=d.id AND s.usuario_id=d.usuario_id
		      AND s.revocado_at IS NULL AND s.expira_at>now()
		  )`, user)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func (r *Repository) ClearRejectedPushToken(ctx context.Context, user uuid.UUID, token string) error {
	_, err := r.pool.Exec(ctx, `UPDATE dispositivo SET token_push=NULL WHERE usuario_id=$1 AND token_push=$2`, user, token)
	return err
}
