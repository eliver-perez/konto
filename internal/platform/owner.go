package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/eliver-perez/konto/internal/audit"
	"github.com/eliver-perez/konto/internal/auth"
	"github.com/eliver-perez/konto/internal/db"
	"github.com/eliver-perez/konto/internal/notify"
)

// Códigos de error (SQLSTATE) de las funciones konto_owner_* de la base (migraciones 0002 y
// 0005).
const (
	stateNotOwner              = "42501"
	stateUserLimit             = "KT001"
	stateNoSuchUser            = "KT002"
	stateWrongStatus           = "KT003"
	stateDisabledByPlatform    = "KT004"
	stateOwnerWithoutTwoFactor = "KT005"
	stateDailyInvitations      = "KT006"
)

// DailyInvitationLimit es cuántas invitaciones puede enviar el titular de un cliente en un
// día de su zona horaria, contando reenvíos (D-036). La base lo hace cumplir con el mismo
// número (konto_owner_issue_invitation, migración 0005); aquí solo se usa para el mensaje.
const DailyInvitationLimit = 10

// OwnClient es un cliente como lo ve su titular en la configuración del cliente.
type OwnClient struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	// RequireTwoFactor dice si el cliente exige la verificación en dos pasos a sus usuarios.
	RequireTwoFactor bool `json:"require_2fa"`
	// MaxExtraUsers es el límite de usuarios adicionales (sin contar al titular) y ExtraUsers
	// cuántos de sus usuarios cuentan para él: los que no tienen el acceso revocado.
	MaxExtraUsers int `json:"max_extra_users"`
	ExtraUsers    int `json:"extra_users"`
	// Users son los usuarios del cliente: primero el titular y después los demás por nombre.
	Users []ClientUser `json:"users"`
}

// ClientUser es un usuario de un cliente como lo ve su titular. No trae nada del acceso de
// ese usuario más que si tiene activos los dos pasos.
type ClientUser struct {
	ID               string    `json:"id"`
	Name             string    `json:"name"`
	Email            string    `json:"email"`
	Status           string    `json:"status"`
	IsClientOwner    bool      `json:"is_client_owner"`
	TwoFactorEnabled bool      `json:"two_factor_enabled"`
	CreatedAt        time.Time `json:"created_at"`
	// RevokedByOwner dice, de un usuario desactivado, si fue el titular quien le revocó el
	// acceso. Solo a esos se lo puede restaurar: a quien desactivó el superadministrador en el
	// panel solo lo reactiva él.
	RevokedByOwner bool `json:"revoked_by_owner"`
	// InvitationExpiresAt es el vencimiento de la invitación que tiene sin usar y todavía
	// vigente. Nil si no tiene ninguna (ya la aceptó, o hay que reenviársela).
	InvitationExpiresAt *time.Time `json:"invitation_expires_at"`
}

// ClientUserInput son los datos para invitar a un usuario al cliente.
type ClientUserInput struct {
	Name  string
	Email string
}

// inOwnClient corre work en una transacción con el alcance del titular, después de comprobar
// que quien llama lo es. La base lo vuelve a comprobar en cada función konto_owner_*: si
// aquí se colara alguien que no es el titular, la base lo rechazaría igual.
//
// Niega el paso a quien está obligado a activar la verificación en dos pasos y no lo ha
// hecho, su titular incluido. La guardia de las rutas ya lo revisa antes (httpapi); aquí se
// repite para que el servicio no dependa de quién lo llame.
func (service *Service) inOwnClient(ctx context.Context, caller Caller, work func(tx pgx.Tx) error) error {
	if caller.Identity.PendingTwoFactor {
		return auth.ErrNotAuthenticated
	}
	if caller.Identity.MustEnableTwoFactor() {
		return ErrTwoFactorSetupRequired
	}
	if caller.Identity.ClientID == "" || !caller.Identity.IsClientOwner {
		return ErrNotClientOwner
	}
	return service.database.InUser(ctx, caller.Identity.ClientID, caller.Identity.UserID, work)
}

