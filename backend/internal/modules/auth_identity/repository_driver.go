package authidentity

import (
	"context"
	"errors"
	"strings"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type driverApplicationMeta struct {
	ReviewerID     *uuid.UUID
	ReviewerEmail  string
	ApplicantName  string
	ApplicantEmail string
}

func fetchUserEmailAndName(ctx context.Context, q db.DBTX, userID uuid.UUID) (email, fullName string, err error) {
	err = q.QueryRow(ctx, `
		SELECT COALESCE(correo, ''),
		       TRIM(COALESCE(nombres, '') || ' ' || COALESCE(apellidos, ''))
		FROM usuario
		WHERE id = $1`, userID).Scan(&email, &fullName)
	return email, fullName, err
}

func createDriverApplication(ctx context.Context, tx pgx.Tx, user uuid.UUID, p driverRequest, files []*storage.PresignedUploadResult, id *uuid.UUID) (driverApplicationMeta, error) {
	var meta driverApplicationMeta
	var hasDNI bool
	if err := tx.QueryRow(ctx, `
		SELECT u.identidad_verificada OR EXISTS(
			SELECT 1 FROM verificacion_identidad vi
			WHERE vi.usuario_id=u.id AND vi.estado IN ('pendiente','en_revision','aprobado')
		),
		COALESCE(u.correo, ''),
		TRIM(COALESCE(u.nombres, '') || ' ' || COALESCE(u.apellidos, ''))
		FROM usuario u WHERE u.id=$1 FOR UPDATE`, user).Scan(&hasDNI, &meta.ApplicantEmail, &meta.ApplicantName); err != nil {
		return meta, err
	}
	if !hasDNI {
		return meta, httpx.IdentityNotVerified("")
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
		return meta, httpx.Conflict("CONFLICT", "El perfil ya tiene una solicitud activa.")
	}
	if err != nil {
		return meta, err
	}
	v := p.Vehiculo
	err = tx.QueryRow(ctx, `
		INSERT INTO vehiculo(perfil_conductor_id,placa,marca,modelo,anio,color,capacidad_pasajeros)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(placa) DO UPDATE
		SET marca=excluded.marca,modelo=excluded.modelo,anio=excluded.anio,color=excluded.color,capacidad_pasajeros=excluded.capacidad_pasajeros,estado='pendiente'
		WHERE vehiculo.perfil_conductor_id=excluded.perfil_conductor_id AND vehiculo.estado='rechazado'
		RETURNING id`, profile, strings.ToUpper(strings.TrimSpace(v.Placa)), strings.TrimSpace(v.Marca), strings.TrimSpace(v.Modelo), v.Anio, strings.TrimSpace(v.Color), v.Capacidad).Scan(&car)
	if errors.Is(err, pgx.ErrNoRows) {
		return meta, httpx.Conflict("CONFLICT", "Placa registrada.")
	}
	if err != nil {
		return meta, err
	}
	reviewerID, err := pickAvailableReviewerTx(ctx, tx, []string{"moderador", "admin"}, []uuid.UUID{user})
	if err != nil {
		return meta, err
	}
	meta.ReviewerID = reviewerID
	if reviewerID != nil {
		if rEmail, _, rErr := fetchUserEmailAndName(ctx, tx, *reviewerID); rErr == nil {
			meta.ReviewerEmail = rEmail
		}
	}
	err = tx.QueryRow(ctx, `
		INSERT INTO solicitud_conductor(usuario_id,perfil_conductor_id,vehiculo_id,asignado_a,asignado_at)
		VALUES($1,$2,$3,$4,CASE WHEN $4::uuid IS NOT NULL THEN now() ELSE NULL END)
		RETURNING id`, user, profile, car, reviewerID).Scan(id)
	if err != nil {
		return meta, err
	}
	for i, d := range p.Documentos {
		_, err = tx.Exec(ctx, `
		INSERT INTO documento_conductor(perfil_conductor_id,vehiculo_id,solicitud_conductor_id,tipo,archivo_cifrado)
		VALUES($1,CASE WHEN $4::varchar='licencia' THEN NULL ELSE $2::uuid END,$3,$4,$5)`, profile, car, *id, d.Tipo, files[i].ObjectKey)
		if err != nil {
			return meta, err
		}
	}
	return meta, nil
}

func setDriverDecision(ctx context.Context, tx pgx.Tx, id, actor uuid.UUID, isAdmin bool, p driverDecision) (uuid.UUID, error) {
	var user, profile, car uuid.UUID
	var asignadoA *uuid.UUID
	var currentEstado string
	err := tx.QueryRow(ctx, `
		SELECT usuario_id,perfil_conductor_id,vehiculo_id,asignado_a,estado
		FROM solicitud_conductor
		WHERE id=$1
		FOR UPDATE`, id).Scan(&user, &profile, &car, &asignadoA, &currentEstado)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, httpx.Conflict("CONFLICT", "Solicitud inexistente o revisada.")
	}
	if err != nil {
		return uuid.Nil, err
	}
	if currentEstado != "pendiente" && currentEstado != "en_revision" {
		return uuid.Nil, httpx.Conflict("CONFLICT", "Solicitud inexistente o revisada.")
	}
	if !isAdmin && (asignadoA == nil || *asignadoA != actor) {
		return uuid.Nil, httpx.Forbidden("Esta solicitud esta asignada a otro revisor.")
	}
	if _, err = tx.Exec(ctx, `
		UPDATE solicitud_conductor
		SET estado=$2,observaciones=$3,revisado_por=$4,revisado_at=now(),
		    asignado_a=COALESCE(asignado_a,$4),asignado_at=COALESCE(asignado_at,now())
		WHERE id=$1`, id, p.Estado, p.Observaciones, actor); err != nil {
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `
		UPDATE perfil_conductor
		SET estado=$2::text,aprobado_at=CASE WHEN $2::text='aprobado' THEN now() END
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
	if p.Estado == "aprobado" {
		var approvedDNI uuid.UUID
		err = tx.QueryRow(ctx, `
			WITH target AS (
				SELECT vi.id
				FROM verificacion_identidad vi
				WHERE vi.usuario_id=$1 AND vi.estado IN ('pendiente','en_revision')
				ORDER BY vi.created_at DESC, vi.id DESC
				LIMIT 1
			)
			UPDATE verificacion_identidad v
			SET estado='aprobado',verificado_at=now(),revisado_por=$2,updated_at=now()
			FROM target
			WHERE v.id=target.id
			RETURNING v.id`, user, actor).Scan(&approvedDNI)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, err
		}
		if err == nil {
			if _, err = tx.Exec(ctx, updatePrivateDocsDecisionSQL, approvedDNI, user, "vigente"); err != nil {
				return uuid.Nil, err
			}
			if _, err = tx.Exec(ctx, `UPDATE usuario SET identidad_verificada=true WHERE id=$1`, user); err != nil {
				return uuid.Nil, err
			}
		}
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
		SELECT p.id,p.estado,
		(SELECT s.observaciones FROM solicitud_conductor s
		 WHERE s.perfil_conductor_id=p.id
		 ORDER BY s.presentado_at DESC, s.id DESC LIMIT 1),
		COALESCE((SELECT jsonb_agg(to_jsonb(v)
		ORDER BY v.id) FROM
		(SELECT id,placa,marca,modelo,anio,color,capacidad_pasajeros,estado FROM vehiculo
		WHERE perfil_conductor_id=p.id) v),'[]'::jsonb) FROM perfil_conductor p
		WHERE p.usuario_id=$1`, user).Scan(&status.ID, &status.Estado, &status.Observaciones, &status.Vehiculos)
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
