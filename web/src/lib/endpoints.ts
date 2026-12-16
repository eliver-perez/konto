// Una función por cada operación de la API. Las pantallas llaman a estas funciones y nunca
// arman las rutas a mano. El contrato está en internal/httpapi/routes.go.

import { queryString, request } from "./api";
import type {
  AccountSummary,
  AdminUser,
  AuditFilter,
  AuditItem,
  Client,
  ClientDetail,
  ClientFilter,
  ClientInput,
  ClientSpace,
  ClientUpdate,
  ClientUser,
  ClientUserAction,
  ItemList,
  LinkInfo,
  LinkKind,
  MemberInput,
  MemberList,
  NoticeKind,
  NotificationPref,
  Outbox,
  OutboxItem,
  OutboxStatus,
  OwnClient,
  Page,
  PeopleList,
  Person,
  PersonInput,
  PersonUpdate,
  RecoveryCodes,
  SessionInfo,
  SessionState,
  Space,
  SpaceAuditFilter,
  SpaceInput,
  SpaceMember,
  SpaceOverview,
  SystemStatus,
  TrustedDevice,
  TwoFactorSetupData,
  UserAction,
  UserActionResult,
  UserFilter,
} from "./types";

/** Escribe un identificador dentro de una ruta. */
function segment(id: string): string {
  return encodeURIComponent(id);
}

// --- Acceso ------------------------------------------------------------------------------

/** Pide el estado de la sesión del navegador. Sin sesión no es un error. */
export function fetchSession(): Promise<SessionState> {
  return request("GET", "/auth/session");
}

/** Primer paso del inicio de sesión: correo y contraseña. */
export function login(email: string, password: string): Promise<SessionState> {
  return request("POST", "/auth/login", { email, password });
}

/** Segundo paso: código de la app autenticadora o de recuperación. */
export function verifyTwoFactor(code: string, remember: boolean): Promise<SessionState> {
  return request("POST", "/auth/login/2fa", { code, remember });
}

/** Cierra la sesión de este navegador. */
export function logout(): Promise<void> {
  return request("POST", "/auth/logout");
}

/** Pide el correo para restablecer la contraseña. Responde igual exista o no la cuenta. */
export function requestPasswordReset(email: string): Promise<void> {
  return request("POST", "/auth/password/forgot", { email });
}

/** Define una contraseña nueva con el enlace del correo. No inicia sesión. */
export function resetPassword(token: string, password: string): Promise<void> {
  return request("POST", "/auth/password/reset", { token, password });
}

/** Revisa si un enlace sigue siendo válido y de quién es. No lo consume. */
export function checkLink(token: string, kind: LinkKind): Promise<LinkInfo> {
  return request("POST", "/auth/link/check", { token, kind });
}

/** Acepta una invitación: define la contraseña y deja la sesión iniciada. */
export function acceptInvitation(token: string, password: string): Promise<SessionState> {
  return request("POST", "/auth/invitation/accept", { token, password });
}

// --- Mi cuenta ---------------------------------------------------------------------------

/** Estado de la cuenta: dos pasos, códigos de recuperación y último cambio de contraseña. */
export function fetchAccount(): Promise<AccountSummary> {
  return request("GET", "/account");
}

/** Cambia la contraseña. El servidor cierra todas las sesiones, también esta. */
export function changePassword(currentPassword: string, newPassword: string): Promise<void> {
  return request("POST", "/account/password", {
    current_password: currentPassword,
    new_password: newPassword,
  });
}

/**
 * Inicia la activación de la verificación en dos pasos, o el cambio de app autenticadora si
 * la cuenta ya la tiene activa. En el cambio el servidor pide además un código vigente (de
 * la app actual o de recuperación); la app anterior sigue valiendo hasta confirmar la nueva.
 */
export function beginTwoFactorSetup(password: string, code?: string): Promise<TwoFactorSetupData> {
  return request(
    "POST",
    "/account/2fa/setup",
    code === undefined ? { password } : { password, code },
  );
}

/** Confirma la activación con un código de la app. Devuelve los códigos de recuperación. */
export function enableTwoFactor(code: string): Promise<RecoveryCodes> {
  return request("POST", "/account/2fa/enable", { code });
}

/** Desactiva la verificación en dos pasos. */
export function disableTwoFactor(password: string, code: string): Promise<void> {
  return request("POST", "/account/2fa/disable", { password, code });
}

/** Genera códigos de recuperación nuevos; los anteriores dejan de valer. */
export function regenerateRecoveryCodes(password: string, code: string): Promise<RecoveryCodes> {
  return request("POST", "/account/2fa/recovery-codes", { password, code });
}