// readOwnClient lee el cliente del alcance con sus usuarios.
func readOwnClient(ctx context.Context, tx pgx.Tx, now time.Time) (OwnClient, error) {
	const query = `
		SELECT
			id,
			name,
			timezone,
			require_2fa,
			max_extra_users
		FROM clients
		WHERE id = konto_client_id()`
	var client OwnClient
	err := tx.QueryRow(ctx, query).Scan(
		&client.ID,
		&client.Name,
		&client.Timezone,
		&client.RequireTwoFactor,
		&client.MaxExtraUsers,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return OwnClient{}, ErrNotClientOwner
	}
	if err != nil {
		return OwnClient{}, fmt.Errorf("plataforma: no se pudo leer el cliente: %w", err)
	}

	const users = `
		SELECT` + clientUserColumns + `
		FROM client_users
		ORDER BY
			is_client_owner DESC,
			lower(name),
			email`
	rows, err := tx.Query(ctx, users)
	if err != nil {
		return OwnClient{}, fmt.Errorf("plataforma: no se pudieron leer los usuarios del cliente: %w", err)
	}
	defer rows.Close()
	client.Users = []ClientUser{}
	for rows.Next() {
		user, err := scanClientUser(rows, now)
		if err != nil {
			return OwnClient{}, fmt.Errorf("plataforma: no se pudo leer un usuario del cliente: %w", err)
		}
		if !user.IsClientOwner && user.Status != auth.StatusDisabled {
			client.ExtraUsers++
		}
		client.Users = append(client.Users, user)
	}
	if err := rows.Err(); err != nil {
		return OwnClient{}, fmt.Errorf("plataforma: no se pudieron leer los usuarios del cliente: %w", err)
	}
	return client, nil
}

// clientUserColumns es la lista de columnas con las que se lee a un usuario de la vista
// client_users, que solo le devuelve filas al titular del cliente.
const clientUserColumns = `
			id,
			name,
			email,
			status,
			is_client_owner,
			two_factor_enabled,
			created_at,
			revoked_by_owner,
			invitation_expires_at`

// scanClientUser lee una fila con las columnas de clientUserColumns. Una invitación que ya
// venció se da por inexistente: hay que reenviarla.
func scanClientUser(row pgx.Row, now time.Time) (ClientUser, error) {
	var user ClientUser
	err := row.Scan(
		&user.ID,
		&user.Name,
		&user.Email,
		&user.Status,
		&user.IsClientOwner,
		&user.TwoFactorEnabled,
		&user.CreatedAt,
		&user.RevokedByOwner,
		&user.InvitationExpiresAt,
	)
	if err != nil {
		return ClientUser{}, err
	}
	if user.InvitationExpiresAt != nil && !user.InvitationExpiresAt.After(now) {
		user.InvitationExpiresAt = nil
	}
	return user, nil
}

// findClientUser lee a un usuario del cliente del alcance. Devuelve ErrNotFound si no existe
// en ese cliente (o si quien pregunta no es su titular: la vista no le devuelve nada).
func findClientUser(ctx context.Context, tx pgx.Tx, id string, now time.Time) (ClientUser, error) {
	if !db.IsUUID(id) {
		return ClientUser{}, ErrNotFound
	}
	const query = `
		SELECT` + clientUserColumns + `
		FROM client_users
		WHERE id = $1`
	user, err := scanClientUser(tx.QueryRow(ctx, query, id), now)
	if errors.Is(err, pgx.ErrNoRows) {
		return ClientUser{}, ErrNotFound
	}
	if err != nil {
		return ClientUser{}, fmt.Errorf("plataforma: no se pudo leer el usuario: %w", err)
	}
	return user, nil
}

// userLimitError es el mensaje de un cliente que ya no admite más usuarios adicionales.
func userLimitError(limit int) error {
	switch limit {
	case 0:
		return &ConflictError{Message: "Tu cliente no admite usuarios adicionales. Pide al administrador de Konto que aumente el límite."}
	case 1:
		return &ConflictError{Message: "Tu cliente ya tiene a su único usuario adicional. Para invitar a alguien más, revoca el acceso de ese usuario o pide al administrador de Konto que aumente el límite."}
	default:
		return &ConflictError{Message: fmt.Sprintf("Tu cliente ya tiene sus %d usuarios adicionales. Para invitar a alguien más, revoca el acceso de otro usuario o pide al administrador de Konto que aumente el límite.", limit)}
	}
}

// ownerWithoutTwoFactorError es lo que se le dice al titular que quiere exigir la verificación
// en dos pasos sin tenerla él mismo activa.
func ownerWithoutTwoFactorError() error {
	return &ConflictError{Message: "Para exigir la verificación en dos pasos a tu equipo, primero actívala en tu cuenta (Mi cuenta)."}
}

