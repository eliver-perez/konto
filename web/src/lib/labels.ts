// Textos en español de los valores que la API entrega como códigos: estados, roles, colores
// y acciones de la bitácora.

import {
  ACCOUNT_KIND_LABELS,
  FREQUENCY_LABELS,
  MATCH_TYPE_LABELS,
  TRANSACTION_SOURCE_LABELS,
  TRANSACTION_TYPE_LABELS,
  TRANSFER_KIND_LABELS,
} from "./ledgerLabels";
import type {
  AuditCategory,
  ClientStatus,
  ImportStatus,
  OutboxStatus,
  SpaceRole,
  SystemStatus,
  UserStatus,
} from "./types";

/** Nombre de cada estado de un cliente. */
export const CLIENT_STATUS_LABELS: Record<ClientStatus, string> = {
  active: "Activo",
  suspended: "Suspendido",
};

/** Nombre de cada estado de un usuario. */
export const USER_STATUS_LABELS: Record<UserStatus, string> = {
  invited: "Invitado",
  active: "Activo",
  disabled: "Desactivado",
};

/** Nombre de cada rol de un espacio (sección 6.2). */
export const SPACE_ROLE_LABELS: Record<SpaceRole, string> = {
  owner: "Titular",
  editor: "Editor",
  viewer: "Lector",
};

/** Qué puede hacer cada rol, en una línea, para elegirlo al dar acceso. */
export const SPACE_ROLE_HINTS: Record<SpaceRole, string> = {
  owner: "Administra el espacio completo: su configuración, sus miembros y su bitácora.",
  editor: "Captura e identifica movimientos y edita los que capturó.",
  viewer: "Solo consulta.",
};

/** Roles de un espacio, del que más puede al que menos. */
export const SPACE_ROLES: ReadonlyArray<SpaceRole> = ["owner", "editor", "viewer"];

/** Nombre del rol de un espacio. Si no se conoce, devuelve su clave tal cual. */
export function spaceRoleLabel(role: string): string {
  return (SPACE_ROLE_LABELS as Record<string, string>)[role] ?? role;
}

/** Nombre de cada color de persona. Las claves son las de internal/spaces/people.go. */
const PERSON_COLOR_LABELS: Record<string, string> = {
  blue: "Azul",
  green: "Verde",
  orange: "Naranja",
  purple: "Morado",
  teal: "Turquesa",
  pink: "Rosa",
  amber: "Ámbar",
  red: "Rojo",
  indigo: "Índigo",
  slate: "Gris",
};

/** Nombre de un color de persona. Si no se conoce, devuelve su clave tal cual. */
export function personColorLabel(color: string): string {
  return PERSON_COLOR_LABELS[color] ?? color;
}

/**
 * Tipos de entidad de la bitácora de un espacio, para el filtro. Son los de
 * audit.SpaceEntities en internal/audit/audit.go.
 */
export const SPACE_AUDIT_ENTITIES: ReadonlyArray<{ value: string; label: string }> = [
  { value: "space", label: "Espacio" },
  { value: "member", label: "Miembros y roles" },
  { value: "person", label: "Personas" },
  { value: "account", label: "Cuentas y tarjetas" },
  { value: "plastic", label: "Plásticos de tarjeta" },
  { value: "category", label: "Categorías" },
  { value: "transaction", label: "Movimientos" },
  { value: "transfer", label: "Transferencias" },
  { value: "exchange_rate", label: "Tipos de cambio" },
  { value: "rule", label: "Reglas de categorización" },
  { value: "income_source", label: "Fuentes de ingreso" },
  { value: "balance_check", label: "Verificaciones de saldo" },
  { value: "card_period", label: "Periodos de tarjeta" },
  { value: "installment_plan", label: "Meses sin intereses" },
  { value: "statement_import", label: "Importaciones de estados de cuenta" },
  { value: "space_tax_id", label: "RFC del espacio" },
  { value: "cfdi_document", label: "CFDI" },
  { value: "recurring_series", label: "Gastos fijos" },
  { value: "budget", label: "Topes" },
];

