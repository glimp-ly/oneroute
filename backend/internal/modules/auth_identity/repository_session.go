package authidentity

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func lockRefreshSession(ctx context.Context, tx pgx.Tx, digest string) (uuid.UUID, uuid.UUID, error) {
	var session, user uuid.UUID
	err := tx.QueryRow(ctx, `
		SELECT s.id,s.usuario_id FROM usuario_sesion s JOIN usuario u ON u.id=s.usuario_id
		WHERE s.refresh_token_hash=$1 AND s.expira_at>now() AND s.revocado_at IS NULL AND u.estado='activo' FOR UPDATE OF s`, digest).Scan(&session, &user)
	return session, user, err
}

func replaceRefreshToken(ctx context.Context, tx pgx.Tx, session uuid.UUID, hash string, expires time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE usuario_sesion SET refresh_token_hash=$2,expira_at=$3 WHERE id=$1`, session, hash, expires)
	return err
}

func lockCredentials(ctx context.Context, tx pgx.Tx, email string) (uuid.UUID, string, error) {
	var id uuid.UUID
	var hash string
	err := tx.QueryRow(ctx, `SELECT id,password_hash FROM usuario WHERE correo=$1 AND estado='activo' FOR UPDATE`, email).Scan(&id, &hash)
	return id, hash, err
}

func createSession(ctx context.Context, tx pgx.Tx, user uuid.UUID, device *uuid.UUID, digest string, expires time.Time) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO usuario_sesion(usuario_id,dispositivo_id,refresh_token_hash,expira_at)
		VALUES($1,$2,$3,$4)
		RETURNING id`, user, device, digest, expires).Scan(&id)
	if err != nil {
		return uuid.Nil, err
	}
	_, err = tx.Exec(ctx, `UPDATE usuario SET ultimo_acceso_at=now() WHERE id=$1`, user)
	return id, err
}
