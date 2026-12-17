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
	ActionClientCreated        = "client.created"
	ActionClientUpdated        = "client.updated"
	ActionClientSuspended      = "client.suspended"
	ActionClientReactivated    = "client.reactivated"
	ActionUserInvited          = "user.invited"
	ActionUserInvitationResent = "user.invitation_resent"
	// ActionUserInvitationLinkShown es un reenvío de invitación sin servidor de correo: el
	// enlace nuevo se mostró en el panel para copiarlo, en lugar de mandarse (D-049).
	ActionUserInvitationLinkShown = "user.invitation_link_shown"
	ActionUserDisabled            = "user.disabled"
	ActionUserEnabled             = "user.enabled"
	ActionUserSessionsRevoked     = "user.sessions_revoked"
	ActionUserTwoFactorReset      = "user.2fa_reset"
	ActionUserUnlocked            = "user.unlocked"
	ActionSuperadminCreated       = "superadmin.created"
	ActionSuperadminLinkReissue   = "superadmin.invitation_reissued"
	// Catálogo global de bancos y monedas (sección 7.3). Las monedas no tienen identificador
	// UUID: su código va en el después del registro.
	ActionBankCreated     = "catalog.bank_created"
	ActionBankUpdated     = "catalog.bank_updated"
	ActionCurrencyCreated = "catalog.currency_created"
	ActionCurrencyUpdated = "catalog.currency_updated"
	// ActionMailRetried es un correo fallido que el superadministrador volvió a poner en la
	// cola desde el panel (D-051).
	ActionMailRetried = "mail.retried"
)

