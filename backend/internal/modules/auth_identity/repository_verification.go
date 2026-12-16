package authidentity

import (
	"context"
	"errors"
	"time"

	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/glimp-ly/oneroute/backend/internal/shared/providers"
	"github.com/glimp-ly/oneroute/backend/internal/shared/storage"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type verificationMeta struct {
	ReviewerID     *uuid.UUID
	ApplicantName  string
	ApplicantEmail string
	CreatedAt      time.Time
}

func saveVerification(ctx context.Context, tx pgx.Tx, user uuid.UUID, p identityRequest, result *providers.IdentityVerificationResult, files []*storage.PresignedUploadResult, id *uuid.UUID) (verificationMeta, error) {
	var meta verificationMeta
	var verified bool
	if err := tx.QueryRow(ctx, `
		SELECT u.identidad_verificada,
		       COALESCE(u.correo, ''),
		       TRIM(COALESCE(u.nombres, '') || ' ' || COALESCE(u.apellidos, ''))
		FROM usuario u
		WHERE u.id=$1
		FOR UPDATE`, user).Scan(&verified, &meta.ApplicantEmail, &meta.ApplicantName); err != nil {
		return meta, err
	}
	var pending bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM verificacion_identidad WHERE usuario_id=$1 AND estado IN ('pendiente','en_revision'))", user).Scan(&pending); err != nil {
		return meta, err
	}
	if verified || pending {
		return meta, httpx.Conflict("CONFLICT", "Existe una verificacion activa.")
	}
	var reviewerID *uuid.UUID
	if result.Status == "pendiente" || result.Status == "en_revision" {
		var rErr error
		reviewerID, rErr = pickAvailableReviewerTx(ctx, tx, []string{"moderador", "admin"}, []uuid.UUID{user})
		if rErr != nil {
			return meta, rErr
		}
	}
	meta.ReviewerID = reviewerID
	err := tx.QueryRow(ctx, `
		INSERT INTO verificacion_identidad(usuario_id,tipo_documento,numero_documento,pais_emisor_id,proveedor,referencia_proveedor,estado,motivo_rechazo,verificado_at,asignado_a,asignado_at)
		VALUES($1,'DNI',$2,(SELECT id FROM pais
		WHERE codigo_iso2='PE'),$3,$4,$5::text,NULLIF($6,''),CASE WHEN $5::text='aprobado' THEN now() END,$7,CASE WHEN $7::uuid IS NOT NULL THEN now() ELSE NULL END)
		RETURNING id, created_at`, user, p.Numero, result.Provider, result.Reference, result.Status, result.RejectionReason, reviewerID).Scan(id, &meta.CreatedAt)
	if err != nil {
		return meta, err
	}
	for i, d := range p.Documentos {
		if _, err = tx.Exec(ctx, `
		INSERT INTO documento_privado(usuario_id,verificacion_identidad_id,tipo_documento,archivo_cifrado,mime_type)
		VALUES($1,$2,$3,$4,$5)`, user, *id, d.Tipo, files[i].ObjectKey, d.Mime); err != nil {
			return meta, err
		}
	}
	if result.Status == "aprobado" {
		_, err = tx.Exec(ctx, "UPDATE usuario SET identidad_verificada=true WHERE id=$1", user)
	}
	return meta, err
}

const updatePrivateDocsDecisionSQL = `
		UPDATE documento_privado
		SET estado=$3
		WHERE verificacion_identidad_id=$1 AND usuario_id=$2`

func privateDocStatusForVerificationDecision(estado string) string {
	if estado == "rechazado" {
		return "rechazado"
	}
	return "vigente"
}

func setVerificationDecision(ctx context.Context, tx pgx.Tx, id, actor uuid.UUID, isAdmin bool, p decision) error {
	var user uuid.UUID
	var asignadoA *uuid.UUID
	var currentEstado string
	err := tx.QueryRow(ctx, `
		SELECT usuario_id,asignado_a,estado
		FROM verificacion_identidad
		WHERE id=$1
		FOR UPDATE`, id).Scan(&user, &asignadoA, &currentEstado)
	if errors.Is(err, pgx.ErrNoRows) {
		return httpx.Conflict("CONFLICT", "Solicitud inexistente o revisada.")
	}
	if err != nil {
		return err
	}
	if currentEstado != "pendiente" && currentEstado != "en_revision" {
		return httpx.Conflict("CONFLICT", "Solicitud inexistente o revisada.")
	}
	if !isAdmin && (asignadoA == nil || *asignadoA != actor) {
		return httpx.Forbidden("Esta solicitud esta asignada a otro revisor.")
	}
	if _, err = tx.Exec(ctx, `
		UPDATE verificacion_identidad
		SET estado=$2::text,revisado_por=$3,motivo_rechazo=CASE WHEN $2::text='rechazado' THEN $4 END,
		verificado_at=CASE WHEN $2::text='aprobado' THEN now() END,
		asignado_a=COALESCE(asignado_a,$3),asignado_at=COALESCE(asignado_at,now()),updated_at=now()
		WHERE id=$1`, id, p.Estado, actor, p.Motivo); err != nil {
		return err
	}
	docEstado := privateDocStatusForVerificationDecision(p.Estado)
	if _, err = tx.Exec(ctx, updatePrivateDocsDecisionSQL, id, user, docEstado); err != nil {
		return err
	}
	if p.Estado == "aprobado" {
		_, err = tx.Exec(ctx, "UPDATE usuario SET identidad_verificada=true WHERE id=$1", user)
	}
	return err
}

func (r *Repository) dniStatus(ctx context.Context, user uuid.UUID) (*dniStatusResult, error) {
	var status dniStatusResult
	err := r.pool.QueryRow(ctx, `
		SELECT id,estado,motivo_rechazo FROM verificacion_identidad
		WHERE usuario_id=$1
		ORDER BY created_at DESC,id LIMIT 1`, user).Scan(&status.ID, &status.Estado, &status.Motivo)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id,tipo_documento,estado,archivo_cifrado FROM documento_privado
		WHERE verificacion_identidad_id=$1 AND usuario_id=$2
		ORDER BY created_at,id`, status.ID, user)
	if err != nil {
		return nil, err
	}
	docs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[docStatus])
	status.Documentos = docs
	return &status, err
}
