package authidentity

import (
	"context"
	"strings"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/auth"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func replaceOTP(ctx context.Context, tx pgx.Tx, user uuid.UUID, msg providers.OTPMessage, hash string) error {
	// A replacement code invalidates all earlier codes for the same msg.Purpose.
	_, err := tx.Exec(ctx, `
		UPDATE codigo_verificacion
		SET usado_at=now()
		WHERE usuario_id=$1 AND proposito=$2 AND usado_at IS NULL`, user, msg.Purpose)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO codigo_verificacion(usuario_id,canal,proposito,destino,codigo_hash,expira_at)
		VALUES($1,$2,$3,$4,$5,$6)`, user, msg.Channel, msg.Purpose, msg.Destination, hash, time.Now().Add(msg.ExpiresIn))
	return err
}

func (req *otpRequest) lockUser(ctx context.Context, tx pgx.Tx) (uuid.UUID, error) {
	var id uuid.UUID
	req.Destino = strings.TrimSpace(req.Destino)
	switch req.Proposito {
	case "recuperar_password", "verificar_correo":
		req.Destino = strings.ToLower(req.Destino)
	case "verificar_telefono":
	default:
		return id, httpx.BadRequest("Proposito invalido.")
	}
	actor, _ := auth.UserIDFromContext(ctx)
	err := tx.QueryRow(ctx, `
		SELECT id FROM usuario
		WHERE estado='activo' AND
		(($1='verificar_telefono' AND telefono=$2) OR ($1<>'verificar_telefono' AND correo=$2)) AND ($3::uuid IS NULL OR id=$3) FOR UPDATE`, req.Proposito, req.Destino, nullableUUID(actor)).Scan(&id)
	return id, err
}

func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}

func recentOTP(ctx context.Context, tx pgx.Tx, user uuid.UUID, purpose string) (bool, error) {
	var recent bool
	err := tx.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM codigo_verificacion
		WHERE usuario_id=$1 AND proposito=$2 AND created_at>now()-interval '1 minute')`, user, purpose).Scan(&recent)
	return recent, err
}

func lockOTP(ctx context.Context, tx pgx.Tx, user uuid.UUID, req otpRequest) (uuid.UUID, string, error) {
	var id uuid.UUID
	var hash string
	err := tx.QueryRow(ctx, `
		SELECT id,codigo_hash FROM codigo_verificacion
		WHERE usuario_id=$1 AND proposito=$2 AND destino=$3 AND usado_at IS NULL AND expira_at>now() AND intentos<max_intentos
		ORDER BY created_at DESC LIMIT 1 FOR UPDATE`, user, req.Proposito, req.Destino).Scan(&id, &hash)
	return id, hash, err
}

func recordWrongCode(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(ctx, `UPDATE codigo_verificacion SET intentos=intentos+1 WHERE id=$1`, id)
	return err
}

func consumeOTP(ctx context.Context, tx pgx.Tx, id, user uuid.UUID, purpose, passwordHash string) error {
	var err error
	if _, err = tx.Exec(ctx, `UPDATE codigo_verificacion SET usado_at=now() WHERE id=$1`, id); err != nil {
		return err
	}
	switch purpose {
	case "recuperar_password":
		if _, err = tx.Exec(ctx, `UPDATE usuario SET password_hash=$2 WHERE id=$1`, user, passwordHash); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `
		UPDATE usuario_sesion
		SET revocado_at=now(),motivo_revocacion='recuperar_password'
		WHERE usuario_id=$1 AND revocado_at IS NULL`, user)
	case "verificar_correo":
		_, err = tx.Exec(ctx, `UPDATE usuario SET correo_verificado=true WHERE id=$1`, user)
	case "verificar_telefono":
		_, err = tx.Exec(ctx, `UPDATE usuario SET telefono_verificado=true WHERE id=$1`, user)
	}
	return err
}