// Acciones del titular de un cliente sobre el acceso de sus usuarios (sección 6.3). No son de
// ningún espacio: quedan en la bitácora de plataforma.
const (
	ActionUserAccessRevoked  = "user.access_revoked"
	ActionUserAccessRestored = "user.access_restored"
	// ActionUserInvitationCancelled es la cancelación de una invitación pendiente: la cuenta
	// invitada deja de existir y el registro guarda su correo y su nombre (D-036).
	ActionUserInvitationCancelled = "user.invitation_cancelled"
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

// Acciones sobre la configuración financiera de un espacio (etapa 3): cuentas y tarjetas, sus
// plásticos y las categorías. Las hace su Titular y quedan en la bitácora del espacio.
const (
	ActionAccountCreated   = "account.created"
	ActionAccountUpdated   = "account.updated"
	ActionAccountArchived  = "account.archived"
	ActionAccountRestored  = "account.restored"
	ActionPlasticCreated   = "plastic.created"
	ActionPlasticUpdated   = "plastic.updated"
	ActionPlasticArchived  = "plastic.archived"
	ActionPlasticRestored  = "plastic.restored"
	ActionCategoryCreated  = "category.created"
	ActionCategoryUpdated  = "category.updated"
	ActionCategoryArchived = "category.archived"
	ActionCategoryRestored = "category.restored"
)

// Acciones sobre los movimientos de un espacio (etapa 3). Las hacen quienes capturan (Titular
// y Editor); los tipos de cambio los registra el Titular. La historia de un movimiento y de su
// transferencia la ve cualquier miembro en el detalle del movimiento.
const (
	ActionTransactionCreated  = "transaction.created"
	ActionTransactionUpdated  = "transaction.updated"
	ActionTransactionDeleted  = "transaction.deleted"
	ActionTransactionRestored = "transaction.restored"
	ActionTransferCreated     = "transfer.created"
	ActionTransferUpdated     = "transfer.updated"
	ActionTransferDeleted     = "transfer.deleted"
	ActionTransferRestored    = "transfer.restored"
	ActionExchangeRateSet     = "exchange_rate.set"
	ActionExchangeRateDeleted = "exchange_rate.deleted"
	// Reglas de categorización (sección 8.5). Las administra el Titular; una regla aprendida
	// («¿aplicar a futuros?») se anota como alta con created_from = learned.
	ActionRuleCreated = "rule.created"
	ActionRuleUpdated = "rule.updated"
	ActionRuleDeleted = "rule.deleted"
	// Fuentes de ingreso del espacio (sección 7.5).
	ActionIncomeSourceCreated  = "income_source.created"
	ActionIncomeSourceUpdated  = "income_source.updated"
	ActionIncomeSourceArchived = "income_source.archived"
	ActionIncomeSourceRestored = "income_source.restored"
	// Verificación de saldo de una cuenta (sección 8.4). Su ajuste, si lo hubo, se anota aparte
	// como alta de movimiento.
	ActionBalanceChecked = "balance_check.created"
	// Tarjetas (sección 9, etapa 5): datos del estado de cuenta de un periodo capturados a mano
	// y planes de meses sin intereses. El alta de un plan anota también el alta de su compra.
	ActionCardPeriodUpdated        = "card_period.updated"
	ActionInstallmentPlanCreated   = "installment_plan.created"
	ActionInstallmentPlanCancelled = "installment_plan.cancelled"
	ActionInstallmentPlanDeleted   = "installment_plan.deleted"
	// Importación de estados de cuenta (sección 10, etapa 6): subida, confirmación y descarte.
	ActionStatementImportUploaded  = "statement_import.uploaded"
	ActionStatementImportConfirmed = "statement_import.confirmed"
	ActionStatementImportDiscarded = "statement_import.discarded"
	// RFC del espacio (sección 15.3): los agrega y los quita el Titular.
	ActionTaxIDAdded   = "space_tax_id.added"
	ActionTaxIDRemoved = "space_tax_id.removed"
	// CFDI (sección 11, etapa 7): la subida de cada XML nuevo, la respuesta a «¿lo emitiste o lo
	// recibiste?», la liga con un movimiento (también al crearlo desde el CFDI), soltarla, ignorar
	// el CFDI y volverlo a pendiente.
	ActionCFDIUploaded     = "cfdi.uploaded"
	ActionCFDIDirectionSet = "cfdi.direction_set"
	ActionCFDILinked       = "cfdi.linked"
	ActionCFDIUnlinked     = "cfdi.unlinked"
	ActionCFDIIgnored      = "cfdi.ignored"
	ActionCFDIRestored     = "cfdi.restored"
	// Etapa 8 (D-079): el estado de una factura o un complemento que cambia sin que se haya tocado
	// directamente (un complemento que llega, se ignora o se restaura).
	ActionCFDIStatusChanged = "cfdi.status_changed"
	// Gastos fijos (sección 12.2, etapa 8): la serie manual que da de alta el Titular, sus
	// cambios, y confirmar, ignorar, terminar o volver a abrir una serie. La detección del worker
	// no se anota: no es una acción de una persona (D-081).
	ActionRecurringCreated   = "recurring.created"
	ActionRecurringUpdated   = "recurring.updated"
	ActionRecurringConfirmed = "recurring.confirmed"
	ActionRecurringIgnored   = "recurring.ignored"
	ActionRecurringEnded     = "recurring.ended"
	ActionRecurringRestored  = "recurring.restored"
	// Topes (sección 13.1, etapa 8): ponerlo, cambiarlo, apagarlo y volver a prenderlo.
	ActionBudgetCreated     = "budget.created"
	ActionBudgetUpdated     = "budget.updated"
	ActionBudgetDeactivated = "budget.deactivated"
	ActionBudgetActivated   = "budget.activated"
	// Perfiles de lectura (secciones 10.3 y 16): los cambia el superadministrador desde el panel.
	// El borrador no se anota (se guarda muchas veces mientras se ajusta); su publicación sí.
	ActionStatementProfileCreated   = "statement_profile.created"
	ActionStatementProfileUpdated   = "statement_profile.updated"
	ActionStatementProfilePublished = "statement_profile.published"
	ActionStatementProfileImported  = "statement_profile.imported"
)

// Entidades sobre las que recae una acción. En un registro de miembro, el identificador de la
// entidad es el del usuario.
const (
	EntityUser   = "user"
	EntityClient = "client"
	EntitySpace  = "space"
	EntityMember = "member"
	EntityPerson = "person"
	// Configuración financiera de un espacio.
	EntityAccount  = "account"
	EntityPlastic  = "plastic"
	EntityCategory = "category"
	// Movimientos, transferencias (sus dos patas) y tipos de cambio de un espacio.
	EntityTransaction  = "transaction"
	EntityTransfer     = "transfer"
	EntityExchangeRate = "exchange_rate"
	EntityRule         = "rule"
	EntityIncomeSource = "income_source"
	EntityBalanceCheck = "balance_check"
	// Periodos de tarjeta y planes de meses sin intereses.
	EntityCardPeriod      = "card_period"
	EntityInstallmentPlan = "installment_plan"
	// EntityStatementImport es la importación de un estado de cuenta.
	EntityStatementImport = "statement_import"
	// EntityTaxID es un RFC del espacio y EntityCFDI, un CFDI.
	EntityTaxID = "space_tax_id"
	EntityCFDI  = "cfdi_document"

	EntityRecurringSeries = "recurring_series"
	EntityBudget          = "budget"
	// EntityStatementProfile es un perfil de lectura de estados de cuenta (catálogo global).
	EntityStatementProfile = "statement_profile"
	// EntityBank y EntityCurrency son las filas del catálogo global.
	EntityBank     = "bank"
	EntityCurrency = "currency"
	// EntityEmail es un correo de la cola.
	EntityEmail = "email"
)

// SpaceEntities son las entidades que pueden aparecer en la bitácora de un espacio, para el
// filtro por tipo de entidad.
var SpaceEntities = []string{
	EntitySpace,
	EntityMember,
	EntityPerson,
	EntityAccount,
	EntityPlastic,
	EntityCategory,
	EntityTransaction,
	EntityTransfer,
	EntityExchangeRate,
	EntityRule,
	EntityIncomeSource,
	EntityBalanceCheck,
	EntityCardPeriod,
	EntityInstallmentPlan,
	EntityStatementImport,
	EntityTaxID,
	EntityCFDI,
	EntityRecurringSeries,
	EntityBudget,
}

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
	ActionAccountCreated,
	ActionAccountUpdated,
	ActionAccountArchived,
	ActionAccountRestored,
	ActionPlasticCreated,
	ActionPlasticUpdated,
	ActionPlasticArchived,
	ActionPlasticRestored,
	ActionCategoryCreated,
	ActionCategoryUpdated,
	ActionCategoryArchived,
	ActionCategoryRestored,
	ActionTransactionCreated,
	ActionTransactionUpdated,
	ActionTransactionDeleted,
	ActionTransactionRestored,
	ActionTransferCreated,
	ActionTransferUpdated,
	ActionTransferDeleted,
	ActionTransferRestored,
	ActionExchangeRateSet,
	ActionExchangeRateDeleted,
	ActionRuleCreated,
	ActionRuleUpdated,
	ActionRuleDeleted,
	ActionIncomeSourceCreated,
	ActionIncomeSourceUpdated,
	ActionIncomeSourceArchived,
	ActionIncomeSourceRestored,
	ActionBalanceChecked,
	ActionCardPeriodUpdated,
	ActionInstallmentPlanCreated,
	ActionInstallmentPlanCancelled,
	ActionInstallmentPlanDeleted,
	ActionStatementImportUploaded,
	ActionStatementImportConfirmed,
	ActionStatementImportDiscarded,
	ActionTaxIDAdded,
	ActionTaxIDRemoved,
	ActionCFDIUploaded,
	ActionCFDIDirectionSet,
	ActionCFDILinked,
	ActionCFDIUnlinked,
	ActionCFDIIgnored,
	ActionCFDIRestored,
	ActionCFDIStatusChanged,
	ActionRecurringCreated,
	ActionRecurringUpdated,
	ActionRecurringConfirmed,
	ActionRecurringIgnored,
	ActionRecurringEnded,
	ActionRecurringRestored,
	ActionBudgetCreated,
	ActionBudgetUpdated,
	ActionBudgetDeactivated,
	ActionBudgetActivated,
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