// dailyInvitationsError es lo que se le dice al titular que ya envió hoy todas las
// invitaciones del día: cuántas son y a qué hora puede volver a enviar (la medianoche
// siguiente en la zona horaria del cliente).
func dailyInvitationsError(now time.Time, timezone string) error {
	location, err := time.LoadLocation(timezone)
	if err != nil {
		location = time.UTC
	}
	local := now.In(location)
	until := time.Date(local.Year(), local.Month(), local.Day()+1, 0, 0, 0, 0, location)
	return &LimitError{
		Message: fmt.Sprintf("Tu cliente ya envió hoy las %d invitaciones que se permiten al día (los reenvíos cuentan). Podrás enviar más a partir del %s.",
			DailyInvitationLimit, notify.FormatLocalTime(until, timezone)),
		Until: until,
	}
}

// disabledByPlatformError es lo que se le dice al titular cuando quiere restaurar, revocar o
// invitar de nuevo a un usuario que desactivó el superadministrador en el panel: sobre ese
// usuario decide la plataforma, y el titular no puede deshacerlo.
func disabledByPlatformError() error {
	return &ConflictError{Message: "A este usuario lo desactivó el administrador de Konto: solo él puede reactivarlo."}
}

// ownerFunctionError convierte el error de una función konto_owner_* en el que se le muestra
// al titular. limit es el límite de usuarios del cliente y wrongStatus el mensaje para cuando
// el estado del usuario no admite la operación. Un error que no es de esas funciones se
// devuelve tal cual.
func ownerFunctionError(err error, limit int, wrongStatus string) error {
	switch db.ErrorCode(err) {
	case stateNotOwner:
		return ErrNotClientOwner
	case stateUserLimit:
		return userLimitError(limit)
	case stateNoSuchUser:
		return ErrNotFound
	case stateWrongStatus:
		return &ConflictError{Message: wrongStatus}
	case stateDisabledByPlatform:
		return disabledByPlatformError()
	default:
		return err
	}
}

// recordOwnerAction escribe en la bitácora una acción del titular sobre su cliente o sobre
// uno de sus usuarios. No lleva espacio: son registros de la bitácora de plataforma.
func recordOwnerAction(ctx context.Context, tx pgx.Tx, caller Caller, action string, entity string, entityID string, before any, after any) error {
	return audit.Record(ctx, tx, audit.Entry{
		ClientID: caller.Identity.ClientID,
		UserID:   caller.Identity.UserID,
		Action:   action,
		Entity:   entity,
		EntityID: entityID,
		Before:   before,
		After:    after,
		IP:       caller.IP,
	})
}

// sendInvitation genera un enlace de invitación para un usuario del cliente que todavía no
// tiene credenciales, lo deja en la base por medio de la función del titular y encola el
// correo. El enlace anterior deja de valer. Devuelve el vencimiento del enlace nuevo.
//
// Cada envío cuenta para el tope de invitaciones del día del cliente; la base lo rechaza al
// rebasarlo, y entonces no se crea el enlace ni se encola el correo.
func (service *Service) sendInvitation(ctx context.Context, tx pgx.Tx, client OwnClient, user ClientUser) (time.Time, error) {
	link, tokenHash, issued, expires := service.access.NewInvitationLink()
	const issue = `SELECT konto_owner_issue_invitation($1, $2, $3, $4)`
	if _, err := tx.Exec(ctx, issue, user.ID, tokenHash, expires, issued); err != nil {
		if db.ErrorCode(err) == stateDailyInvitations {
			return time.Time{}, dailyInvitationsError(issued, client.Timezone)
		}
		if code := db.ErrorCode(err); code == stateNotOwner || code == stateNoSuchUser || code == stateWrongStatus {
			return time.Time{}, ownerFunctionError(err, client.MaxExtraUsers, "El usuario ya no tiene una invitación pendiente.")
		}
		return time.Time{}, fmt.Errorf("plataforma: no se pudo crear el enlace de invitación: %w", err)
	}
	target := notify.Recipient{Email: user.Email, Name: user.Name, Timezone: client.Timezone}
	message := notify.Invitation(target, link, auth.InvitationLifetime, client.Name)
	if err := service.mail.Enqueue(ctx, tx, message); err != nil {
		return time.Time{}, err
	}
	return expires, nil
}

