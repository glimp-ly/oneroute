package auth

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/glimp-ly/oneroute/backend/internal/shared/db"
	"github.com/glimp-ly/oneroute/backend/internal/shared/httpx"
)

const (
	snapshotTTL        = 15 * time.Second
	maxSnapshotEntries = 2048

	queryAuthSnapshot = `
		SELECT
			EXISTS (
				SELECT 1
				FROM usuario u
				INNER JOIN usuario_sesion s ON s.usuario_id = u.id
				WHERE u.id = $1
				  AND s.id = $2
				  AND u.estado = 'activo'
				  AND s.revocado_at IS NULL
				  AND s.expira_at > NOW()
			) AS session_active,
			COALESCE((
				SELECT u.identidad_verificada
				FROM usuario u
				WHERE u.id = $1
				  AND u.estado = 'activo'
			), FALSE) AS identidad_verificada,
			EXISTS (
				SELECT 1
				FROM perfil_conductor pc
				WHERE pc.usuario_id = $1
				  AND pc.estado = 'aprobado'
			) AS driver_approved,
			COALESCE(ARRAY(
				SELECT DISTINCT r.codigo::text
				FROM usuario_rol ur
				INNER JOIN rol r ON r.id = ur.rol_id
				WHERE ur.usuario_id = $1
				  AND ur.activo = TRUE
				  AND r.activo = TRUE
				ORDER BY r.codigo::text
			), ARRAY[]::text[]) AS active_roles,
			COALESCE(ARRAY(
				SELECT DISTINCT rp.alcance::text
				FROM restriccion_preventiva rp
				WHERE rp.usuario_id = $1
				  AND rp.activa = TRUE
				  AND (rp.termina_at IS NULL OR rp.termina_at > NOW())
				ORDER BY rp.alcance::text
			), ARRAY[]::text[]) AS active_restrictions`

	queryActiveSession = `
		SELECT EXISTS (
			SELECT 1
			FROM usuario u
			INNER JOIN usuario_sesion s ON s.usuario_id = u.id
			WHERE u.id = $1
			  AND s.id = $2
			  AND u.estado = 'activo'
			  AND s.revocado_at IS NULL
			  AND s.expira_at > NOW()
		)`

	queryHasAnyActiveRole = `
		SELECT EXISTS (
			SELECT 1
			FROM usuario_rol ur
			INNER JOIN rol r ON r.id = ur.rol_id
			WHERE ur.usuario_id = $1
			  AND ur.activo = TRUE
			  AND r.activo = TRUE
			  AND r.codigo = ANY($2)
		)`

	queryIdentityVerified = `
		SELECT EXISTS (
			SELECT 1
			FROM usuario
			WHERE id = $1
			  AND estado = 'activo'
			  AND identidad_verificada = TRUE
		)`

	queryDriverApproved = `
		SELECT EXISTS (
			SELECT 1
			FROM perfil_conductor
			WHERE usuario_id = $1
			  AND estado = 'aprobado'
		)`

	queryActiveRestriction = `
		SELECT EXISTS (
			SELECT 1
			FROM restriccion_preventiva
			WHERE usuario_id = $1
			  AND activa = TRUE
			  AND (termina_at IS NULL OR termina_at > NOW())
			  AND alcance = ANY($2)
		)`
)

// AuthStore defines the database query contract required by Middleware.
// It is satisfied by *pgxpool.Pool, pgx.Tx, and db.DBTX.
type AuthStore = db.DBTX

// AuthSnapshot captures a short-lived authorization snapshot for an authenticated session.
type AuthSnapshot struct {
	SessionActive     bool
	IdentityVerified  bool
	DriverApproved    bool
	Roles             []string
	RestrictionScopes []string
	ExpiresAt         time.Time
}

// SnapshotStore optionally allows a store (such as test doubles) to provide
// the consolidated authorization snapshot without a *pgxpool.Pool.
type SnapshotStore interface {
	LoadAuthSnapshot(ctx context.Context, userID, sessionID uuid.UUID) (AuthSnapshot, error)
}