/** Sesiones abiertas del usuario. */
export function fetchSessions(): Promise<ItemList<SessionInfo>> {
  return request("GET", "/account/sessions");
}

/** Cierra una de las sesiones del usuario. */
export function revokeSession(id: string): Promise<void> {
  return request("DELETE", `/account/sessions/${encodeURIComponent(id)}`);
}

/** Cierra todas las sesiones del usuario menos la de este navegador. */
export function revokeOtherSessions(): Promise<{ closed: number }> {
  return request("POST", "/account/sessions/revoke-others");
}

/** Dispositivos recordados del usuario. */
export function fetchTrustedDevices(): Promise<ItemList<TrustedDevice>> {
  return request("GET", "/account/trusted-devices");
}

/** Olvida un dispositivo recordado. */
export function deleteTrustedDevice(id: string): Promise<void> {
  return request("DELETE", `/account/trusted-devices/${encodeURIComponent(id)}`);
}

/** Configuración de avisos del usuario en cada uno de sus espacios («Mis avisos»). */
export function fetchNotificationPrefs(): Promise<ItemList<NotificationPref>> {
  return request("GET", "/account/notifications");
}

/** Activa o desactiva un aviso en un espacio y fija sus días de anticipación. */
export function setNotificationPref(
  spaceId: string,
  kind: NoticeKind,
  enabled: boolean,
  daysBefore: number[],
): Promise<NotificationPref> {
  return request(
    "PUT",
    `/account/notifications/${encodeURIComponent(spaceId)}/${encodeURIComponent(kind)}`,
    { enabled, days_before: daysBefore },
  );
}

// --- Panel de administración -------------------------------------------------------------

/** Una página de clientes. */
export function listClients(filter: ClientFilter, cursor: string): Promise<Page<Client>> {
  return request("GET", `/admin/clients${queryString({ ...filter, cursor })}`);
}

/** Da de alta un cliente con su titular, que recibe la invitación por correo. */
export function createClient(input: ClientInput): Promise<Client> {
  return request("POST", "/admin/clients", input);
}

/** Un cliente con sus usuarios. */
export function fetchClient(id: string): Promise<ClientDetail> {
  return request("GET", `/admin/clients/${encodeURIComponent(id)}`);
}

/** Cambia el nombre, el límite de usuarios o la zona horaria de un cliente. */
export function updateClient(id: string, changes: ClientUpdate): Promise<Client> {
  return request("PATCH", `/admin/clients/${encodeURIComponent(id)}`, changes);
}

/** Suspende un cliente: sus usuarios dejan de poder entrar. */
export function suspendClient(id: string): Promise<Client> {
  return request("POST", `/admin/clients/${encodeURIComponent(id)}/suspend`);
}

/** Reactiva un cliente suspendido. */
export function reactivateClient(id: string): Promise<Client> {
  return request("POST", `/admin/clients/${encodeURIComponent(id)}/reactivate`);
}

/** Una página de usuarios de toda la plataforma. */
export function listUsers(filter: UserFilter, cursor: string): Promise<Page<AdminUser>> {
  return request("GET", `/admin/users${queryString({ ...filter, cursor })}`);
}

/**
 * Ejecuta una operación del panel sobre un usuario y devuelve cómo quedó. Al reenviar una
 * invitación sin servidor de correo trae también el enlace (D-049).
 */
export function runUserAction(id: string, action: UserAction): Promise<UserActionResult> {
  return request("POST", `/admin/users/${encodeURIComponent(id)}/${action}`);
}

/** Una página de la bitácora de plataforma, de lo más reciente a lo más antiguo. */
export function listAudit(filter: AuditFilter, cursor: string): Promise<Page<AuditItem>> {
  return request("GET", `/admin/audit${queryString({ ...filter, cursor })}`);
}

// --- Configuración del cliente (su titular) ----------------------------------------------

/** El cliente de la sesión con sus usuarios. Solo para su titular. */
export function fetchOwnClient(): Promise<OwnClient> {
  return request("GET", "/client");
}

/** Exige, o deja de exigir, la verificación en dos pasos a todos los usuarios del cliente. */
export function setRequireTwoFactor(required: boolean): Promise<OwnClient> {
  return request("PATCH", "/client", { require_2fa: required });
}

/** Invita a un usuario adicional al cliente. Recibe la invitación por correo. */
export function inviteClientUser(name: string, email: string): Promise<ClientUser> {
  return request("POST", "/client/users", { name, email });
}

/**
 * Ejecuta una operación del titular sobre un usuario de su cliente. No devuelve al usuario:
 * después de cancelar una invitación ya no existe, y la pantalla vuelve a leer el cliente.
 */