/**
 * Acciones de la bitácora de un espacio, para el filtro. Son las de audit.SpaceActions en
 * internal/audit/audit.go.
 */
export const SPACE_AUDIT_ACTIONS: ReadonlyArray<string> = [
  "space.created",
  "space.updated",
  "space.archived",
  "space.restored",
  "member.added",
  "member.role_changed",
  "member.removed",
  "person.created",
  "person.updated",
  "person.archived",
  "person.restored",
  "account.created",
  "account.updated",
  "account.archived",
  "account.restored",
  "plastic.created",
  "plastic.updated",
  "plastic.archived",
  "plastic.restored",
  "category.created",
  "category.updated",
  "category.archived",
  "category.restored",
  "transaction.created",
  "transaction.updated",
  "transaction.deleted",
  "transaction.restored",
  "transfer.created",
  "transfer.updated",
  "transfer.deleted",
  "transfer.restored",
  "exchange_rate.set",
  "exchange_rate.deleted",
  "rule.created",
  "rule.updated",
  "rule.deleted",
  "income_source.created",
  "income_source.updated",
  "income_source.archived",
  "income_source.restored",
  "balance_check.created",
  "card_period.updated",
  "installment_plan.created",
  "installment_plan.cancelled",
  "installment_plan.deleted",
  "statement_import.uploaded",
  "statement_import.confirmed",
  "statement_import.discarded",
  "space_tax_id.added",
  "space_tax_id.removed",
  "cfdi.uploaded",
  "cfdi.direction_set",
  "cfdi.linked",
  "cfdi.unlinked",
  "cfdi.ignored",
  "cfdi.restored",
  "cfdi.status_changed",
  "recurring.created",
  "recurring.updated",
  "recurring.confirmed",
  "recurring.ignored",
  "recurring.ended",
  "recurring.restored",
  "budget.created",
  "budget.updated",
  "budget.deactivated",
  "budget.activated",
];

/** Nombre de cada grupo de acciones de la bitácora de plataforma. */
export const AUDIT_CATEGORY_LABELS: Record<AuditCategory, string> = {
  "": "Todas",
  auth: "Accesos",
  client: "Clientes",
  user: "Usuarios",
  superadmin: "Superadministradores",
  catalog: "Catálogo",
  mail: "Correo",
};

