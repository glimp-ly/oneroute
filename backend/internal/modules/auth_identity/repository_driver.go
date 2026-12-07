package authidentity

import (
	"context"
	"errors"
	"strings"

	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func createDriverApplication(ctx context.Context, tx pgx.Tx, user uuid.UUID, p driverRequest, files []*storage.PresignedUploadResult, id *uuid.UUID) error {
	var verified bool
	if err := tx.QueryRow(ctx, "SELECT identidad_verificada FROM usuario WHERE id=$1 FOR UPDATE", user).Scan(&verified); err != nil {
		return err
	}
	if !verified {
		return httpx.IdentityNotVerified("")
	}
	var profile, car uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO perfil_conductor(usuario_id,estado)
		VALUES($1,'pendiente')
		ON CONFLICT(usuario_id) DO UPDATE
		SET estado='pendiente'
		WHERE perfil_conductor.estado IN ('rechazado','no_solicitado')
		RETURNING id`, user).Scan(&profile)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("CONFLICT", "El perfil ya tiene una solicitud activa.")
	}
	if err != nil {
		return err
	}
	v := p.Vehiculo
	err = tx.QueryRow(ctx, `
		INSERT INTO vehiculo(perfil_conductor_id,placa,marca,modelo,anio,color,capacidad_pasajeros)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(placa) DO UPDATE
		SET marca=excluded.marca,modelo=excluded.modelo,anio=excluded.anio,color=excluded.color,capacidad_pasajeros=excluded.capacidad_pasajeros,estado='pendiente'
		WHERE vehiculo.perfil_conductor_id=excluded.perfil_conductor_id AND vehiculo.estado='rechazado'
		RETURNING id`, profile, strings.ToUpper(strings.TrimSpace(v.Placa)), v.Marca, v.Modelo, v.Anio, v.Color, v.Capacidad).Scan(&car)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("CONFLICT", "Placa registrada.")
	}
	if err != nil {
		return err
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO solicitud_conductor(usuario_id,perfil_conductor_id,vehiculo_id)
		VALUES($1,$2,$3)
		RETURNING id`, user, profile, car).Scan(id)
	if err != nil {
		return err
	}
	for i, d := range p.Documentos {
		_, err = tx.Exec(ctx, `
		INSERT INTO documento_conductor(perfil_conductor_id,vehiculo_id,solicitud_conductor_id,tipo,archivo_cifrado)
		VALUES($1,CASE WHEN $4::varchar='licencia' THEN NULL ELSE $2::uuid END,$3,$4,$5)`, profile, car, *id, d.Tipo, files[i].ObjectKey)
		if err != nil {
			return err
		}
	}
	return nil
}

func setDriverDecision(ctx context.Context, tx pgx.Tx, id, actor uuid.UUID, p driverDecision) (uuid.UUID, error) {
	var user, profile, car uuid.UUID
	err := tx.QueryRow(ctx, `
		UPDATE solicitud_conductor
		SET estado=$2,observaciones=$3,revisado_por=$4,revisado_at=now()
		WHERE id=$1 AND estado IN ('pendiente','en_revision')
		RETURNING usuario_id,perfil_conductor_id,vehiculo_id`, id, p.Estado, p.Observaciones, actor).Scan(&user, &profile, &car)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, httpx.Conflict("CONFLICT", "Solicitud inexistente o revisada.")
	}
	if err != nil {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE perfil_conductor
		SET estado=$2::varchar,aprobado_at=CASE WHEN $2='aprobado' THEN now() END
		WHERE id=$1`, profile, p.Estado); err != nil {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `UPDATE vehiculo SET estado=$2 WHERE id=$1 AND perfil_conductor_id=$3`, car, p.Estado, profile); err != nil {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE documento_conductor
		SET estado=$2,revisado_at=now(),revisado_por=$3
		WHERE solicitud_conductor_id=$1`, id, p.Estado, actor); err != nil {
		return uuid.Nil, err
	}
	return user, nil
}

const driverStatusDocsSQL = `
		WITH latest_sol AS (
			SELECT s.id
			FROM solicitud_conductor s
			WHERE s.perfil_conductor_id=$1
			ORDER BY s.presentado_at DESC, s.id DESC
			LIMIT 1
		)
		SELECT d.id,d.tipo,d.estado,d.archivo_cifrado
		FROM documento_conductor d
		WHERE d.perfil_conductor_id=$1
		  AND (
			d.solicitud_conductor_id=(SELECT id FROM latest_sol)
			OR (NOT EXISTS (SELECT 1 FROM latest_sol) AND d.solicitud_conductor_id IS NULL)
		  )
		ORDER BY d.created_at,d.id`

func (r *Repository) driverStatus(ctx context.Context, user uuid.UUID) (*driverStatusResult, error) {
	var status driverStatusResult
	err := r.pool.QueryRow(ctx, `
		SELECT p.id,p.estado,COALESCE((SELECT jsonb_agg(to_jsonb(v)
		ORDER BY v.id) FROM
		(SELECT id,placa,marca,modelo,anio,color,capacidad_pasajeros,estado FROM vehiculo
		WHERE perfil_conductor_id=p.id) v),'[]'::jsonb) FROM perfil_conductor p
		WHERE p.usuario_id=$1`, user).Scan(&status.ID, &status.Estado, &status.Vehiculos)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, driverStatusDocsSQL, status.ID)
	if err != nil {
		return nil, err
	}
	docs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[docStatus])
	status.Documentos = docs
	return &status, err
}