type authSnapshotCtxKey struct{}

// WithAuthSnapshot returns a copy of ctx carrying the authorization snapshot.
func WithAuthSnapshot(ctx context.Context, snap *AuthSnapshot) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, authSnapshotCtxKey{}, snap)
}

// AuthSnapshotFromContext retrieves the authorization snapshot stored in ctx, if present.
func AuthSnapshotFromContext(ctx context.Context) (*AuthSnapshot, bool) {
	if ctx == nil {
		return nil, false
	}
	snap, ok := ctx.Value(authSnapshotCtxKey{}).(*AuthSnapshot)
	if !ok || snap == nil {
		return nil, false
	}
	return snap, true
}

type cachedSnapshot struct {
	userID   uuid.UUID
	snapshot AuthSnapshot
}

// Middleware enforces JWT authentication, session validity, and database-backed
// role, identity, driver, and preventive restriction guards.
type Middleware struct {
	manager *Manager
	store   db.DBTX

	mu           sync.RWMutex
	snapshots    map[uuid.UUID]cachedSnapshot
	userSessions map[uuid.UUID]map[uuid.UUID]struct{}
	now          func() time.Time
}

// NewMiddleware constructs an authentication and authorization Middleware.
func NewMiddleware(manager *Manager, store db.DBTX) *Middleware {
	return &Middleware{
		manager:      manager,
		store:        store,
		snapshots:    make(map[uuid.UUID]cachedSnapshot),
		userSessions: make(map[uuid.UUID]map[uuid.UUID]struct{}),
		now:          time.Now,
	}
}

// WithClock overrides the time source used by the snapshot cache (primarily for tests).
func (m *Middleware) WithClock(now func() time.Time) *Middleware {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if now == nil {
		m.now = time.Now
	} else {
		m.now = now
	}
	return m
}

// InvalidateSession evicts any cached authorization snapshot for sessionID.
func (m *Middleware) InvalidateSession(sessionID uuid.UUID) {
	if m == nil || sessionID == uuid.Nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deleteSessionLocked(sessionID)
}

// InvalidateUser evicts all cached authorization snapshots belonging to userID.
func (m *Middleware) InvalidateUser(userID uuid.UUID) {
	if m == nil || userID == uuid.Nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	sessions := m.userSessions[userID]
	for sid := range sessions {
		delete(m.snapshots, sid)
	}
	delete(m.userSessions, userID)
}

// AuthenticateToken validates a raw JWT access token (or Bearer token), confirms
// the user is active and the session is not revoked or expired in PostgreSQL,
// and returns the authenticated user UUID. It satisfies realtime.TokenValidator.
func (m *Middleware) AuthenticateToken(ctx context.Context, token string) (uuid.UUID, error) {
	trimmed := strings.TrimSpace(token)
	if len(trimmed) > 7 && strings.EqualFold(trimmed[:7], "Bearer ") {
		trimmed = strings.TrimSpace(trimmed[7:])
	}
	claims, _, err := m.authenticateToken(ctx, trimmed)
	if err != nil {
		return uuid.Nil, err
	}
	return claims.UserID, nil
}