/** Descripción de cada acción de la bitácora. Las acciones están en internal/audit/audit.go. */
const AUDIT_ACTION_LABELS: Record<string, string> = {
  "auth.login": "Inicio de sesión",
  "auth.login_failed": "Intento fallido de inicio de sesión",
  "auth.login_denied": "Inicio de sesión rechazado",
  "auth.2fa_failed": "Código de dos pasos incorrecto",
  "auth.locked": "Cuenta bloqueada por intentos fallidos",
  "auth.logout": "Cierre de sesión",
  "auth.invitation_accepted": "Invitación aceptada",
  "auth.password_changed": "Cambio de contraseña",
  "auth.password_reset_requested": "Solicitud para restablecer la contraseña",
  "auth.password_reset": "Contraseña restablecida",
  "auth.2fa_enabled": "Verificación en dos pasos activada",
  "auth.2fa_disabled": "Verificación en dos pasos desactivada",
  "auth.recovery_codes_regenerated": "Códigos de recuperación regenerados",
  "auth.recovery_code_used": "Código de recuperación usado",
  "auth.session_revoked": "Sesión cerrada",
  "auth.other_sessions_revoked": "Otras sesiones cerradas",
  "auth.trusted_device_removed": "Dispositivo recordado olvidado",
  "client.created": "Cliente creado",
  "client.updated": "Cliente modificado",
  "client.suspended": "Cliente suspendido",
  "client.reactivated": "Cliente reactivado",
  "user.invited": "Usuario invitado",
  "user.invitation_resent": "Invitación reenviada",
  "user.invitation_link_shown": "Enlace de invitación mostrado en el panel",
  "user.disabled": "Usuario desactivado",
  "user.enabled": "Usuario reactivado",
  "user.sessions_revoked": "Sesiones cerradas por el administrador",
  "user.2fa_reset": "Verificación en dos pasos restablecida",
  "user.unlocked": "Usuario desbloqueado",
  "user.access_revoked": "Acceso revocado por el titular",
  "user.access_restored": "Acceso restaurado por el titular",
  "user.invitation_cancelled": "Invitación cancelada por el titular",
  "space.created": "Espacio creado",
  "space.updated": "Espacio modificado",
  "space.archived": "Espacio archivado",
  "space.restored": "Espacio restaurado",
  "member.added": "Miembro agregado",
  "member.role_changed": "Rol cambiado",
  "member.removed": "Miembro quitado",
  "person.created": "Persona creada",
  "person.updated": "Persona modificada",
  "person.archived": "Persona archivada",
  "account.created": "Cuenta creada",
  "account.updated": "Cuenta modificada",
  "account.archived": "Cuenta archivada",
  "account.restored": "Cuenta restaurada",
  "plastic.created": "Plástico agregado",
  "plastic.updated": "Plástico modificado",
  "plastic.archived": "Plástico archivado",
  "plastic.restored": "Plástico restaurado",
  "category.created": "Categoría creada",
  "category.updated": "Categoría modificada",
  "category.archived": "Categoría archivada",
  "category.restored": "Categoría restaurada",
  "transaction.created": "Movimiento capturado",
  "transaction.updated": "Movimiento modificado",
  "transaction.deleted": "Movimiento borrado",
  "transaction.restored": "Movimiento restaurado",
  "transfer.created": "Transferencia capturada",
  "transfer.updated": "Transferencia modificada",
  "transfer.deleted": "Transferencia borrada",
  "transfer.restored": "Transferencia restaurada",
  "exchange_rate.set": "Tipo de cambio registrado",
  "exchange_rate.deleted": "Tipo de cambio borrado",
  "rule.created": "Regla creada",
  "rule.updated": "Regla modificada",
  "rule.deleted": "Regla borrada",
  "income_source.created": "Fuente de ingreso creada",
  "income_source.updated": "Fuente de ingreso modificada",
  "income_source.archived": "Fuente de ingreso archivada",
  "income_source.restored": "Fuente de ingreso restaurada",
  "balance_check.created": "Saldo verificado",
  "card_period.updated": "Estado de cuenta capturado",
  "installment_plan.created": "Compra a meses sin intereses",
  "installment_plan.cancelled": "Meses sin intereses cancelados",
  "installment_plan.deleted": "Meses sin intereses borrados",
  "statement_import.uploaded": "Estado de cuenta subido",
  "statement_import.confirmed": "Importación confirmada",
  "statement_import.discarded": "Importación descartada",
  "space_tax_id.added": "RFC agregado",
  "space_tax_id.removed": "RFC quitado",
  "cfdi.uploaded": "CFDI subido",
  "cfdi.direction_set": "Sentido del CFDI indicado",
  "cfdi.linked": "CFDI ligado a un movimiento",
  "cfdi.unlinked": "CFDI desligado",
  "cfdi.ignored": "CFDI ignorado",
  "cfdi.restored": "CFDI vuelto a pendiente",
  "cfdi.status_changed": "Estado de CFDI recalculado",
  "recurring.created": "Gasto fijo dado de alta",
  "recurring.updated": "Gasto fijo cambiado",
  "recurring.confirmed": "Cargo recurrente confirmado",
  "recurring.ignored": "Cargo recurrente ignorado",
  "recurring.ended": "Gasto fijo terminado",
  "recurring.restored": "Gasto fijo vuelto a abrir",
  "budget.created": "Tope puesto",
  "budget.updated": "Tope cambiado",
  "budget.deactivated": "Tope apagado",
  "budget.activated": "Tope vuelto a prender",
  "statement_profile.created": "Perfil de lectura creado",
  "statement_profile.updated": "Perfil de lectura modificado",
  "statement_profile.published": "Perfil de lectura publicado",
  "statement_profile.imported": "Perfil de lectura importado",
  "person.restored": "Persona restaurada",
  "superadmin.created": "Superadministrador creado",
  "superadmin.invitation_reissued": "Enlace de superadministrador emitido de nuevo",
  "catalog.bank_created": "Banco agregado al catálogo",
  "catalog.bank_updated": "Banco del catálogo modificado",
  "catalog.currency_created": "Moneda agregada al catálogo",
  "catalog.currency_updated": "Moneda del catálogo modificada",
  "mail.retried": "Correo fallido devuelto a la cola",
};

