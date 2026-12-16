package platform

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// User es un usuario como lo ve el superadministrador en el panel. No trae nada secreto:
// ni contraseña, ni secretos de la verificación en dos pasos, ni tokens.
type User struct {
	ID               string `json:"id"`
	ClientID         string `json:"client_id"`
	ClientName       string `json:"client_name"`
	Email            string `json:"email"`
	Name             string `json:"name"`
	Status           string `json:"status"`
	IsSuperadmin     bool   `json:"is_superadmin"`
	IsClientOwner    bool   `json:"is_client_owner"`
	TwoFactorEnabled bool   `json:"two_factor_enabled"`
	// RevokedByOwner dice, de un usuario desactivado, si fue el titular de su cliente quien le
	// revocó el acceso (y por eso puede restaurárselo). Falso si lo desactivó el panel.
	RevokedByOwner bool `json:"revoked_by_owner"`
	// Locked dice si la cuenta está bloqueada ahora por intentos fallidos, y hasta cuándo.
	Locked      bool       `json:"locked"`
	LockedUntil *time.Time `json:"locked_until"`
	LastLoginAt *time.Time `json:"last_login_at"`
	CreatedAt   time.Time  `json:"created_at"`
	// ActiveSessions es el número de sesiones abiertas.
	ActiveSessions int `json:"active_sessions"`
	// InvitationExpiresAt es el vencimiento del enlace de invitación que tiene sin usar. Nil
	// si no tiene ninguno (ya la aceptó, o hay que reenviársela).
	InvitationExpiresAt *time.Time `json:"invitation_expires_at"`
}

// UserFilter son los filtros de la lista de usuarios.
type UserFilter struct {
	// Search busca en el nombre y el correo del usuario y en el nombre de su cliente.
	Search string
	// ClientID deja solo a los usuarios de ese cliente. Vacío no filtra.
	ClientID string
	// Status filtra por estado (invited, active o disabled). Vacío no filtra.
	Status string
	// Cursor es el NextCursor de la página anterior.
	Cursor string
	// Limit es el tamaño de página. Cero usa el tamaño por omisión.
	Limit int
}

// UserPage es una página de usuarios, ordenados por correo.
type UserPage struct {
	Items      []User `json:"items"`
	NextCursor string `json:"next_cursor"`
}

// userColumns es la lista de columnas de las consultas de usuario. Va con userFrom y usa
// siempre los dos primeros parámetros: $1 la hora actual y $2 el límite de inactividad de
// las sesiones.
const userColumns = `
	u.id,
	coalesce(u.client_id::text, ''),
	coalesce(c.name, ''),
	u.email,
	u.name,
	u.status,
	u.is_superadmin,
	u.is_client_owner,
	u.totp_enabled,
	u.revoked_by_owner,
	u.locked_until,
	u.last_login_at,
	u.created_at,
	(
		SELECT count(*)
		FROM sessions s
		WHERE s.user_id = u.id
		  AND NOT s.pending_2fa
		  AND s.revoked_at IS NULL
		  AND s.expires_at > $1
		  AND s.last_seen_at > $2
	),
	(
		SELECT max(t.expires_at)
		FROM auth_tokens t
		WHERE t.user_id = u.id
		  AND t.kind = 'invitation'
		  AND t.used_at IS NULL
		  AND t.expires_at > $1
	)`

// userFrom es el origen de las consultas de usuario: el usuario con su cliente, si tiene.
const userFrom = `
	FROM users u
	LEFT JOIN clients c
		ON c.id = u.client_id`

// scanUser lee una fila con las columnas de userColumns. now sirve para decidir si el
// bloqueo sigue vigente.
func scanUser(row pgx.Row, now time.Time) (User, error) {
	var user User
	err := row.Scan(
		&user.ID,
		&user.ClientID,
		&user.ClientName,
		&user.Email,
		&user.Name,
		&user.Status,
		&user.IsSuperadmin,
		&user.IsClientOwner,
		&user.TwoFactorEnabled,
		&user.RevokedByOwner,
		&user.LockedUntil,
		&user.LastLoginAt,
		&user.CreatedAt,
		&user.ActiveSessions,
		&user.InvitationExpiresAt,
	)
	if err != nil {
		return User{}, err
	}
	if user.LockedUntil != nil && user.LockedUntil.After(now) {
		user.Locked = true
	} else {
		// Un bloqueo que ya pasó no se muestra.
		user.LockedUntil = nil
	}
	return user, nil
}

