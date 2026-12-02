package authidentity

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

func createPassenger(ctx context.Context, tx pgx.Tx, req registration, hash string) (uuid.UUID, error) {
	var user uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO usuario(nombres,apellidos,correo,telefono,password_hash,pais_id)
		VALUES($1,$2,$3,NULLIF($4,''),$5,(SELECT id FROM pais
		WHERE codigo_iso2='PE'))
		RETURNING id`, req.Nombres, req.Apellidos, req.Correo, req.Telefono, hash).Scan(&user)
	if err != nil {
		return uuid.Nil, err
	}
	if err = assignRole(ctx, tx, user, "pasajero"); err != nil {
		return uuid.Nil, err
	}
	for _, c := range req.Consentimientos {
		if _, err = tx.Exec(ctx, `
		INSERT INTO consentimiento_usuario(usuario_id,tipo,version_documento,aceptado)
		VALUES($1,$2,$3,$4)`, user, c.Tipo, c.Version, c.Aceptado); err != nil {
			return uuid.Nil, err
		}
	}
	return user, nil
}

func assignRole(ctx context.Context, tx pgx.Tx, id uuid.UUID, role string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO usuario_rol(usuario_id,rol_id)
		VALUES($1,(SELECT id FROM rol
		WHERE codigo=$2 AND activo))
		ON CONFLICT(usuario_id,rol_id) DO UPDATE
		SET activo=true`, id, role)
	return err
}

func lockUserByEmail(ctx context.Context, tx pgx.Tx, email string) (uuid.UUID, string, error) {
	var id uuid.UUID
	var estado string
	err := tx.QueryRow(ctx, `SELECT id, estado FROM usuario WHERE correo=$1 FOR UPDATE`, email).Scan(&id, &estado)
	return id, estado, err
}

func syncGoogleUserProfile(ctx context.Context, tx pgx.Tx, userID uuid.UUID, picture string) error {
	_, err := tx.Exec(ctx, `
		UPDATE usuario
		SET correo_verificado=true,
		foto_perfil=COALESCE(NULLIF(foto_perfil,''), NULLIF($2,'')),
		updated_at=now()
		WHERE id=$1`, userID, picture)
	return err
}

func createGooglePassenger(ctx context.Context, tx pgx.Tx, nombres, apellidos, email, picture, hash string, consents []consent) (uuid.UUID, error) {
	var user uuid.UUID
	err := tx.QueryRow(ctx, `
		INSERT INTO usuario(nombres,apellidos,correo,telefono,password_hash,foto_perfil,pais_id,correo_verificado)
		VALUES($1,$2,$3,NULL,$4,NULLIF($5,''),(SELECT id FROM pais
		WHERE codigo_iso2='PE'),true)
		RETURNING id`, nombres, apellidos, email, hash, picture).Scan(&user)
	if err != nil {
		return uuid.Nil, err
	}
	if err = assignRole(ctx, tx, user, "pasajero"); err != nil {
		return uuid.Nil, err
	}
	for _, c := range consents {
		if _, err = tx.Exec(ctx, `
		INSERT INTO consentimiento_usuario(usuario_id,tipo,version_documento,aceptado)
		VALUES($1,$2,$3,$4)`, user, c.Tipo, c.Version, c.Aceptado); err != nil {
			return uuid.Nil, err
		}
	}
	return user, nil
}
