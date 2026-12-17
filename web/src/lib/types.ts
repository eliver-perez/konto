// Tipos de los datos que entrega la API (/api/v1). Los nombres de los campos son los del
// JSON, tal como los escribe el servidor en internal/httpapi, internal/auth,
// internal/platform, internal/spaces e internal/audit.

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
  /** De un usuario desactivado: si fue el titular de su cliente quien le revocó el acceso. */
  revoked_by_owner: boolean;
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

/**
 * Resultado de una operación del panel sobre un usuario: cómo quedó y, solo al reenviar una
 * invitación sin servidor de correo, el enlace nuevo para copiarlo (D-049).
 */
export interface UserActionResult extends AdminUser {
  invitation_link?: string;
}

/** Operaciones del panel sobre un usuario. Es el último tramo de la ruta de la API. */
export type UserAction =
  "disable" | "enable" | "revoke-sessions" | "reset-2fa" | "resend-invitation" | "unlock";

/** Grupo de acciones de la bitácora de plataforma. */
export type AuditCategory = "" | "auth" | "client" | "user" | "superadmin" | "catalog" | "mail";

/** Filtros de la bitácora. from y to son instantes RFC 3339: desde from hasta antes de to. */
export interface AuditFilter {
  category: AuditCategory;
  q: string;
  from: string;
  to: string;
}

/** Valores de los campos que cambiaron en un registro de la bitácora. */
export type AuditValues = Record<string, unknown> | null;

/** Un registro de la bitácora: de la de plataforma o de la de un espacio. */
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

// --- Configuración del cliente (titular del cliente) -------------------------------------

/** Un usuario del cliente, como lo ve su titular. */
export interface ClientUser {
  id: string;
  name: string;
  email: string;
  status: UserStatus;
  is_client_owner: boolean;
  two_factor_enabled: boolean;
  created_at: string;
  /**
   * De un usuario desactivado: si fue el titular quien le revocó el acceso. Solo a esos se lo
   * puede restaurar; a quien desactivó el administrador de Konto solo lo reactiva él.
   */
  revoked_by_owner: boolean;
  /** Cuándo vence su invitación; null si ya la aceptó o no tiene una vigente. */
  invitation_expires_at: string | null;
}

/** El cliente de la sesión, con sus usuarios, como lo ve su titular. */
export interface OwnClient {
  id: string;
  name: string;
  timezone: string;
  /** Todos los usuarios del cliente deben tener la verificación en dos pasos. */
  require_2fa: boolean;
  /** Cuántos usuarios adicionales al titular puede tener el cliente. */
  max_extra_users: number;
  /** Cuántos tiene ahora (los que tienen el acceso revocado no cuentan). */
  extra_users: number;
  users: ClientUser[];
}

/** Operaciones del titular sobre un usuario de su cliente. Es el último tramo de la ruta. */
export type ClientUserAction = "resend-invitation" | "cancel-invitation" | "revoke" | "restore";

// --- Espacios ----------------------------------------------------------------------------

/** Rol de un usuario en un espacio (sección 6.2). */
export type SpaceRole = "owner" | "editor" | "viewer";

/** Un espacio, con el rol que tiene en él quien lo consulta. */
export interface Space {
  id: string;
  name: string;
  timezone: string;
  base_currency: string;
  role: SpaceRole;
  /** Cuándo se archivó; null mientras está en uso. */
  archived_at: string | null;
}

/**
 * Tipo de aviso que cada usuario configura por espacio (sección 13.2): límite de pago de tarjeta,
 * topes, cargos recurrentes y resumen semanal.
 */
export type NoticeKind = "payment_due" | "budget" | "recurring" | "weekly_summary";

/** Configuración de un aviso del usuario en uno de sus espacios («Mis avisos»). */
export interface NotificationPref {
  space_id: string;
  space_name: string;
  role: SpaceRole;
  kind: NoticeKind;
  /** El aviso aplica al rol del usuario en ese espacio; si no, no se puede cambiar. */
  available: boolean;
  enabled: boolean;
  /** Días de anticipación, de mayor a menor (solo el aviso de pago; los demás, vacío). */
  days_before: number[];
}

/** Lo que necesita el selector de espacio: los espacios del usuario y el último que usó. */
export interface SpaceOverview {
  /** Espacios en uso donde el usuario tiene rol, por nombre. */
  spaces: Space[];
  /** Último espacio que usó, si todavía tiene rol en él. Vacío si no. */
  last_space_id: string;
}

/** Un espacio en la configuración del cliente, con cuántos miembros tiene. */
export interface ClientSpace extends Space {
  members: number;
}

/** Datos para crear un espacio. Sin zona horaria se usa la del cliente. */
export interface SpaceInput {
  name: string;
  timezone?: string;
}

/** Un usuario con rol en un espacio. */
export interface SpaceMember {
  user_id: string;
  name: string;
  email: string;
  status: UserStatus;
  role: SpaceRole;
  /** Es el titular del cliente: siempre es Titular del espacio y su rol no se cambia. */
  is_client_owner: boolean;
  /** Persona del espacio ligada a este usuario. Vacío si no tiene. */
  person_id: string;
  person_name: string;
}