// ListUsers devuelve una página de usuarios de toda la plataforma, ordenados por correo.
func (service *Service) ListUsers(ctx context.Context, filter UserFilter) (UserPage, error) {
	after, err := decodeCursor(filter.Cursor)
	if err != nil {
		return UserPage{}, err
	}
	if filter.ClientID != "" && !db.IsUUID(filter.ClientID) {
		return UserPage{Items: []User{}}, nil
	}
	limit := pageSize(filter.Limit)
	now := service.now()
	page := UserPage{Items: []User{}}

	err = service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		page.Items, page.NextCursor = page.Items[:0], ""
		// El correo es único y ya está en minúsculas: sirve de llave de orden y de cursor.
		query := "SELECT" + userColumns + userFrom + `
			WHERE (
					$3 = ''
					OR u.name ILIKE $3
					OR u.email ILIKE $3
					OR c.name ILIKE $3
			  )
			  AND ($4 = '' OR u.client_id = nullif($4, '')::uuid)
			  AND ($5 = '' OR u.status = $5)
			  AND ($6 = '' OR u.email > $6)
			ORDER BY u.email
			LIMIT $7`
		rows, err := tx.Query(ctx, query,
			now,
			now.Add(-auth.SessionIdleTimeout),
			likePattern(filter.Search),
			filter.ClientID,
			filter.Status,
			after,
			limit+1,
		)
		if err != nil {
			return fmt.Errorf("plataforma: no se pudieron consultar los usuarios: %w", err)
		}
		defer rows.Close()
		for rows.Next() {
			user, err := scanUser(rows, now)
			if err != nil {
				return fmt.Errorf("plataforma: no se pudo leer un usuario: %w", err)
			}
			page.Items = append(page.Items, user)
		}
		if err := rows.Err(); err != nil {
			return fmt.Errorf("plataforma: no se pudo leer la lista de usuarios: %w", err)
		}
		// Se pidió una fila de más para saber si hay página siguiente.
		if len(page.Items) > limit {
			page.Items = page.Items[:limit]
			page.NextCursor = encodeCursor(page.Items[limit-1].Email)
		}
		return nil
	})
	if err != nil {
		return UserPage{}, err
	}
	return page, nil
}

// clientUsers devuelve los usuarios de un cliente: primero el titular y luego por nombre.
func clientUsers(ctx context.Context, tx pgx.Tx, clientID string, now time.Time) ([]User, error) {
	query := "SELECT" + userColumns + userFrom + `
		WHERE u.client_id = $3
		ORDER BY u.is_client_owner DESC, lower(u.name), u.email`
	rows, err := tx.Query(ctx, query, now, now.Add(-auth.SessionIdleTimeout), clientID)
	if err != nil {
		return nil, fmt.Errorf("plataforma: no se pudieron consultar los usuarios del cliente: %w", err)
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		user, err := scanUser(rows, now)
		if err != nil {
			return nil, fmt.Errorf("plataforma: no se pudo leer un usuario: %w", err)
		}
		users = append(users, user)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("plataforma: no se pudo leer la lista de usuarios: %w", err)
	}
	return users, nil
}

// findUser lee un usuario por su identificador. lock bloquea su fila hasta el final de la
// transacción.
func findUser(ctx context.Context, tx pgx.Tx, id string, now time.Time, lock bool) (User, error) {
	if !db.IsUUID(id) {
		return User{}, ErrNotFound
	}
	query := "SELECT" + userColumns + userFrom + `
		WHERE u.id = $3`
	if lock {
		query += `
		FOR UPDATE OF u`
	}
	user, err := scanUser(tx.QueryRow(ctx, query, now, now.Add(-auth.SessionIdleTimeout), id), now)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("plataforma: no se pudo leer el usuario: %w", err)
	}
	return user, nil
}

// recipient arma el destinatario de los correos para un usuario. La zona horaria de su
// cliente se lee aparte porque no es parte de lo que el panel muestra.
func recipient(ctx context.Context, tx pgx.Tx, user User) (notify.Recipient, error) {
	target := notify.Recipient{Email: user.Email, Name: user.Name}
	if user.ClientID == "" {
		return target, nil
	}
	const query = `
		SELECT timezone
		FROM clients
		WHERE id = $1`
	if err := tx.QueryRow(ctx, query, user.ClientID).Scan(&target.Timezone); err != nil {
		return notify.Recipient{}, fmt.Errorf("plataforma: no se pudo leer la zona horaria del cliente: %w", err)
	}
	return target, nil
}

