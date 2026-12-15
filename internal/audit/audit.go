// Package audit escribe y consulta la bitácora (sección 14 de la especificación).
//
// La bitácora solo crece: el rol de la aplicación no puede modificar ni borrar sus registros.
// Cada registro dice quién hizo qué, sobre qué entidad, desde qué dirección IP y, cuando
// aplica, el antes y el después de los campos que cambiaron. Nunca se guardan contraseñas,
// códigos ni tokens.
package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"reflect"

	"github.com/jackc/pgx/v5"
)

// Acciones de acceso: las hace el propio usuario sobre su cuenta.
const (
	ActionLogin                    = "auth.login"
	ActionLoginFailed              = "auth.login_failed"
	ActionLoginDenied              = "auth.login_denied"
	ActionTwoFactorFailed          = "auth.2fa_failed"
	ActionLocked                   = "auth.locked"
	ActionLogout                   = "auth.logout"
	ActionInvitationAccepted       = "auth.invitation_accepted"
	ActionPasswordChanged          = "auth.password_changed"
	ActionPasswordResetRequested   = "auth.password_reset_requested"
	ActionPasswordReset            = "auth.password_reset"
	ActionTwoFactorEnabled         = "auth.2fa_enabled"
	ActionTwoFactorDisabled        = "auth.2fa_disabled"
	ActionRecoveryCodesRegenerated = "auth.recovery_codes_regenerated"
	ActionRecoveryCodeUsed         = "auth.recovery_code_used"
	ActionSessionRevoked           = "auth.session_revoked"
	ActionOtherSessionsRevoked     = "auth.other_sessions_revoked"
	ActionTrustedDeviceRemoved     = "auth.trusted_device_removed"
)

// Acciones de plataforma: las hace el superadministrador en el panel o por consola. Las de
// invitar, reenviar la invitación y cambiar el cliente también las hace el titular de un
// cliente sobre el suyo.
const (
	ActionClientCreated         = "client.created"
	ActionClientUpdated         = "client.updated"
	ActionClientSuspended       = "client.suspended"
	ActionClientReactivated     = "client.reactivated"
	ActionUserInvited           = "user.invited"
	ActionUserInvitationResent  = "user.invitation_resent"
	ActionUserDisabled          = "user.disabled"
	ActionUserEnabled           = "user.enabled"
	ActionUserSessionsRevoked   = "user.sessions_revoked"
	ActionUserTwoFactorReset    = "user.2fa_reset"
	ActionUserUnlocked          = "user.unlocked"
	ActionSuperadminCreated     = "superadmin.created"
	ActionSuperadminLinkReissue = "superadmin.invitation_reissued"
)

// Acciones del titular de un cliente sobre el acceso de sus usuarios (sección 6.3). No son de
// ningún espacio: quedan en la bitácora de plataforma.
const (
	ActionUserAccessRevoked  = "user.access_revoked"
	ActionUserAccessRestored = "user.access_restored"
)

// Acciones sobre un espacio, sus miembros y sus personas. Llevan el espacio (Entry.SpaceID) y
// las ve su Titular en la bitácora del espacio.
const (
	ActionSpaceCreated      = "space.created"
	ActionSpaceUpdated      = "space.updated"
	ActionSpaceArchived     = "space.archived"
	ActionSpaceRestored     = "space.restored"
	ActionMemberAdded       = "member.added"
	ActionMemberRoleChanged = "member.role_changed"
	ActionMemberRemoved     = "member.removed"
	ActionPersonCreated     = "person.created"
	ActionPersonUpdated     = "person.updated"
	ActionPersonArchived    = "person.archived"
	ActionPersonRestored    = "person.restored"
)

// Entidades sobre las que recae una acción. En un registro de miembro, el identificador de la
// entidad es el del usuario.
const (
	EntityUser   = "user"
	EntityClient = "client"
	EntitySpace  = "space"
	EntityMember = "member"
	EntityPerson = "person"
)

// SpaceEntities son las entidades que pueden aparecer en la bitácora de un espacio, para el
// filtro por tipo de entidad.
var SpaceEntities = []string{EntitySpace, EntityMember, EntityPerson}

