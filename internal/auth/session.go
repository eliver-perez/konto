package auth

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/db"
)

// Session es una sesión recién creada: lo que hay que entregarle al navegador.
type Session struct {
	// Token es el valor de la cookie konto_session. Solo existe aquí: en la base queda su hash.
	Token string
	// Expires es el momento en que la sesión deja de valer aunque tenga actividad.
	Expires time.Time
	// Identity es el usuario de la sesión.
	Identity Identity
}

// SessionInfo es una sesión abierta como se le muestra al usuario en Mi cuenta.
type SessionInfo struct {
	ID         string    `json:"id"`
	Device     string    `json:"device"`
	IP         string    `json:"ip"`
	CreatedAt  time.Time `json:"created_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	// Current marca la sesión desde la que se está consultando.
	Current bool `json:"current"`
}

// createSession crea una sesión para el usuario y devuelve su token. pending indica que es
// la sesión intermedia que solo sirve para enviar el código de dos pasos.
func (service *Service) createSession(ctx context.Context, tx pgx.Tx, user *userRecord, pending bool, info RequestInfo, now time.Time) (Session, error) {
	token, hash := newToken()
	csrf := newCSRFToken()
	lifetime := SessionMaxLifetime
	if pending {
		lifetime = PendingSessionLifetime
	}
	expires := now.Add(lifetime)

	const insert = `
		INSERT INTO sessions (
			user_id,
			token_hash,
			csrf_token,
			pending_2fa,
			created_at,
			last_seen_at,
			expires_at,
			ip,
			user_agent
		)
		VALUES ($1, $2, $3, $4, $5, $5, $6, $7, $8)
		RETURNING id`
	var id string
	err := tx.QueryRow(ctx, insert,
		user.ID,
		hash,
		csrf,
		pending,
		now,
		expires,
		info.ipValue(),
		truncateUserAgent(info.UserAgent),
	).Scan(&id)
	if err != nil {
		return Session{}, fmt.Errorf("acceso: no se pudo crear la sesión: %w", err)
	}
	return Session{
		Token:    token,
		Expires:  expires,
		Identity: user.identity(id, csrf, pending),
	}, nil
}

// ResolveSession convierte el valor de la cookie de sesión en la identidad del usuario. Es lo
// primero que pasa en cada petición.
//
// Devuelve ErrNotAuthenticated si la sesión no existe, se cerró, venció (30 días de vida o 12
// horas sin actividad) o si el usuario ya no puede entrar (desactivado o con su cliente
// suspendido). De paso anota el último uso de la sesión, como mucho una vez por minuto.
func (service *Service) ResolveSession(ctx context.Context, token string, info RequestInfo) (Identity, error) {
	if !validTokenFormat(token) {
		return Identity{}, ErrNotAuthenticated
	}
	now := service.now()
	var identity Identity

	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		query := `
			SELECT
				s.id,
				s.csrf_token,
				s.pending_2fa,
				s.last_seen_at,` + userColumns + `
			FROM sessions s
			JOIN users u
				ON u.id = s.user_id
			LEFT JOIN clients c
				ON c.id = u.client_id
			WHERE s.token_hash = $1
			  AND s.revoked_at IS NULL
			  AND s.expires_at > $2`
		var (
			sessionID string
			csrf      string
			pending   bool
			lastSeen  time.Time
		)
		user, err := scanUser(prefixedRow{
			row:    tx.QueryRow(ctx, query, hashToken(token), now),
			prefix: []any{&sessionID, &csrf, &pending, &lastSeen},
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotAuthenticated
		}
		if err != nil {
			return fmt.Errorf("acceso: no se pudo leer la sesión: %w", err)
		}
		if !pending && now.Sub(lastSeen) > SessionIdleTimeout {
			return ErrNotAuthenticated
		}
		if !user.canAccess() {
			return ErrNotAuthenticated
		}

		if now.Sub(lastSeen) >= sessionTouchInterval {
			const touch = `
				UPDATE sessions
				SET
					last_seen_at = $2,
					ip = coalesce($3, ip)
				WHERE id = $1`
			if _, err := tx.Exec(ctx, touch, sessionID, now, info.ipValue()); err != nil {
				return fmt.Errorf("acceso: no se pudo anotar el uso de la sesión: %w", err)
			}
		}
		identity = user.identity(sessionID, csrf, pending)
		return nil
	})
	if err != nil {
		return Identity{}, err
	}
	return identity, nil
}

// prefixedRow adapta una fila para que scanUser pueda leer consultas que traen columnas
// propias antes de las del usuario: primero se leen las de prefix y luego las del usuario.
type prefixedRow struct {
	row    pgx.Row
	prefix []any
}

// Scan lee las columnas del prefijo seguidas de las que pide quien llama.
func (row prefixedRow) Scan(destinations ...any) error {
	return row.row.Scan(append(append([]any{}, row.prefix...), destinations...)...)
}

// Logout cierra la sesión actual.
func (service *Service) Logout(ctx context.Context, identity Identity, info RequestInfo) error {
	now := service.now()
	return service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		const revoke = `
			UPDATE sessions
			SET revoked_at = $2
			WHERE id = $1
			  AND revoked_at IS NULL`
		if _, err := tx.Exec(ctx, revoke, identity.SessionID, now); err != nil {
			return fmt.Errorf("acceso: no se pudo cerrar la sesión: %w", err)
		}
		// Abandonar el acceso a medias (sin haber dado el código) no es un cierre de sesión.
		if identity.PendingTwoFactor {
			return nil
		}
		return audit.Record(ctx, tx, audit.Entry{
			ClientID: identity.ClientID,
			UserID:   identity.UserID,
			Action:   audit.ActionLogout,
			Entity:   audit.EntityUser,
			EntityID: identity.UserID,
			IP:       info.IP,
		})
	})
}

// ListSessions devuelve las sesiones abiertas del usuario, de la más reciente a la más antigua.
func (service *Service) ListSessions(ctx context.Context, identity Identity) ([]SessionInfo, error) {
	now := service.now()
	sessions := []SessionInfo{}
	err := service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		const query = `
			SELECT
				id,
				created_at,
				last_seen_at,
				coalesce(host(ip), ''),
				user_agent
			FROM sessions
			WHERE user_id = $1
			  AND NOT pending_2fa
			  AND revoked_at IS NULL
			  AND expires_at > $2
			  AND last_seen_at > $3
			ORDER BY last_seen_at DESC, id`
		rows, err := tx.Query(ctx, query, identity.UserID, now, now.Add(-SessionIdleTimeout))
		if err != nil {
			return fmt.Errorf("acceso: no se pudieron consultar las sesiones: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			var (
				session   SessionInfo
				ip        string
				userAgent string
			)
			if err := rows.Scan(&session.ID, &session.CreatedAt, &session.LastSeenAt, &ip, &userAgent); err != nil {
				return fmt.Errorf("acceso: no se pudo leer una sesión: %w", err)
			}
			session.Device = DeviceLabel(userAgent)
			if address, err := netip.ParseAddr(ip); err == nil {
				session.IP = ApproximateIP(address)
			}
			session.Current = session.ID == identity.SessionID
			sessions = append(sessions, session)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

// RevokeSession cierra una de las sesiones del usuario. Devuelve ErrNotFound si la sesión no
// existe, no es suya o ya estaba cerrada.
func (service *Service) RevokeSession(ctx context.Context, identity Identity, sessionID string, info RequestInfo) error {
	if !db.IsUUID(sessionID) {
		return ErrNotFound
	}
	now := service.now()
	return service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		const revoke = `
			UPDATE sessions
			SET revoked_at = $3
			WHERE id = $1
			  AND user_id = $2
			  AND revoked_at IS NULL`
		tag, err := tx.Exec(ctx, revoke, sessionID, identity.UserID, now)
		if err != nil {
			return fmt.Errorf("acceso: no se pudo cerrar la sesión: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}
		return audit.Record(ctx, tx, audit.Entry{
			ClientID: identity.ClientID,
			UserID:   identity.UserID,
			Action:   audit.ActionSessionRevoked,
			Entity:   audit.EntityUser,
			EntityID: identity.UserID,
			IP:       info.IP,
		})
	})
}

// RevokeOtherSessions cierra todas las sesiones del usuario menos la actual. Devuelve cuántas cerró.
func (service *Service) RevokeOtherSessions(ctx context.Context, identity Identity, info RequestInfo) (int, error) {
	now := service.now()
	closed := 0
	err := service.inAccount(ctx, identity, func(tx pgx.Tx) error {
		count, err := revokeSessions(ctx, tx, identity.UserID, identity.SessionID, now)
		if err != nil {
			return err
		}
		closed = count
		return audit.Record(ctx, tx, audit.Entry{
			ClientID: identity.ClientID,
			UserID:   identity.UserID,
			Action:   audit.ActionOtherSessionsRevoked,
			Entity:   audit.EntityUser,
			EntityID: identity.UserID,
			After:    map[string]any{"closed": count},
			IP:       info.IP,
		})
	})
	if err != nil {
		return 0, err
	}
	return closed, nil
}

// revokeSessions cierra las sesiones abiertas de un usuario, salvo la indicada en except
// (vacío las cierra todas). Devuelve cuántas cerró.
func revokeSessions(ctx context.Context, tx pgx.Tx, userID string, except string, now time.Time) (int, error) {
	const revoke = `
		UPDATE sessions
		SET revoked_at = $2
		WHERE user_id = $1
		  AND revoked_at IS NULL
		  AND ($3::uuid IS NULL OR id <> $3::uuid)`
	tag, err := tx.Exec(ctx, revoke, userID, now, nullable(except))
	if err != nil {
		return 0, fmt.Errorf("acceso: no se pudieron cerrar las sesiones: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// RevokeAllSessionsTx cierra todas las sesiones de un usuario dentro de una transacción
// ajena. Lo usa el panel del superadministrador («cerrar sesiones», desactivar, suspender).
func RevokeAllSessionsTx(ctx context.Context, tx pgx.Tx, userID string, now time.Time) (int, error) {
	return revokeSessions(ctx, tx, userID, "", now)
}

// RevokeClientSessionsTx cierra las sesiones de todos los usuarios de un cliente, dentro de
// una transacción ajena. Lo usa el panel al suspender un cliente. No toca las sesiones de
// los superadministradores que pertenezcan a ese cliente: ellos siguen entrando, porque son
// quienes pueden reactivarlo. Devuelve cuántas cerró.
func RevokeClientSessionsTx(ctx context.Context, tx pgx.Tx, clientID string, now time.Time) (int, error) {
	const revoke = `
		UPDATE sessions s
		SET revoked_at = $2
		FROM users u
		WHERE u.id = s.user_id
		  AND u.client_id = $1
		  AND NOT u.is_superadmin
		  AND s.revoked_at IS NULL`
	tag, err := tx.Exec(ctx, revoke, clientID, now)
	if err != nil {
		return 0, fmt.Errorf("acceso: no se pudieron cerrar las sesiones del cliente: %w", err)
	}
	return int(tag.RowsAffected()), nil
}