// changeUser es el molde de las operaciones del panel sobre un usuario: abre la
// transacción, bloquea la fila del usuario, corre la operación y devuelve al usuario como
// quedó. work recibe al usuario como estaba y la hora de la operación.
func (service *Service) changeUser(ctx context.Context, id string, work func(tx pgx.Tx, user User, now time.Time) error) (User, error) {
	return service.changeUserLocking(ctx, id, false, work)
}

// changeUserHoldingClient es changeUser para las operaciones que cuentan a los usuarios del
// cliente (reactivar): antes de bloquear la fila del usuario bloquea la de su cliente. Es el
// mismo orden que usan las funciones del titular (konto_owner_*), así que una reactivación y
// una invitación simultáneas se ordenan en lugar de bloquearse entre sí, y las dos cuentan
// bien contra el límite.
func (service *Service) changeUserHoldingClient(ctx context.Context, id string, work func(tx pgx.Tx, user User, now time.Time) error) (User, error) {
	return service.changeUserLocking(ctx, id, true, work)
}

// changeUserLocking es el cuerpo de changeUser y de changeUserHoldingClient. holdClient dice
// si antes de bloquear al usuario se bloquea la fila de su cliente.
func (service *Service) changeUserLocking(ctx context.Context, id string, holdClient bool, work func(tx pgx.Tx, user User, now time.Time) error) (User, error) {
	now := service.now()
	var updated User
	err := service.database.InPlatform(ctx, func(tx pgx.Tx) error {
		if holdClient && db.IsUUID(id) {
			// Un usuario sin cliente (un superadministrador) no bloquea nada.
			const lock = `
				SELECT c.id
				FROM clients c
				JOIN users u
					ON u.client_id = c.id
				WHERE u.id = $1
				FOR UPDATE OF c`
			if _, err := tx.Exec(ctx, lock, id); err != nil {
				return fmt.Errorf("plataforma: no se pudo bloquear el cliente del usuario: %w", err)
			}
		}
		user, err := findUser(ctx, tx, id, now, true)
		if err != nil {
			return err
		}
		if err := work(tx, user, now); err != nil {
			return err
		}
		updated, err = findUser(ctx, tx, id, now, false)
		return err
	})
	if err != nil {
		return User{}, err
	}
	return updated, nil
}

// recordUserAction escribe en la bitácora una acción del superadministrador sobre un usuario.
func recordUserAction(ctx context.Context, tx pgx.Tx, actor Actor, user User, action string, before any, after any) error {
	return audit.Record(ctx, tx, audit.Entry{
		ClientID: user.ClientID,
		UserID:   actor.UserID,
		Action:   action,
		Entity:   audit.EntityUser,
		EntityID: user.ID,
		Before:   before,
		After:    after,
		IP:       actor.IP,
	})
}

// DisableUser desactiva a un usuario: deja de poder entrar, se cierran sus sesiones, se
// olvidan sus dispositivos recordados y se anulan sus enlaces pendientes. Sus datos no se
// tocan. Un superadministrador no puede desactivarse a sí mismo.
//
// Es una decisión de la plataforma: el titular de su cliente no puede restaurarle el acceso.
// Por eso también aplica a quien su titular ya se lo había revocado: sigue sin poder entrar,
// pero desde ese momento solo lo reactiva el panel.
func (service *Service) DisableUser(ctx context.Context, actor Actor, id string) (User, error) {
	return service.changeUser(ctx, id, func(tx pgx.Tx, user User, now time.Time) error {
		if user.ID == actor.UserID {
			return ErrSelf
		}
		if user.Status == auth.StatusDisabled && !user.RevokedByOwner {
			return &ConflictError{Message: "El usuario ya está desactivado."}
		}
		const disable = `
			UPDATE users
			SET
				status = 'disabled',
				revoked_by_owner = false
			WHERE id = $1`
		if _, err := tx.Exec(ctx, disable, user.ID); err != nil {
			return fmt.Errorf("plataforma: no se pudo desactivar al usuario: %w", err)
		}
		closed, err := auth.RevokeAllSessionsTx(ctx, tx, user.ID, now)
		if err != nil {
			return err
		}
		if err := auth.ForgetTrustedDevicesTx(ctx, tx, user.ID); err != nil {
			return err
		}
		if err := auth.RevokeLinksTx(ctx, tx, user.ID); err != nil {
			return err
		}
		before := map[string]any{"status": user.Status}
		after := map[string]any{"status": auth.StatusDisabled, "sessions_closed": closed}
		markOwnerRevocationUndone(user, before, after)
		return recordUserAction(ctx, tx, actor, user, audit.ActionUserDisabled, before, after)
	})
}