// OwnClient devuelve el cliente de quien llama, con sus usuarios, para la configuración del
// cliente. Solo para su titular.
func (service *Service) OwnClient(ctx context.Context, caller Caller) (OwnClient, error) {
	now := service.now()
	var client OwnClient
	err := service.inOwnClient(ctx, caller, func(tx pgx.Tx) error {
		var err error
		client, err = readOwnClient(ctx, tx, now)
		return err
	})
	if err != nil {
		return OwnClient{}, err
	}
	return client, nil
}

// SetRequireTwoFactor activa o desactiva la exigencia de la verificación en dos pasos para
// todos los usuarios del cliente, su titular incluido (sección 5.4). Con la exigencia activa,
// quien no tenga los dos pasos solo puede entrar a activarlos. Devuelve el cliente como quedó.
//
// Activarla exige que el titular ya tenga los dos pasos (D-036): se revisa aquí con la
// identidad de la petición y la base lo vuelve a exigir con la de su fila.
func (service *Service) SetRequireTwoFactor(ctx context.Context, caller Caller, required bool) (OwnClient, error) {
	now := service.now()
	var client OwnClient
	err := service.inOwnClient(ctx, caller, func(tx pgx.Tx) error {
		current, err := readOwnClient(ctx, tx, now)
		if err != nil {
			return err
		}
		if required && !current.RequireTwoFactor && !caller.Identity.TwoFactorEnabled {
			return ownerWithoutTwoFactorError()
		}
		var previous bool
		const set = `SELECT konto_owner_set_require_2fa($1)`
		if err := tx.QueryRow(ctx, set, required).Scan(&previous); err != nil {
			switch db.ErrorCode(err) {
			case stateNotOwner:
				return ErrNotClientOwner
			case stateOwnerWithoutTwoFactor:
				return ownerWithoutTwoFactorError()
			}
			return fmt.Errorf("plataforma: no se pudo cambiar la exigencia de dos pasos: %w", err)
		}
		if previous != required {
			err := recordOwnerAction(ctx, tx, caller, audit.ActionClientUpdated, audit.EntityClient, caller.Identity.ClientID,
				map[string]any{"require_2fa": previous},
				map[string]any{"require_2fa": required},
			)
			if err != nil {
				return err
			}
		}
		client, err = readOwnClient(ctx, tx, now)
		return err
	})
	if err != nil {
		return OwnClient{}, err
	}
	return client, nil
}

// InviteClientUser da de alta a un usuario adicional del cliente y le manda su invitación
// por correo (sección 6.3). Respeta el límite de usuarios adicionales del cliente: si ya está
// lleno, se rechaza con un mensaje que dice qué hacer.
func (service *Service) InviteClientUser(ctx context.Context, caller Caller, input ClientUserInput) (ClientUser, error) {
	problems := fieldErrors{}
	name, ok := cleanName(input.Name)
	if !ok {
		problems.add("name", fmt.Sprintf("Escribe el nombre del usuario (máximo %d caracteres).", MaxNameLength))
	}
	email, ok := cleanEmail(input.Email)
	if !ok {
		problems.add("email", "Escribe un correo válido.")
	}
	if err := problems.err(); err != nil {
		return ClientUser{}, err
	}

	now := service.now()
	var invited ClientUser
	err := service.inOwnClient(ctx, caller, func(tx pgx.Tx) error {
		client, err := readOwnClient(ctx, tx, now)
		if err != nil {
			return err
		}
		var userID string
		const invite = `SELECT konto_owner_invite_user($1, $2)`
		if err := tx.QueryRow(ctx, invite, email, name).Scan(&userID); err != nil {
			if db.IsUniqueViolation(err, "users_email_unique") {
				return &ValidationError{Fields: map[string]string{"email": "Ya existe una cuenta de Konto con ese correo."}}
			}
			if code := db.ErrorCode(err); code == stateNotOwner || code == stateUserLimit {
				return ownerFunctionError(err, client.MaxExtraUsers, "")
			}
			return fmt.Errorf("plataforma: no se pudo invitar al usuario: %w", err)
		}
		user := ClientUser{ID: userID, Name: name, Email: email, Status: auth.StatusInvited}
		expires, err := service.sendInvitation(ctx, tx, client, user)
		if err != nil {
			return err
		}
		err = recordOwnerAction(ctx, tx, caller, audit.ActionUserInvited, audit.EntityUser, userID,
			nil,
			map[string]any{"email": email, "name": name, "expires_at": expires},
		)
		if err != nil {
			return err
		}
		invited, err = findClientUser(ctx, tx, userID, now)
		return err
	})
	if err != nil {
		return ClientUser{}, err
	}
	return invited, nil
}

