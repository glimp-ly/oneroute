package authidentity

import (
	"context"
	"errors"

	"github.com/glimp-ly/oneroute/backend/internal/shared/contracts"
	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Repository struct{ pool *pgxpool.Pool }

func NewRepository(pool *pgxpool.Pool) *Repository { return &Repository{pool: pool} }

func (r *Repository) GetUserSummary(ctx context.Context, id uuid.UUID) (*contracts.UserSummary, error) {
	return userSummary(ctx, r.pool, id)
}

func userSummary(ctx context.Context, q db.DBTX, id uuid.UUID) (*contracts.UserSummary, error) {
	var u contracts.UserSummary
	err := q.QueryRow(ctx, `
		SELECT u.id,u.nombres,u.apellidos,u.correo,COALESCE(u.telefono,''),u.identidad_verificada,
		COALESCE(p.estado='aprobado',false),u.calificacion_pasajero_promedio,COALESCE(p.calificacion_promedio,0),
		u.total_viajes_pasajero,COALESCE(p.total_viajes,0),
		ARRAY(SELECT r.codigo FROM rol r JOIN usuario_rol ur ON ur.rol_id=r.id
		WHERE ur.usuario_id=u.id AND ur.activo AND r.activo
		ORDER BY r.codigo)
		FROM usuario u
		LEFT JOIN perfil_conductor p ON p.usuario_id=u.id
		WHERE u.id=$1`, id).Scan(
		&u.ID, &u.Nombres, &u.Apellidos, &u.Correo, &u.Telefono, &u.IdentidadVerificada, &u.DriverApproved, &u.CalificacionPasajero, &u.CalificacionConductor, &u.TotalViajesPasajero, &u.TotalViajesConductor, &u.Roles)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, httpx.NotFound("Usuario no encontrado.")
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

func (r *Repository) GetEmergencyContacts(ctx context.Context, id uuid.UUID) ([]contracts.EmergencyContactDTO, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id,nombre,COALESCE(parentesco,''),telefono,es_principal FROM contacto_emergencia
		WHERE usuario_id=$1
		ORDER BY es_principal DESC, created_at,id`, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[contracts.EmergencyContactDTO])
}

func (r *Repository) RecalculateRatingStats(ctx context.Context, tx pgx.Tx, id uuid.UUID, role string) error {
	var lock, update string
	switch role {
	case "conductor":
		lock = "SELECT id FROM perfil_conductor WHERE usuario_id=$1 FOR UPDATE"
		update = `
		UPDATE perfil_conductor
		SET calificacion_promedio=(SELECT COALESCE(avg(puntuacion),0) FROM calificacion
		WHERE evaluado_id=$1 AND rol_evaluado='conductor' AND publicada),
		total_viajes=(SELECT count(*) FROM viaje
		WHERE conductor_id=$1 AND estado='completado'),updated_at=now()
		WHERE usuario_id=$1`
	case "pasajero":
		lock = "SELECT id FROM usuario WHERE id=$1 FOR UPDATE"
		update = `
		UPDATE usuario
		SET calificacion_pasajero_promedio=(SELECT COALESCE(avg(puntuacion),0) FROM calificacion
		WHERE evaluado_id=$1 AND rol_evaluado='pasajero' AND publicada),
		total_viajes_pasajero=(SELECT count(DISTINCT viaje_id) FROM reserva
		WHERE pasajero_id=$1 AND estado='completada'),updated_at=now()
		WHERE id=$1`
	default:
		return httpx.BadRequest("Rol evaluado invalido.")
	}
	return db.WithExistingOrNewTx(ctx, tx, r.pool, func(tx pgx.Tx) error {
		var locked uuid.UUID
		if err := tx.QueryRow(ctx, lock, id).Scan(&locked); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, update, id)
		return err
	})
}

func (r *Repository) logout(ctx context.Context, user, session uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE usuario_sesion
		SET revocado_at=now(),motivo_revocacion='logout'
		WHERE id=$1 AND usuario_id=$2 AND revocado_at IS NULL`, session, user)
	return err
}

func saveDevice(ctx context.Context, q db.DBTX, user uuid.UUID, d Device) (uuid.UUID, error) {
	if d.TokenPush != nil && *d.TokenPush != "" {
		// A refreshed or shared installation token identifies one active device at a time.
		if _, err := q.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, *d.TokenPush); err != nil {
			return uuid.Nil, err
		}
		if _, err := q.Exec(ctx, `
            UPDATE dispositivo SET token_push=NULL
            WHERE token_push=$1 AND (usuario_id<>$2 OR identificador<>$3)`, *d.TokenPush, user, d.Identificador); err != nil {
			return uuid.Nil, err
		}
	}

	var id uuid.UUID
	err := q.QueryRow(ctx, `
		INSERT INTO dispositivo(usuario_id, identificador, plataforma, modelo, so_version, app_version, token_push,ultimo_uso_at)
		VALUES($1,$2,NULLIF($3,''),NULLIF($4,''),NULLIF($5,''),NULLIF($6,''),NULLIF($7,''),now())
		ON CONFLICT(usuario_id,identificador) DO UPDATE
		SET plataforma=COALESCE(excluded.plataforma,dispositivo.plataforma),
		modelo=COALESCE(excluded.modelo,dispositivo.modelo),so_version=COALESCE(excluded.so_version,dispositivo.so_version),
		app_version=COALESCE(excluded.app_version,dispositivo.app_version),token_push=CASE WHEN $7 IS NULL THEN dispositivo.token_push ELSE excluded.token_push END,
		activo=true,ultimo_uso_at=now()
		RETURNING id`, user, d.Identificador, d.Plataforma, d.Modelo, d.SOVersion, d.AppVersion, d.TokenPush).Scan(&id)
	return id, err
}
