// Tipos de los datos que entrega la API (/api/v1). Los nombres de los campos son los del
// JSON, tal como los escribe el servidor en internal/httpapi, internal/auth,
// internal/platform e internal/audit.

/** Usuario de la sesión. */
export interface SessionUser {
  id: string;
  email: string;
  name: string;
  is_superadmin: boolean;
  is_client_owner: boolean;
  two_factor_enabled: boolean;
  two_factor_required: boolean;
}

/** Cliente (organización) al que pertenece el usuario de la sesión. */
export interface SessionClient {
  id: string;
  name: string;
  timezone: string;
}

/**
 * Estado de la sesión del navegador. Con él se decide qué pantalla mostrar: el inicio de
 * sesión, el código de dos pasos, la activación obligatoria de dos pasos o la aplicación.
 */
export interface SessionState {
  /** Hay una sesión completa. */
  authenticated: boolean;
  /** La contraseña ya se aceptó y falta el código de dos pasos. */
  pending_two_factor: boolean;
  /** El usuario debe activar la verificación en dos pasos antes de usar la aplicación. */
  must_enable_two_factor: boolean;
  /** Valor que se manda en X-CSRF-Token al modificar datos. */
  csrf_token: string;
  /** Solo vienen con una sesión completa. */
  user: SessionUser | null;
  client: SessionClient | null;
}

/** Tipo de enlace que llega por correo. */
export type LinkKind = "invitation" | "password_reset";

/** A quién pertenece un enlace de invitación o de restablecimiento. */
export interface LinkInfo {
  kind: LinkKind;
  email: string;
  name: string;
}

/** Estado de la cuenta para la pantalla Mi cuenta. */
export interface AccountSummary {
  two_factor_enabled: boolean;
  two_factor_required: boolean;
  recovery_codes_remaining: number;
  password_changed_at: string | null;
}

/** Datos para activar la verificación en dos pasos. */
export interface TwoFactorSetupData {
  /** Secreto para capturarlo a mano en la app autenticadora. */
  secret: string;
  /** Dirección otpauth:// que codifica el QR. */
  uri: string;
  /** Imagen PNG del código QR, en base64. */
  qr_png: string;
}

/** Códigos de recuperación recién generados. Solo se muestran una vez. */
export interface RecoveryCodes {
  recovery_codes: string[];
}

/** Una sesión abierta del usuario. */
export interface SessionInfo {
  id: string;
  device: string;
  ip: string;
  created_at: string;
  last_seen_at: string;
  /** Es la sesión de este navegador. */
  current: boolean;
}

/** Un dispositivo recordado: en él no se pide el código de dos pasos. */
export interface TrustedDevice {
  id: string;
  label: string;
  created_at: string;
  last_used_at: string;
  expires_at: string;
  /** Es este navegador. */
  current: boolean;
}

/** Lista simple, sin paginación. */
export interface ItemList<T> {
  items: T[];
}

/** Página de una lista paginada por cursor. next_cursor vacío es la última página. */
export interface Page<T> {
  items: T[];
  next_cursor: string;
}

/** Estado de un cliente. */
export type ClientStatus = "active" | "suspended";

/** Estado de un usuario. */
export type UserStatus = "invited" | "active" | "disabled";

/** Cliente (organización) como lo ve el panel de administración. */
export interface Client {
  id: string;
  name: string;
  status: ClientStatus;
  max_extra_users: number;
  require_2fa: boolean;
  timezone: string;
  created_at: string;
  owner_id: string;
  owner_name: string;
  owner_email: string;
  owner_status: UserStatus | "";
  user_count: number;
}

/** Usuario como lo ve el panel de administración. */
export interface AdminUser {
  id: string;
  client_id: string;
  client_name: string;
  email: string;
  name: string;
  status: UserStatus;
  is_superadmin: boolean;
  is_client_owner: boolean;
  two_factor_enabled: boolean;
  locked: boolean;
  locked_until: string | null;
  last_login_at: string | null;
  created_at: string;
  active_sessions: number;
  invitation_expires_at: string | null;
}

/** Un cliente con sus usuarios. */
export interface ClientDetail {
  client: Client;
  users: AdminUser[];
}

/** Datos para dar de alta un cliente con su titular. */
export interface ClientInput {
  name: string;
  owner_name: string;
  owner_email: string;
  max_extra_users: number;
  timezone: string;
}

/** Cambios a un cliente. Solo se modifican los campos presentes. */
export interface ClientUpdate {
  name?: string;
  max_extra_users?: number;
  timezone?: string;
}

/** Filtros de la lista de clientes. */
export interface ClientFilter {
  q: string;
  status: ClientStatus | "";
}

/** Filtros de la lista de usuarios. */
export interface UserFilter {
  q: string;
  status: UserStatus | "";
  client_id?: string;
}

/** Operaciones del panel sobre un usuario. Es el último tramo de la ruta de la API. */
export type UserAction =
  "disable" | "enable" | "revoke-sessions" | "reset-2fa" | "resend-invitation" | "unlock";

/** Grupo de acciones de la bitácora de plataforma. */
export type AuditCategory = "" | "auth" | "client" | "user" | "superadmin";

/** Filtros de la bitácora. from y to son instantes RFC 3339: desde from hasta antes de to. */
export interface AuditFilter {
  category: AuditCategory;
  q: string;
  from: string;
  to: string;
}

/** Valores de los campos que cambiaron en un registro de la bitácora. */
export type AuditValues = Record<string, unknown> | null;

/** Un registro de la bitácora de plataforma. */
export interface AuditItem {
  id: string;
  created_at: string;
  action: string;
  entity: string;
  entity_id: string;
  actor_id: string;
  actor_name: string;
  actor_email: string;
  /** Sobre quién o qué fue la acción (nombre o correo). */
  target: string;
  client_name: string;
  ip: string;
  before: AuditValues;
  after: AuditValues;
}