export async function runClientUserAction(id: string, action: ClientUserAction): Promise<void> {
  await request<unknown>("POST", `/client/users/${segment(id)}/${action}`);
}

/** Todos los espacios del cliente, archivados incluidos. */
export function listClientSpaces(): Promise<ItemList<ClientSpace>> {
  return request("GET", "/client/spaces");
}

/** Crea un espacio en el cliente. */
export function createSpace(input: SpaceInput): Promise<Space> {
  return request("POST", "/client/spaces", input);
}

/** Cambia el nombre de un espacio. */
export function renameSpace(id: string, name: string): Promise<Space> {
  return request("PATCH", `/client/spaces/${segment(id)}`, { name });
}

/** Archiva un espacio: deja de usarse, sin borrar nada. */
export function archiveSpace(id: string): Promise<Space> {
  return request("POST", `/client/spaces/${segment(id)}/archive`);
}

/** Restaura un espacio archivado. */
export function restoreSpace(id: string): Promise<Space> {
  return request("POST", `/client/spaces/${segment(id)}/restore`);
}

// --- Espacios ----------------------------------------------------------------------------

/** Los espacios donde el usuario tiene rol y el último que usó. */
export function fetchSpaces(): Promise<SpaceOverview> {
  return request("GET", "/spaces");
}

/** Avisa al servidor qué espacio está usando el usuario, para abrirle ese la siguiente vez. */
export function selectSpace(id: string): Promise<void> {
  return request("POST", `/spaces/${segment(id)}/select`);
}

/** Cambia la zona horaria de un espacio. */
export function setSpaceTimezone(id: string, timezone: string): Promise<Space> {
  return request("PATCH", `/spaces/${segment(id)}`, { timezone });
}

/** Miembros de un espacio y los usuarios del cliente que todavía no tienen rol en él. */
export function listMembers(spaceId: string): Promise<MemberList> {
  return request("GET", `/spaces/${segment(spaceId)}/members`);
}

/** Da a un usuario un rol en el espacio, o le cambia el que tiene. */
export function setMember(
  spaceId: string,
  userId: string,
  input: MemberInput,
): Promise<SpaceMember> {
  return request("PUT", `/spaces/${segment(spaceId)}/members/${segment(userId)}`, input);
}

/** Le quita a un usuario su rol en el espacio. */
export function removeMember(spaceId: string, userId: string): Promise<void> {
  return request("DELETE", `/spaces/${segment(spaceId)}/members/${segment(userId)}`);
}

/** Personas de un espacio, archivadas incluidas, y los colores que se pueden elegir. */
export function listPeople(spaceId: string): Promise<PeopleList> {
  return request("GET", `/spaces/${segment(spaceId)}/people`);
}

/** Crea una persona en el espacio. */
export function createPerson(spaceId: string, input: PersonInput): Promise<Person> {
  return request("POST", `/spaces/${segment(spaceId)}/people`, input);
}

/** Cambia el nombre, el color o el usuario ligado de una persona. */
export function updatePerson(
  spaceId: string,
  personId: string,
  changes: PersonUpdate,
): Promise<Person> {
  return request("PATCH", `/spaces/${segment(spaceId)}/people/${segment(personId)}`, changes);
}

/** Archiva una persona: deja de ofrecerse, sin borrar nada. */
export function archivePerson(spaceId: string, personId: string): Promise<Person> {
  return request("POST", `/spaces/${segment(spaceId)}/people/${segment(personId)}/archive`);
}

/** Restaura una persona archivada. */
export function restorePerson(spaceId: string, personId: string): Promise<Person> {
  return request("POST", `/spaces/${segment(spaceId)}/people/${segment(personId)}/restore`);
}

/** Una página de la bitácora de un espacio, de lo más reciente a lo más antiguo. */
export function listSpaceAudit(
  spaceId: string,
  filter: SpaceAuditFilter,
  cursor: string,
): Promise<Page<AuditItem>> {
  return request("GET", `/spaces/${segment(spaceId)}/audit${queryString({ ...filter, cursor })}`);
}

/** La cola de correo en un estado, con los totales y la forma de entregar el correo. */
export function fetchOutbox(status: OutboxStatus): Promise<Outbox> {
  return request("GET", `/admin/outbox${queryString({ status })}`);
}

/** Vuelve a poner en la cola un correo fallido que sigue vigente. */
export function retryMail(id: string): Promise<OutboxItem> {
  return request("POST", `/admin/outbox/${encodeURIComponent(id)}/retry`);
}

/** Estado del sistema: versión, esquema, correo, herramientas, disco y último respaldo. */
export function fetchSystemStatus(): Promise<SystemStatus> {
  return request("GET", "/admin/system");
}
