package authidentity

import (
	"context"
	"errors"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func (r *Repository) saveGoogleChallenge(ctx context.Context, digest []byte, session *uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `
		WITH expired AS (
			DELETE FROM reto_google WHERE hash IN (
				SELECT hash FROM reto_google WHERE vence_at <= now() LIMIT 100
			)
		)
		INSERT INTO reto_google(hash, sesion_id, vence_at) VALUES($1, $2, now() + interval '5 minutes')`, digest, session)
	return googleStorageError(err)
}

func (r *Repository) consumeGoogleChallenge(ctx context.Context, digest []byte, session *uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `
		DELETE FROM reto_google WHERE hash=$1 AND sesion_id IS NOT DISTINCT FROM $2::uuid AND vence_at>now()`, digest, session)
	if err != nil {
		return googleStorageError(err)
	}
	if tag.RowsAffected() != 1 {
		return invalidGoogleChallenge()
	}
	return nil
}

func lockGoogleUser(ctx context.Context, tx pgx.Tx, subject string) (uuid.UUID, string, error) {
	var user uuid.UUID
	var state string
	err := tx.QueryRow(ctx, `
		SELECT u.id, u.estado FROM identidad_google g JOIN usuario u ON u.id=g.usuario_id
		WHERE g.sujeto=$1 FOR UPDATE OF u`, subject).Scan(&user, &state)
	return user, state, googleStorageError(err)
}

func attachGoogleIdentity(ctx context.Context, tx pgx.Tx, user uuid.UUID, subject string) error {
	if _, err := tx.Exec(ctx, `INSERT INTO identidad_google(sujeto, usuario_id) VALUES($1,$2) ON CONFLICT DO NOTHING`, subject, user); err != nil {
		return googleStorageError(err)
	}
	var linked bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM identidad_google WHERE sujeto=$1 AND usuario_id=$2)`, subject, user).Scan(&linked); err != nil {
		return googleStorageError(err)
	}
	if !linked {
		return httpx.Conflict("GOOGLE_LINK_CONFLICT", "La cuenta de Google o de OneRoute ya tiene un vínculo diferente.")
	}
	return nil
}

func (r *Repository) googleLinkSessionIsRecent(ctx context.Context, session, user uuid.UUID) (bool, error) {
	var recent bool
	err := r.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM usuario_sesion
		WHERE id=$1 AND usuario_id=$2 AND revocado_at IS NULL AND expira_at>now() AND created_at>$3)`,
		session, user, time.Now().Add(-10*time.Minute)).Scan(&recent)
	return recent, err
}

func googleStorageError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "42P01" {
		return unavailable()
	}
	return err
}
