// Textos en español de los valores que la API entrega como códigos: estados, roles, colores
// y acciones de la bitácora.

import type { AuditCategory, ClientStatus, SpaceRole, UserStatus } from "./types";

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
];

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
  "user.access_revoked": "Acceso revocado por el titular",
  "user.access_restored": "Acceso restaurado por el titular",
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
  "person.restored": "Persona restaurada",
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
  role: SPACE_ROLE_LABELS,
  color: PERSON_COLOR_LABELS,
};

/**
 * Texto de un valor de la bitácora que llega como clave del servidor (por ejemplo, el
 * método «trusted_device»). Si no se conoce, devuelve el valor tal cual.
 */
export function auditValueLabel(field: string, value: string): string {
  return AUDIT_VALUE_LABELS[field]?.[value] ?? value;
}