// SpaceActions son las acciones que pueden aparecer en la bitácora de un espacio, para el
// filtro por acción.
var SpaceActions = []string{
	ActionSpaceCreated,
	ActionSpaceUpdated,
	ActionSpaceArchived,
	ActionSpaceRestored,
	ActionMemberAdded,
	ActionMemberRoleChanged,
	ActionMemberRemoved,
	ActionPersonCreated,
	ActionPersonUpdated,
	ActionPersonArchived,
	ActionPersonRestored,
}

// Entry es un registro de bitácora por escribir. Los campos de texto vacíos se guardan como NULL.
type Entry struct {
	// ClientID es el cliente al que pertenece el registro. Vacío en las acciones de plataforma
	// que no son de ningún cliente.
	ClientID string
	// SpaceID es el espacio al que pertenece el registro. Vacío en lo que no es de un espacio
	// (accesos, usuarios y clientes): esos registros forman la bitácora de plataforma.
	SpaceID string
	// UserID es quien hizo la acción. Vacío cuando no hay usuario (un intento de acceso con un
	// correo que no existe, o una tarea por consola).
	UserID string
	// Action es una de las constantes Action*.
	Action string
	// Entity y EntityID dicen sobre qué recayó la acción.
	Entity   string
	EntityID string
	// Before y After son el antes y el después de los campos que cambiaron, o datos de
	// contexto de la acción. Se guardan como JSON; nil se guarda como NULL.
	Before any
	After  any
	// IP es la dirección desde la que se hizo la acción. El valor cero se guarda como NULL.
	IP netip.Addr
}

// Record escribe un registro en la bitácora, dentro de la transacción de la acción: si la
// acción se revierte, su registro también.
func Record(ctx context.Context, tx pgx.Tx, entry Entry) error {
	before, err := encodeJSON(entry.Before)
	if err != nil {
		return fmt.Errorf("bitácora: no se pudo codificar el estado anterior: %w", err)
	}
	after, err := encodeJSON(entry.After)
	if err != nil {
		return fmt.Errorf("bitácora: no se pudo codificar el estado nuevo: %w", err)
	}
	var ip any
	if entry.IP.IsValid() {
		// Unmap deja «::ffff:203.0.113.7» como «203.0.113.7», igual que en las demás tablas.
		ip = entry.IP.Unmap()
	}

	const insert = `
		INSERT INTO audit_log (
			client_id,
			space_id,
			user_id,
			action,
			entity,
			entity_id,
			before,
			after,
			ip
		)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`
	_, err = tx.Exec(ctx, insert,
		nullable(entry.ClientID),
		nullable(entry.SpaceID),
		nullable(entry.UserID),
		entry.Action,
		entry.Entity,
		nullable(entry.EntityID),
		before,
		after,
		ip,
	)
	if err != nil {
		return fmt.Errorf("bitácora: no se pudo escribir el registro %s: %w", entry.Action, err)
	}
	return nil
}

// Changes compara el antes y el después de una entidad y devuelve solo los campos que
// cambiaron, que es lo que guarda la bitácora (sección 14). Un campo que solo está de un lado
// cuenta como cambio y del otro lado queda en null. Si nada cambió devuelve nil y nil, y
// quien llama no escribe ningún registro.
func Changes(before map[string]any, after map[string]any) (changedBefore map[string]any, changedAfter map[string]any) {
	changedBefore = map[string]any{}
	changedAfter = map[string]any{}
	for field, old := range before {
		current, present := after[field]
		if !present || !reflect.DeepEqual(old, current) {
			changedBefore[field] = old
			changedAfter[field] = current
		}
	}
	for field, current := range after {
		if _, present := before[field]; !present {
			changedBefore[field] = nil
			changedAfter[field] = current
		}
	}
	if len(changedBefore) == 0 {
		return nil, nil
	}
	return changedBefore, changedAfter
}

// encodeJSON convierte un valor a JSON para una columna jsonb. nil se queda como NULL.
func encodeJSON(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	return string(encoded), nil
}

// nullable convierte un texto vacío en NULL.
func nullable(text string) any {
	if text == "" {
		return nil
	}
	return text
}