// changeClientUser es el molde de las operaciones del titular sobre uno de sus usuarios: abre
// la transacción con su alcance, lee el cliente y al usuario, corre la operación y devuelve
// al usuario como quedó.
func (service *Service) changeClientUser(ctx context.Context, caller Caller, id string, work func(tx pgx.Tx, client OwnClient, user ClientUser, now time.Time) error) (ClientUser, error) {
	now := service.now()
	var updated ClientUser
	err := service.inOwnClient(ctx, caller, func(tx pgx.Tx) error {
		client, err := readOwnClient(ctx, tx, now)
		if err != nil {
			return err
		}
		user, err := findClientUser(ctx, tx, id, now)
		if err != nil {
			return err
		}
		if err := work(tx, client, user, now); err != nil {
			return err
		}
		updated, err = findClientUser(ctx, tx, id, now)
		return err
	})
	if err != nil {
		return ClientUser{}, err
	}
	return updated, nil
}

// ResendClientInvitation genera un enlace de invitación nuevo para un usuario del cliente que
// todavía no la acepta y se lo manda por correo. El enlace anterior deja de valer.
func (service *Service) ResendClientInvitation(ctx context.Context, caller Caller, id string) (ClientUser, error) {
	return service.changeClientUser(ctx, caller, id, func(tx pgx.Tx, client OwnClient, user ClientUser, now time.Time) error {
		switch user.Status {
		case auth.StatusActive:
			return &ConflictError{Message: "El usuario ya aceptó su invitación."}
		case auth.StatusDisabled:
			if !user.RevokedByOwner {
				return disabledByPlatformError()
			}
			return &ConflictError{Message: "El usuario tiene el acceso revocado: restáuralo y se le mandará una invitación nueva."}
		}
		expires, err := service.sendInvitation(ctx, tx, client, user)
		if err != nil {
			return err
		}
		return recordOwnerAction(ctx, tx, caller, audit.ActionUserInvitationResent, audit.EntityUser, user.ID,
			nil,
			map[string]any{"expires_at": expires},
		)
	})
}

// RevokeClientUser revoca el acceso de un usuario del cliente (sección 6.3): lo desactiva,
// cierra sus sesiones al instante, olvida sus dispositivos recordados y anula sus enlaces
// pendientes. Sus roles en los espacios y lo que haya capturado se conservan. No aplica al
// propio titular ni a un superadministrador.
//
// Queda anotado que fue el titular quien lo desactivó: por eso después puede restaurarlo.
func (service *Service) RevokeClientUser(ctx context.Context, caller Caller, id string) (ClientUser, error) {
	// Un identificador se puede escribir con mayúsculas: se compara sin distinguirlas.
	if strings.EqualFold(id, caller.Identity.UserID) {
		return ClientUser{}, ErrSelf
	}
	return service.changeClientUser(ctx, caller, id, func(tx pgx.Tx, client OwnClient, user ClientUser, now time.Time) error {
		if user.Status == auth.StatusDisabled {
			if !user.RevokedByOwner {
				return disabledByPlatformError()
			}
			return &ConflictError{Message: "El usuario ya tiene el acceso revocado."}
		}
		var closed int
		const revoke = `SELECT konto_owner_revoke_access($1, $2)`
		if err := tx.QueryRow(ctx, revoke, user.ID, now).Scan(&closed); err != nil {
			if code := db.ErrorCode(err); code == stateNotOwner || code == stateNoSuchUser || code == stateWrongStatus {
				return ownerFunctionError(err, client.MaxExtraUsers, "A este usuario no le puedes revocar el acceso: su cuenta la administra Konto.")
			}
			return fmt.Errorf("plataforma: no se pudo revocar el acceso: %w", err)
		}
		return recordOwnerAction(ctx, tx, caller, audit.ActionUserAccessRevoked, audit.EntityUser, user.ID,
			map[string]any{"status": user.Status},
			map[string]any{"status": auth.StatusDisabled, "sessions_closed": closed},
		)
	})
}