// RequireAuth extracts the Bearer access token, validates JWT signature and expiry,
// verifies active user/session state in PostgreSQL, and attaches Claims and
// authorization snapshot (when supported) to context.
func (m *Middleware) RequireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := extractBearerToken(r.Header.Get("Authorization"))
		if !ok {
			httpx.WriteError(w, httpx.Unauthorized("Token de autorizacion requerido."))
			return
		}

		claims, snap, err := m.authenticateToken(r.Context(), token)
		if err != nil {
			httpx.WriteError(w, err)
			return
		}

		ctx := WithClaims(r.Context(), claims)
		if snap != nil {
			ctx = WithAuthSnapshot(ctx, snap)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequireRoles verifies that the authenticated user holds at least one active role among roles,
// preferring the request-scoped AuthSnapshot when available.
func (m *Middleware) RequireRoles(roles ...string) func(http.Handler) http.Handler {
	normalized := normalizeNonEmpty(roles)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := m.requireClaims(w, r)
			if !ok {
				return
			}
			if len(normalized) == 0 {
				httpx.WriteError(w, httpx.Forbidden("No tienes permisos para realizar esta accion."))
				return
			}

			var (
				allowed bool
				err     error
			)
			if snap, hasSnap := AuthSnapshotFromContext(r.Context()); hasSnap {
				allowed = hasAnyMatch(snap.Roles, normalized)
			} else {
				allowed, err = m.queryExists(r.Context(), queryHasAnyActiveRole, claims.UserID, normalized)
				if err != nil {
					httpx.WriteError(w, httpx.Internal(err))
					return
				}
			}
			if !allowed {
				httpx.WriteError(w, httpx.Forbidden("No tienes el rol requerido para realizar esta accion."))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// RequireVerifiedIdentity verifies that usuario.identidad_verificada is TRUE,
// preferring the request-scoped AuthSnapshot when available.
func (m *Middleware) RequireVerifiedIdentity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := m.requireClaims(w, r)
		if !ok {
			return
		}

		var (
			verified bool
			err      error
		)
		if snap, hasSnap := AuthSnapshotFromContext(r.Context()); hasSnap {
			verified = snap.IdentityVerified
		} else {
			verified, err = m.queryExists(r.Context(), queryIdentityVerified, claims.UserID)
			if err != nil {
				httpx.WriteError(w, httpx.Internal(err))
				return
			}
		}
		if !verified {
			httpx.WriteError(w, httpx.IdentityNotVerified(""))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// RequireApprovedDriver verifies that perfil_conductor.estado is 'aprobado',
// preferring the request-scoped AuthSnapshot when available.
func (m *Middleware) RequireApprovedDriver(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		claims, ok := m.requireClaims(w, r)
		if !ok {
			return
		}

		var (
			approved bool
			err      error
		)
		if snap, hasSnap := AuthSnapshotFromContext(r.Context()); hasSnap {
			approved = snap.DriverApproved
		} else {
			approved, err = m.queryExists(r.Context(), queryDriverApproved, claims.UserID)
			if err != nil {
				httpx.WriteError(w, httpx.Internal(err))
				return
			}
		}
		if !approved {
			httpx.WriteError(w, httpx.DriverNotApproved(""))
			return
		}

		next.ServeHTTP(w, r)
	})
}

// CheckActiveRestrictions blocks requests when the user has an active preventive
// restriction matching any of scopes or 'total', preferring the request-scoped
// AuthSnapshot when available.
func (m *Middleware) CheckActiveRestrictions(scopes ...string) func(http.Handler) http.Handler {
	effectiveScopes := normalizeScopesWithTotal(scopes)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			claims, ok := m.requireClaims(w, r)
			if !ok {
				return
			}

			var (
				restricted bool
				err        error
			)
			if snap, hasSnap := AuthSnapshotFromContext(r.Context()); hasSnap {
				restricted = hasAnyMatch(snap.RestrictionScopes, effectiveScopes)
			} else {
				restricted, err = m.queryExists(r.Context(), queryActiveRestriction, claims.UserID, effectiveScopes)
				if err != nil {
					httpx.WriteError(w, httpx.Internal(err))
					return
				}
			}
			if restricted {
				httpx.WriteError(w, httpx.UserRestricted(""))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

func (m *Middleware) authenticateToken(ctx context.Context, token string) (*Claims, *AuthSnapshot, error) {
	if m == nil || m.manager == nil || m.store == nil {
		return nil, nil, httpx.Internal(errors.New("auth: middleware is not initialized"))
	}
	if strings.TrimSpace(token) == "" {
		return nil, nil, httpx.Unauthorized("Token de autorizacion requerido.").WithCause(ErrInvalidToken)
	}

	claims, err := m.manager.ParseAccessToken(token)
	if err != nil {
		if errors.Is(err, ErrTokenExpired) {
			return nil, nil, httpx.TokenExpired("").WithCause(err)
		}
		return nil, nil, httpx.Unauthorized("Token de acceso invalido.").WithCause(err)
	}

	if snap, ok := m.getCachedSnapshot(claims.SessionID, claims.UserID); ok {
		return claims, snap, nil
	}

	loaded, supported, err := m.loadAuthSnapshot(ctx, claims.UserID, claims.SessionID)
	if err != nil {
		return nil, nil, httpx.Internal(err)
	}
	if supported {
		if !loaded.SessionActive {
			return nil, nil, httpx.Unauthorized("La sesion es invalida o el usuario no esta activo.").WithCause(ErrInvalidToken)
		}
		cached := m.putCachedSnapshot(claims.UserID, claims.SessionID, loaded)
		return claims, cached, nil
	}

	active, err := m.queryExists(ctx, queryActiveSession, claims.UserID, claims.SessionID)
	if err != nil {
		return nil, nil, httpx.Internal(err)
	}
	if !active {
		return nil, nil, httpx.Unauthorized("La sesion es invalida o el usuario no esta activo.").WithCause(ErrInvalidToken)
	}

	return claims, nil, nil
}

func (m *Middleware) loadAuthSnapshot(ctx context.Context, userID, sessionID uuid.UUID) (AuthSnapshot, bool, error) {
	if loader, ok := m.store.(SnapshotStore); ok {
		snap, err := loader.LoadAuthSnapshot(ctx, userID, sessionID)
		if err != nil {
			return AuthSnapshot{}, true, err
		}
		return snap, true, nil
	}

	switch m.store.(type) {
	case *pgxpool.Pool, pgx.Tx:
		var snap AuthSnapshot
		err := m.store.QueryRow(ctx, queryAuthSnapshot, userID, sessionID).Scan(
			&snap.SessionActive,
			&snap.IdentityVerified,
			&snap.DriverApproved,
			&snap.Roles,
			&snap.RestrictionScopes,
		)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return AuthSnapshot{}, true, nil
			}
			return AuthSnapshot{}, true, err
		}
		return snap, true, nil
	default:
		return AuthSnapshot{}, false, nil
	}
}

func (m *Middleware) currentTime() time.Time {
	if m == nil {
		return time.Now()
	}
	m.mu.RLock()
	fn := m.now
	m.mu.RUnlock()
	if fn == nil {
		return time.Now()
	}
	return fn()
}

func (m *Middleware) getCachedSnapshot(sessionID, userID uuid.UUID) (*AuthSnapshot, bool) {
	if m == nil || sessionID == uuid.Nil || userID == uuid.Nil {
		return nil, false
	}
	now := m.currentTime()

	m.mu.RLock()
	entry, ok := m.snapshots[sessionID]
	m.mu.RUnlock()
	if !ok || entry.userID != userID || !entry.snapshot.SessionActive {
		return nil, false
	}
	if !now.Before(entry.snapshot.ExpiresAt) {
		m.mu.Lock()
		if cur, exists := m.snapshots[sessionID]; exists && !now.Before(cur.snapshot.ExpiresAt) {
			m.deleteSessionLocked(sessionID)
		}
		m.mu.Unlock()
		return nil, false
	}
	return cloneSnapshot(entry.snapshot), true
}

func (m *Middleware) putCachedSnapshot(userID, sessionID uuid.UUID, snap AuthSnapshot) *AuthSnapshot {
	now := m.currentTime()
	stored := AuthSnapshot{
		SessionActive:     snap.SessionActive,
		IdentityVerified:  snap.IdentityVerified,
		DriverApproved:    snap.DriverApproved,
		Roles:             slices.Clone(snap.Roles),
		RestrictionScopes: slices.Clone(snap.RestrictionScopes),
		ExpiresAt:         now.Add(snapshotTTL),
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.snapshots == nil {
		m.snapshots = make(map[uuid.UUID]cachedSnapshot)
	}
	if m.userSessions == nil {
		m.userSessions = make(map[uuid.UUID]map[uuid.UUID]struct{})
	}

	if existing, ok := m.snapshots[sessionID]; ok {
		if existing.userID != userID {
			m.removeSessionFromUserLocked(existing.userID, sessionID)
		}
	} else if len(m.snapshots) >= maxSnapshotEntries {
		m.evictSnapshotsLocked(now)
	}

	m.snapshots[sessionID] = cachedSnapshot{
		userID:   userID,
		snapshot: stored,
	}
	sessions := m.userSessions[userID]
	if sessions == nil {
		sessions = make(map[uuid.UUID]struct{})
		m.userSessions[userID] = sessions
	}
	sessions[sessionID] = struct{}{}

	return cloneSnapshot(stored)
}

func (m *Middleware) evictSnapshotsLocked(now time.Time) {
	for sid, entry := range m.snapshots {
		if !now.Before(entry.snapshot.ExpiresAt) {
			m.deleteSessionLocked(sid)
		}
	}
	if len(m.snapshots) < maxSnapshotEntries {
		return
	}
	var victim uuid.UUID
	var earliest time.Time
	first := true
	for sid, entry := range m.snapshots {
		if first || entry.snapshot.ExpiresAt.Before(earliest) {
			victim = sid
			earliest = entry.snapshot.ExpiresAt
			first = false
		}
	}
	if !first {
		m.deleteSessionLocked(victim)
	}
}

func (m *Middleware) deleteSessionLocked(sessionID uuid.UUID) {
	entry, ok := m.snapshots[sessionID]
	if !ok {
		return
	}
	delete(m.snapshots, sessionID)
	m.removeSessionFromUserLocked(entry.userID, sessionID)
}

func (m *Middleware) removeSessionFromUserLocked(userID, sessionID uuid.UUID) {
	sessions := m.userSessions[userID]
	if sessions == nil {
		return
	}
	delete(sessions, sessionID)
	if len(sessions) == 0 {
		delete(m.userSessions, userID)
	}
}

func cloneSnapshot(s AuthSnapshot) *AuthSnapshot {
	return &AuthSnapshot{
		SessionActive:     s.SessionActive,
		IdentityVerified:  s.IdentityVerified,
		DriverApproved:    s.DriverApproved,
		Roles:             slices.Clone(s.Roles),
		RestrictionScopes: slices.Clone(s.RestrictionScopes),
		ExpiresAt:         s.ExpiresAt,
	}
}

func hasAnyMatch(have, want []string) bool {
	for _, item := range want {
		if slices.Contains(have, item) {
			return true
		}
	}
	return false
}

func (m *Middleware) requireClaims(w http.ResponseWriter, r *http.Request) (*Claims, bool) {
	if m == nil || m.store == nil {
		httpx.WriteError(w, httpx.Internal(errors.New("auth: middleware store is nil")))
		return nil, false
	}
	claims, ok := ClaimsFromContext(r.Context())
	if !ok || claims.UserID == uuid.Nil {
		httpx.WriteError(w, httpx.Unauthorized("Autenticacion requerida."))
		return nil, false
	}
	return claims, true
}

func (m *Middleware) queryExists(ctx context.Context, query string, args ...any) (bool, error) {
	var exists bool
	err := m.store.QueryRow(ctx, query, args...).Scan(&exists)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	return exists, nil
}

func extractBearerToken(header string) (string, bool) {
	trimmed := strings.TrimSpace(header)
	if len(trimmed) <= 7 || !strings.EqualFold(trimmed[:7], "Bearer ") {
		return "", false
	}
	token := strings.TrimSpace(trimmed[7:])
	if token == "" {
		return "", false
	}
	return token, true
}

func normalizeNonEmpty(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		v := strings.TrimSpace(item)
		if v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

func normalizeScopesWithTotal(scopes []string) []string {
	out := normalizeNonEmpty(scopes)
	if !slices.Contains(out, "total") {
		out = append(out, "total")
	}
	return out
}