// markOwnerRevocationUndone anota en un registro de bitácora que la operación del panel pasó
// por encima de una revocación del titular: el estado puede no cambiar (desactivar a quien ya
// estaba revocado) y aun así cambia quién puede devolverle el acceso.
func markOwnerRevocationUndone(user User, before map[string]any, after map[string]any) {
	if user.RevokedByOwner {
		before["revoked_by_owner"] = true
		after["revoked_by_owner"] = false
	}
}

// EnableUser reactiva a un usuario desactivado, lo haya desactivado el panel o le haya
// revocado el acceso el titular de su cliente. Vuelve a «activo» si ya tenía contraseña; si
// nunca aceptó su invitación vuelve a «invitado» y hay que reenviársela.
//
// Un usuario adicional vuelve a contar para el límite de su cliente: si ya no cabe se
// rechaza, igual que cuando lo restaura su titular. Así el límite vale por cualquier camino.
func (service *Service) EnableUser(ctx context.Context, actor Actor, id string) (User, error) {
	return service.changeUserHoldingClient(ctx, id, func(tx pgx.Tx, user User, now time.Time) error {
		if user.Status != auth.StatusDisabled {
			return &ConflictError{Message: "El usuario no está desactivado."}
		}
		if err := checkRoomForUser(ctx, tx, user); err != nil {
			return err
		}
		const enable = `
			UPDATE users
			SET
				status = CASE WHEN password_hash IS NULL THEN 'invited' ELSE 'active' END,
				revoked_by_owner = false
			WHERE id = $1
			RETURNING status`
		var status string
		if err := tx.QueryRow(ctx, enable, user.ID).Scan(&status); err != nil {
			return fmt.Errorf("plataforma: no se pudo reactivar al usuario: %w", err)
		}
		before := map[string]any{"status": user.Status}
		after := map[string]any{"status": status}
		markOwnerRevocationUndone(user, before, after)
		return recordUserAction(ctx, tx, actor, user, audit.ActionUserEnabled, before, after)
	})
}

// checkRoomForUser comprueba que un usuario que va a volver a contar para el límite de
// usuarios adicionales de su cliente todavía cabe. El titular no cuenta, y quien no pertenece
// a ningún cliente tampoco. Quien llama ya tiene bloqueada la fila del cliente.
func checkRoomForUser(ctx context.Context, tx pgx.Tx, user User) error {
	if user.ClientID == "" || user.IsClientOwner {
		return nil
	}
	const room = `
		SELECT
			c.max_extra_users,
			(
				SELECT count(*)
				FROM users u
				WHERE u.client_id = c.id
				  AND NOT u.is_client_owner
				  AND u.status <> 'disabled'
			)
		FROM clients c
		WHERE c.id = $1`
	var allowed, extra int
	if err := tx.QueryRow(ctx, room, user.ClientID).Scan(&allowed, &extra); err != nil {
		return fmt.Errorf("plataforma: no se pudo revisar el límite de usuarios del cliente: %w", err)
	}
	if extra >= allowed {
		return &ConflictError{Message: fmt.Sprintf("El cliente ya tiene completos sus usuarios adicionales (%d de %d). Aumenta su límite o pide a su titular que revoque el acceso de otro usuario.", extra, allowed)}
	}
	return nil
}

// RevokeUserSessions cierra todas las sesiones de un usuario, olvida sus dispositivos
// recordados y anula los enlaces de restablecimiento que tuviera pendientes: su siguiente
// inicio de sesión pide contraseña y, si la tiene, el código de dos pasos. Sirve cuando se
// sospecha que alguien más usa su cuenta.
func (service *Service) RevokeUserSessions(ctx context.Context, actor Actor, id string) (User, error) {
	return service.changeUser(ctx, id, func(tx pgx.Tx, user User, now time.Time) error {
		closed, err := auth.RevokeAllSessionsTx(ctx, tx, user.ID, now)
		if err != nil {
			return err
		}
		if err := auth.ForgetTrustedDevicesTx(ctx, tx, user.ID); err != nil {
			return err
		}
		if err := auth.RevokeResetLinksTx(ctx, tx, user.ID); err != nil {
			return err
		}
		return recordUserAction(ctx, tx, actor, user, audit.ActionUserSessionsRevoked,
			nil,
			map[string]any{"sessions_closed": closed},
		)
	})
}