/** Un usuario del cliente que todavía no tiene rol en el espacio. */
export interface MemberCandidate {
  user_id: string;
  name: string;
  email: string;
  status: UserStatus;
}

/** Miembros de un espacio y a quién más se le puede dar un rol. */
export interface MemberList {
  members: SpaceMember[];
  candidates: MemberCandidate[];
  /** Quien consulta puede dar y quitar el rol Titular: solo el titular del cliente. */
  can_grant_owner: boolean;
}

/** Datos para dar un rol en un espacio. person_id solo cuenta al agregar al usuario. */
export interface MemberInput {
  role: SpaceRole;
  /** Persona que ya existe en el espacio y que pasa a ser la de este usuario. */
  person_id?: string;
}

/** Una persona de un espacio: a quién se le atribuye un movimiento. */
export interface Person {
  id: string;
  name: string;
  /** Clave del color, una de las de PeopleList.colors. */
  color: string;
  /** Usuario ligado a la persona. Vacío si no tiene. */
  user_id: string;
  user_name: string;
  /** Cuándo se archivó; null mientras está en uso. */
  archived_at: string | null;
}

/** Personas de un espacio y las claves de color que se pueden elegir. */
export interface PeopleList {
  items: Person[];
  colors: string[];
}

/** Datos para crear una persona. Sin color, el servidor elige el menos usado. */
export interface PersonInput {
  name: string;
  color?: string;
  user_id?: string;
}

/** Cambios a una persona. Solo se modifican los campos presentes; user_id vacío la desliga. */
export interface PersonUpdate {
  name?: string;
  color?: string;
  user_id?: string;
}

/**
 * Filtros de la bitácora de un espacio (sección 14). from y to son instantes RFC 3339: desde
 * from hasta antes de to. Un filtro vacío no filtra.
 */
export interface SpaceAuditFilter {
  from: string;
  to: string;
  user_id: string;
  entity: string;
  action: string;
}

/** Estado de un correo en la cola. */
export type OutboxStatus = "pending" | "sent" | "failed";

/** Cómo se entrega el correo: por SMTP, en la carpeta de desarrollo o de ninguna forma. */
export type MailDelivery = "smtp" | "folder" | "none";

/**
 * Correo de la cola como lo ve el panel: solo lo que está en claro. Nunca trae el asunto ni
 * los cuerpos (D-030).
 */
export interface OutboxItem {
  id: string;
  to_email: string;
  kind: string;
  status: OutboxStatus;
  attempts: number;
  /** Último error del servidor de correo, o el motivo por el que se anuló o venció. */
  error: string;
  created_at: string;
  updated_at: string;
  /** Siguiente intento; solo en los pendientes. */
  next_attempt_at: string | null;
  sent_at: string | null;
  /** Cuándo deja de poder enviarse. */
  expires_at: string;
  /** Fallido, vigente y con contenido: se puede reintentar. */
  retryable: boolean;
}

/** Cola de correo del panel: los correos de un estado y cuántos hay en cada uno. */
export interface Outbox {
  status: OutboxStatus;
  delivery: MailDelivery;
  counts: Record<OutboxStatus, number>;
  items: OutboxItem[];
  /** Cuántos correos de un estado se muestran como mucho. */
  limit: number;
}

/** Herramienta externa para leer estados de cuenta en PDF. */
export interface SystemTool {
  name: string;
  path: string;
  found: boolean;
  version: string;
  problem: string;
}

/** Estado de una importación de estado de cuenta (sección 7.7). */
export type ImportStatus =
  "queued" | "processing" | "review" | "confirmed" | "failed" | "discarded";

/**
 * Importación de la cola como la ve el superadministrador: solo datos de la cola, nunca del
 * estado de cuenta.
 */
export interface ImportQueueItem {
  id: string;
  client_name: string;
  status: ImportStatus;
  attempts: number;
  queued_at: string;
  started_at: string | null;
  finished_at: string | null;
  error: string;
}

/** Cola de importaciones del estado del sistema. */
export interface ImportQueue {
  queued: number;
  processing: number;
  /** Fallidas en las últimas 24 horas. */
  failed_recently: number;
  /** En cola, en proceso y fallidas de los últimos 30 días. */
  items: ImportQueueItem[];
}

/** Estado del sistema del panel (sección 16). */
export interface SystemStatus {
  version: string;
  env: "dev" | "test" | "prod";
  schema: { version: number; name: string; applied_at: string | null; expected: number };
  mail: {
    delivery: MailDelivery;
    server: string;
    pending: number;
    failed: number;
    oldest_pending: string | null;
  };
  tools: SystemTool[];
  imports: ImportQueue;
  disk: { path: string; free_bytes: number; total_bytes: number; problem: string };
  backup: {
    found: boolean;
    finished_at: string | null;
    dump: string;
    dump_bytes: number;
    stale: boolean;
    /** El respaldo salió cifrado con age (etapa 5); los anteriores no lo están. */
    encrypted: boolean;
    problem: string;
  };
  checked_at: string;
}
