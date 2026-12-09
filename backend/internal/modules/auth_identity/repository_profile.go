package authidentity

import (
	"context"
	"encoding/json"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const updateProfileSQL = `
		UPDATE usuario
		SET nombres = COALESCE($2, nombres),
		    apellidos = COALESCE($3, apellidos),
		    telefono_verificado = CASE WHEN $4::varchar IS NOT NULL AND $4::varchar IS DISTINCT FROM telefono THEN false ELSE telefono_verificado END,
		    telefono = COALESCE($4::varchar, telefono),
		    foto_perfil = COALESCE($5, foto_perfil),
		    departamento = COALESCE($6::varchar, departamento),
		    perfil_inicial_pendiente = perfil_inicial_pendiente AND $6::varchar IS NULL
		WHERE id = $1`

func (r *Repository) updateProfile(ctx context.Context, user uuid.UUID, p profilePatch, photo *string) error {
	_, err := r.pool.Exec(ctx, updateProfileSQL, user, p.Nombres, p.Apellidos, p.Telefono, photo, p.Departamento)
	if err != nil {
		return db.MapPgError(err)
	}
	return nil
}

const profileQuerySQL = `
		SELECT to_jsonb(p) FROM (
			SELECT
				u.id,
				u.nombres,
				CASE WHEN u.apellidos = 'OneRoute' AND u.departamento IS NULL
                    AND EXISTS (SELECT 1 FROM identidad_google ig WHERE ig.usuario_id = u.id)
                    THEN '' ELSE u.apellidos END AS apellidos,
                u.departamento,
                u.perfil_inicial_pendiente,
				u.correo,
				u.telefono,
				u.fecha_nacimiento,
				u.foto_perfil,
				u.correo_verificado,
				u.telefono_verificado,
				u.identidad_verificada,
				COALESCE(pc.estado = 'aprobado', false) AS driver_approved,
				u.calificacion_pasajero_promedio AS calificacion_pasajero,
				COALESCE(pc.calificacion_promedio, 0) AS calificacion_conductor,
				u.total_viajes_pasajero,
				COALESCE(pc.total_viajes, 0) AS total_viajes_conductor,
				ARRAY(
					SELECT r.codigo
					FROM rol r
					JOIN usuario_rol ur ON ur.rol_id = r.id
					WHERE ur.usuario_id = u.id AND ur.activo AND r.activo
					ORDER BY r.codigo
				) AS roles
			FROM usuario u
			LEFT JOIN perfil_conductor pc ON pc.usuario_id = u.id
			WHERE u.id = $1
		) p`

func (r *Repository) profile(ctx context.Context, id uuid.UUID) (json.RawMessage, error) {
	var data json.RawMessage
	err := r.pool.QueryRow(ctx, profileQuerySQL, id).Scan(&data)
	return data, err
}

func (r *Repository) saveContact(ctx context.Context, user, id uuid.UUID, c contactFields) (uuid.UUID, error) {
	err := db.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		var locked uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT id FROM usuario WHERE id=$1 FOR UPDATE", user).Scan(&locked); err != nil {
			return err
		}
		if c.Principal != nil && *c.Principal {
			if _, err := tx.Exec(ctx, "UPDATE contacto_emergencia SET es_principal=false WHERE usuario_id=$1 AND es_principal", user); err != nil {
				return err
			}
		}
		if id == uuid.Nil {
			return tx.QueryRow(ctx, `
		INSERT INTO contacto_emergencia(usuario_id,nombre,telefono,parentesco,es_principal)
		VALUES($1,$2,$3,$4,COALESCE($5,false))
		RETURNING id`, user, c.Nombre, c.Telefono, c.Parentesco, c.Principal).Scan(&id)
		}
		tag, err := tx.Exec(ctx, `
		UPDATE contacto_emergencia
		SET nombre=COALESCE($3,nombre),telefono=COALESCE($4,telefono),parentesco=COALESCE($5,parentesco),es_principal=COALESCE($6,es_principal)
		WHERE usuario_id=$1 AND id=$2`, user, id, c.Nombre, c.Telefono, c.Parentesco, c.Principal)
		if err == nil && tag.RowsAffected() == 0 {
			return httpx.NotFound("Contacto no encontrado.")
		}
		return err
	})
	return id, err
}

func (r *Repository) deleteContact(ctx context.Context, user, id uuid.UUID) error {
	tag, err := r.pool.Exec(ctx, `DELETE FROM contacto_emergencia WHERE usuario_id=$1 AND id=$2`, user, id)
	if err == nil && tag.RowsAffected() == 0 {
		return httpx.NotFound("Contacto no encontrado.")
	}
	return err
}
