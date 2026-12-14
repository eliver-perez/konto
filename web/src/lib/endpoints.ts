// Una función por cada operación de la API. Las pantallas llaman a estas funciones y nunca
// arman las rutas a mano. El contrato está en internal/httpapi/server.go.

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
  ClientUpdate,
  ItemList,
  LinkInfo,
  LinkKind,
  Page,
  RecoveryCodes,
  SessionInfo,
  SessionState,
  TrustedDevice,
  TwoFactorSetupData,
  UserAction,
  UserFilter,
} from "./types";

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

/** Inicia la activación de la verificación en dos pasos. */
export function beginTwoFactorSetup(password: string): Promise<TwoFactorSetupData> {
  return request("POST", "/account/2fa/setup", { password });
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

/** Ejecuta una operación del panel sobre un usuario y devuelve cómo quedó. */
export function runUserAction(id: string, action: UserAction): Promise<AdminUser> {
  return request("POST", `/admin/users/${encodeURIComponent(id)}/${action}`);
}

/** Una página de la bitácora de plataforma, de lo más reciente a lo más antiguo. */
export function listAudit(filter: AuditFilter, cursor: string): Promise<Page<AuditItem>> {
  return request("GET", `/admin/audit${queryString({ ...filter, cursor })}`);
}