/** Describe una acción de la bitácora. Si no se conoce, devuelve su código tal cual. */
export function auditActionLabel(action: string): string {
  return AUDIT_ACTION_LABELS[action] ?? action;
}

/**
 * Copia un catálogo de textos con la primera letra en minúscula, porque en la bitácora el
 * valor va después de «Campo:» y no al inicio de una frase.
 */
function lowercase(labels: Record<string, string>): Record<string, string> {
  return Object.fromEntries(
    Object.entries(labels).map(([key, text]) => [
      key,
      text.charAt(0).toLowerCase() + text.slice(1),
    ]),
  );
}

/** Nombre en español de los campos que aparecen en el antes y el después de la bitácora. */
const AUDIT_FIELD_LABELS: Record<string, string> = {
  name: "Nombre",
  email: "Correo",
  owner_email: "Correo del titular",
  status: "Estado",
  max_extra_users: "Usuarios adicionales",
  require_2fa: "Exigir dos pasos",
  timezone: "Zona horaria",
  role: "Rol",
  color: "Color",
  user_id: "Usuario ligado",
  is_client_owner: "Titular",
  revoked_by_owner: "Revocado por su titular",
  operator: "Operador",
  via: "Medio",
  reason: "Motivo",
  device: "Dispositivo",
  method: "Método",
  new_device: "Dispositivo nuevo",
  remembered: "Dispositivo recordado",
  sessions_closed: "Sesiones cerradas",
  closed: "Sesiones cerradas",
  failed_attempts: "Intentos fallidos",
  replaced: "Códigos reemplazados",
  remaining: "Códigos restantes",
  locked_until: "Bloqueada hasta",
  last_failure: "Último fallo",
  expires_at: "Vence",
  // Finanzas (etapa 3).
  account_id: "Cuenta",
  from_account_id: "Sale de",
  to_account_id: "Entra a",
  to_amount_cents: "Importe que entra",
  kind: "Clase",
  category_id: "Categoría",
  person_id: "Persona",
  plastic_id: "Plástico",
  income_source_id: "Fuente de ingreso",
  date: "Fecha",
  description: "Descripción",
  notes: "Notas",
  amount_cents: "Importe",
  original_currency: "Moneda original",
  original_amount_cents: "Importe original",
  exchange_rate: "Tipo de cambio",
  type: "Tipo",
  direction: "Sentido",
  is_business: "Negocio",
  source: "Origen",
  rule_id: "Regla aplicada",
  pattern: "Texto de la regla",
  match_type: "Forma de comparar",
  priority: "Prioridad",
  position: "Lugar",
  opening_balance_cents: "Saldo inicial",
  opening_date: "Inicio",
  credit_limit_cents: "Límite de crédito",
  expected_amount_cents: "Importe esperado",
  frequency: "Frecuencia",
  expected_day: "Día esperado",
  real_balance_cents: "Saldo real",
  computed_balance_cents: "Saldo calculado",
  difference_cents: "Diferencia",
  check_date: "Fecha de verificación",
  last4: "Últimos 4",
  parent_id: "Categoría madre",
  rate: "Tipo de cambio",
  rate_date: "Fecha",
  currency: "Moneda",
  // Ligas de CFDI (etapa 8).
  transaction_id: "Movimiento",
  transactions: "Movimientos",
  applied_cents: "Aplicado a la factura",
  transaction_cents: "Tomado del movimiento",
  payment_number: "Pago del complemento",
  invoices: "Facturas",
};

/** Nombre de un campo de la bitácora. Si no se conoce, devuelve el del JSON. */
export function auditFieldLabel(field: string): string {
  return AUDIT_FIELD_LABELS[field] ?? field;
}