// ResetUserTwoFactor quita la verificación en dos pasos de un usuario que perdió su teléfono
// y sus códigos de recuperación. Cierra sus sesiones, queda en la bitácora y se le avisa por
// correo (sección 5.4). Un superadministrador no puede hacerlo sobre su propia cuenta: para
// eso está «konto admin reset-2fa», que exige acceso al servidor.
func (service *Service) ResetUserTwoFactor(ctx context.Context, actor Actor, id string) (User, error) {
	return service.changeUser(ctx, id, func(tx pgx.Tx, user User, now time.Time) error {
		if user.ID == actor.UserID {
			return ErrSelf
		}
		if !user.TwoFactorEnabled {
			return &ConflictError{Message: "El usuario no tiene activa la verificación en dos pasos."}
		}
		if err := auth.ResetTwoFactorTx(ctx, tx, user.ID, now); err != nil {
			return err
		}
		if err := recordUserAction(ctx, tx, actor, user, audit.ActionUserTwoFactorReset, nil, nil); err != nil {
			return err
		}
		target, err := recipient(ctx, tx, user)
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.TwoFactorReset(target, now))
	})
}

// invitationReplaced es el motivo con el que se anulan los correos de invitación que llevaban
// un enlace que dejó de valer.
const invitationReplaced = "Anulado: se generó otro enlace de invitación."

// ResendInvitation genera un enlace de invitación nuevo para un usuario que todavía no la
// acepta y se lo manda por correo. El enlace anterior deja de valer, y las invitaciones que lo
// llevaban y seguían en la cola se anulan.
//
// Sin servidor de correo (WithoutMailServer) no se encola nada: devuelve el enlace nuevo para
// que el superadministrador lo copie y se lo haga llegar. Es la única vez que se puede ver,
// porque la base solo guarda su huella; en la bitácora queda que se mostró (D-049). Con
// servidor de correo, el enlace devuelto va vacío.
func (service *Service) ResendInvitation(ctx context.Context, actor Actor, id string) (User, string, error) {
	var shown string
	user, err := service.changeUser(ctx, id, func(tx pgx.Tx, user User, now time.Time) error {
		switch user.Status {
		case auth.StatusActive:
			return &ConflictError{Message: "El usuario ya aceptó su invitación."}
		case auth.StatusDisabled:
			return &ConflictError{Message: "El usuario está desactivado: reactívalo antes de reenviar la invitación."}
		}
		link, expires, err := service.access.IssueInvitationTx(ctx, tx, user.ID)
		if err != nil {
			return err
		}
		if _, err := notify.CancelPending(ctx, tx, user.Email, notify.KindInvitation, invitationReplaced); err != nil {
			return err
		}
		action := audit.ActionUserInvitationResent
		if service.manualInvitations {
			action = audit.ActionUserInvitationLinkShown
		}
		err = recordUserAction(ctx, tx, actor, user, action,
			nil,
			map[string]any{"expires_at": expires},
		)
		if err != nil {
			return err
		}
		if service.manualInvitations {
			shown = link
			return nil
		}
		target, err := recipient(ctx, tx, user)
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.Invitation(target, link, auth.InvitationLifetime, user.ClientName))
	})
	if err != nil {
		return User{}, "", err
	}
	return user, shown, nil
}

// UnlockUser quita el bloqueo por intentos fallidos de un usuario antes de que pasen los 15
// minutos. Queda en la bitácora y se le avisa por correo (sección 5.3).
func (service *Service) UnlockUser(ctx context.Context, actor Actor, id string) (User, error) {
	return service.changeUser(ctx, id, func(tx pgx.Tx, user User, now time.Time) error {
		if !user.Locked {
			return &ConflictError{Message: "El usuario no está bloqueado."}
		}
		if err := auth.UnlockTx(ctx, tx, user.ID); err != nil {
			return err
		}
		err := recordUserAction(ctx, tx, actor, user, audit.ActionUserUnlocked,
			map[string]any{"locked_until": user.LockedUntil},
			nil,
		)
		if err != nil {
			return err
		}
		// A una cuenta que no puede entrar (desactivada o sin aceptar la invitación) no se le escribe.
		if user.Status != auth.StatusActive {
			return nil
		}
		target, err := recipient(ctx, tx, user)
		if err != nil {
			return err
		}
		return service.mail.Enqueue(ctx, tx, notify.AccountUnlocked(target))
	})
}
