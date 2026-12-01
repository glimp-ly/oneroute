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