// RestoreClientUser le devuelve el acceso a un usuario al que el titular se lo había
// revocado, si cabe en el límite de usuarios adicionales. Recupera los roles que tenía en los
// espacios. Si nunca aceptó su invitación, se le manda una nueva.
//
// El titular solo deshace lo que él hizo: a quien desactivó el superadministrador en el panel
// no lo puede restaurar (la base lo rechaza igual, con KT004).
func (service *Service) RestoreClientUser(ctx context.Context, caller Caller, id string) (ClientUser, error) {
	return service.changeClientUser(ctx, caller, id, func(tx pgx.Tx, client OwnClient, user ClientUser, now time.Time) error {
		if user.Status != auth.StatusDisabled {
			return &ConflictError{Message: "El usuario no tiene el acceso revocado."}
		}
		if !user.RevokedByOwner {
			return disabledByPlatformError()
		}
		var status string
		const restore = `SELECT konto_owner_restore_access($1)`
		if err := tx.QueryRow(ctx, restore, user.ID).Scan(&status); err != nil {
			if code := db.ErrorCode(err); code == stateNotOwner || code == stateUserLimit || code == stateNoSuchUser || code == stateWrongStatus || code == stateDisabledByPlatform {
				return ownerFunctionError(err, client.MaxExtraUsers, "A este usuario no le puedes restaurar el acceso: su cuenta la administra Konto.")
			}
			return fmt.Errorf("plataforma: no se pudo restaurar el acceso: %w", err)
		}
		after := map[string]any{"status": status}
		if status == auth.StatusInvited {
			user.Status = status
			expires, err := service.sendInvitation(ctx, tx, client, user)
			if err != nil {
				return err
			}
			after["expires_at"] = expires
		}
		return recordOwnerAction(ctx, tx, caller, audit.ActionUserAccessRestored, audit.EntityUser, user.ID,
			map[string]any{"status": auth.StatusDisabled},
			after,
		)
	})
}

// CancelClientInvitation cancela la invitación pendiente de un usuario del cliente (D-036): su
// cuenta deja de existir, el enlace que recibió ya no sirve, su lugar en el límite de usuarios
// se libera y su correo queda libre para invitarlo otra vez o para otro cliente. Sus personas
// en los espacios se conservan sin usuario ligado.
//
// Solo aplica a quien todavía no acepta su invitación. El envío no se devuelve al tope de
// invitaciones del día. La cancelación queda en la bitácora de plataforma con su correo y su
// nombre, porque la cuenta ya no existe para mostrarlos.
func (service *Service) CancelClientInvitation(ctx context.Context, caller Caller, id string) error {
	now := service.now()
	return service.inOwnClient(ctx, caller, func(tx pgx.Tx) error {
		client, err := readOwnClient(ctx, tx, now)
		if err != nil {
			return err
		}
		user, err := findClientUser(ctx, tx, id, now)
		if err != nil {
			return err
		}
		switch {
		case user.IsClientOwner:
			return &ConflictError{Message: "No hay una invitación pendiente que cancelar: es el titular del cliente."}
		case user.Status == auth.StatusActive:
			return &ConflictError{Message: "El usuario ya aceptó su invitación: si ya no debe entrar, revoca su acceso."}
		case user.Status == auth.StatusDisabled && !user.RevokedByOwner:
			return disabledByPlatformError()
		case user.Status == auth.StatusDisabled:
			return &ConflictError{Message: "El usuario tiene el acceso revocado: no hay una invitación pendiente que cancelar."}
		}
		const cancel = `SELECT konto_owner_cancel_invitation($1)`
		if _, err := tx.Exec(ctx, cancel, user.ID); err != nil {
			if code := db.ErrorCode(err); code == stateNotOwner || code == stateNoSuchUser || code == stateWrongStatus {
				return ownerFunctionError(err, client.MaxExtraUsers, "El usuario ya no tiene una invitación pendiente.")
			}
			return fmt.Errorf("plataforma: no se pudo cancelar la invitación: %w", err)
		}
		return recordOwnerAction(ctx, tx, caller, audit.ActionUserInvitationCancelled, audit.EntityUser, user.ID,
			map[string]any{"email": user.Email, "name": user.Name, "status": user.Status},
			nil,
		)
	})
}
