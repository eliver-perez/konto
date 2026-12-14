// Textos en español de los valores que la API entrega como códigos: estados y acciones de
// la bitácora.

import type { AuditCategory, ClientStatus, UserStatus } from "./types";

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

/** Nombre de cada grupo de acciones de la bitácora de plataforma. */
export const AUDIT_CATEGORY_LABELS: Record<AuditCategory, string> = {
  "": "Todas",
  auth: "Accesos",
  client: "Clientes",
  user: "Usuarios",
  superadmin: "Superadministradores",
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
  "user.disabled": "Usuario desactivado",
  "user.enabled": "Usuario reactivado",
  "user.sessions_revoked": "Sesiones cerradas por el administrador",
  "user.2fa_reset": "Verificación en dos pasos restablecida",
  "user.unlocked": "Usuario desbloqueado",
  "superadmin.created": "Superadministrador creado",
  "superadmin.invitation_reissued": "Enlace de superadministrador emitido de nuevo",
};

/** Describe una acción de la bitácora. Si no se conoce, devuelve su código tal cual. */
export function auditActionLabel(action: string): string {
  return AUDIT_ACTION_LABELS[action] ?? action;
}

/** Nombre en español de los campos que aparecen en el antes y el después de la bitácora. */
const AUDIT_FIELD_LABELS: Record<string, string> = {
  name: "Nombre",
  email: "Correo",
  owner_email: "Correo del titular",
  status: "Estado",
  max_extra_users: "Usuarios adicionales",
  timezone: "Zona horaria",
  is_client_owner: "Titular",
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
  },
};

/**
 * Texto de un valor de la bitácora que llega como clave del servidor (por ejemplo, el
 * método «trusted_device»). Si no se conoce, devuelve el valor tal cual.
 */
export function auditValueLabel(field: string, value: string): string {
  return AUDIT_VALUE_LABELS[field]?.[value] ?? value;
}