/**
 * Textos de los valores que el servidor guarda como claves, por campo. Los estados de
 * clientes y usuarios comparten el campo «status».
 */
const AUDIT_VALUE_LABELS: Record<string, Record<string, string>> = {
  method: {
    password: "contraseña",
    trusted_device: "dispositivo recordado",
    totp: "código de la app",
    recovery_code: "código de recuperación",
    invitation: "invitación",
  },
  via: {
    console: "consola del servidor",
  },
  reason: {
    unknown_email: "correo no registrado",
    user_disabled: "cuenta desactivada",
    user_invited: "invitación sin aceptar",
    client_suspended: "cliente suspendido",
  },
  last_failure: {
    password: "contraseña",
    two_factor: "código de verificación",
  },
  status: {
    active: "activo",
    suspended: "suspendido",
    invited: "invitado",
    disabled: "desactivado",
    // Estados de los CFDI (etapas 7 y 8).
    pending: "pendiente",
    partial: "pagada en parte",
    linked: "ligado",
    ignored: "ignorado",
  },
  role: SPACE_ROLE_LABELS,
  color: PERSON_COLOR_LABELS,
  type: TRANSACTION_TYPE_LABELS,
  source: TRANSACTION_SOURCE_LABELS,
  direction: {
    in: "entrada",
    out: "salida",
  },
  match_type: MATCH_TYPE_LABELS,
  frequency: FREQUENCY_LABELS,
  // «kind» lo usan las categorías, las cuentas y las transferencias; sus claves no se repiten.
  kind: {
    expense: "gasto",
    income: "ingreso",
    ...lowercase(ACCOUNT_KIND_LABELS),
    ...lowercase(TRANSFER_KIND_LABELS),
  },
};

/**
 * Texto de un valor de la bitácora que llega como clave del servidor (por ejemplo, el
 * método «trusted_device»). Si no se conoce, devuelve el valor tal cual.
 */
export function auditValueLabel(field: string, value: string): string {
  return AUDIT_VALUE_LABELS[field]?.[value] ?? value;
}

/** Nombre de cada tipo de correo de la cola. Los tipos están en internal/notify/notify.go. */
const MAIL_KIND_LABELS: Record<string, string> = {
  invitation: "Invitación",
  password_reset: "Restablecer contraseña",
  account_locked: "Cuenta bloqueada",
  account_unlocked: "Cuenta desbloqueada",
  new_device: "Acceso desde un dispositivo nuevo",
  password_changed: "Contraseña cambiada",
  two_factor_enabled: "Dos pasos activados",
  two_factor_disabled: "Dos pasos desactivados",
  two_factor_reset: "Dos pasos restablecidos",
  recovery_codes_regenerated: "Códigos de recuperación nuevos",
  recovery_code_used: "Código de recuperación usado",
  payment_due: "Aviso de pago de tarjeta",
  statement_ready: "Estado de cuenta listo para revisar",
  statement_failed: "Estado de cuenta que no se pudo leer",
  test: "Correo de prueba",
};

/** Describe un tipo de correo. Si no se conoce, devuelve su código tal cual. */
export function mailKindLabel(kind: string): string {
  return MAIL_KIND_LABELS[kind] ?? kind;
}

/** Nombre de cada estado de la cola, en plural, para elegir qué ver. */
export const OUTBOX_STATUS_LABELS: Record<OutboxStatus, string> = {
  pending: "Pendientes",
  sent: "Enviados",
  failed: "Fallidos",
};

/** Nombre de cada estado de una importación de estado de cuenta. */
export const IMPORT_STATUS_LABELS: Record<ImportStatus, string> = {
  queued: "En cola",
  processing: "Leyendo",
  review: "Por revisar",
  confirmed: "Confirmada",
  failed: "Fallida",
  discarded: "Descartada",
};

/** Nombre de cada entorno. */
export const ENV_LABELS: Record<SystemStatus["env"], string> = {
  dev: "Desarrollo",
  test: "Pruebas",
  prod: "Producción",
};
