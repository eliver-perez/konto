// Datos sintéticos para las pruebas del frontend. Ninguno es real.

import type {
  AdminUser,
  Client,
  ClientUser,
  OwnClient,
  Person,
  SessionState,
  SessionUser,
  Space,
  SpaceMember,
  SpaceOverview,
} from "../lib/types";

/** Navegador sin sesión. */
export const NO_SESSION: SessionState = {
  authenticated: false,
  pending_two_factor: false,
  must_enable_two_factor: false,
  csrf_token: "",
  user: null,
  client: null,
};

/** Sesión a medias: la contraseña ya se aceptó y falta el código de dos pasos. */
export const PENDING_SESSION: SessionState = {
  ...NO_SESSION,
  pending_two_factor: true,
  csrf_token: "csrf-pendiente",
};

/** Usuaria de ejemplo: titular de un cliente, sin verificación en dos pasos. */
const OWNER: SessionUser = {
  id: "u-ana",
  email: "ana@ejemplo.test",
  name: "Ana Ejemplo",
  is_superadmin: false,
  is_client_owner: true,
  two_factor_enabled: false,
  two_factor_required: false,
};

/** Arma una sesión completa. Por omisión es la de la titular de ejemplo. */
export function sessionOf(
  user: Partial<SessionUser> = {},
  state: Partial<SessionState> = {},
): SessionState {
  return {
    authenticated: true,
    pending_two_factor: false,
    must_enable_two_factor: false,
    csrf_token: "csrf-sesion",
    user: { ...OWNER, ...user },
    client: { id: "c-ejemplo", name: "Familia Ejemplo", timezone: "America/Monterrey" },
    ...state,
  };
}

/** Sesión de un superadministrador con la verificación en dos pasos activa. */
export const SUPERADMIN_SESSION: SessionState = sessionOf({
  id: "u-admin",
  email: "admin@ejemplo.test",
  name: "Admin Ejemplo",
  is_superadmin: true,
  two_factor_enabled: true,
  two_factor_required: true,
});

/** Arma un cliente del panel. */
export function clientOf(changes: Partial<Client> = {}): Client {
  return {
    id: "c-ejemplo",
    name: "Familia Ejemplo",
    status: "active",
    max_extra_users: 2,
    require_2fa: false,
    timezone: "America/Monterrey",
    created_at: "2026-12-01T18:00:00Z",
    owner_id: "u-ana",
    owner_name: "Ana Ejemplo",
    owner_email: "ana@ejemplo.test",
    owner_status: "active",
    user_count: 1,
    ...changes,
  };
}

/** Arma un usuario del panel. */
export function adminUserOf(changes: Partial<AdminUser> = {}): AdminUser {
  return {
    id: "u-ana",
    client_id: "c-ejemplo",
    client_name: "Familia Ejemplo",
    email: "ana@ejemplo.test",
    name: "Ana Ejemplo",
    status: "active",
    is_superadmin: false,
    is_client_owner: true,
    two_factor_enabled: false,
    revoked_by_owner: false,
    locked: false,
    locked_until: null,
    last_login_at: "2026-12-09T20:05:00Z",
    created_at: "2026-12-01T18:00:00Z",
    active_sessions: 1,
    invitation_expires_at: null,
    ...changes,
  };
}

/** Arma un espacio. Por omisión es «Casa», con la titular de ejemplo como Titular. */
export function spaceOf(changes: Partial<Space> = {}): Space {
  return {
    id: "e-casa",
    name: "Casa",
    timezone: "America/Monterrey",
    base_currency: "MXN",
    role: "owner",
    archived_at: null,
    ...changes,
  };
}

/** Arma la respuesta de GET /spaces: los espacios del usuario y el último que usó. */
export function overviewOf(spaces: Space[], lastSpaceId = ""): SpaceOverview {
  return { spaces, last_space_id: lastSpaceId };
}

/** Arma un usuario del cliente como lo ve su titular. Por omisión es un adicional activo. */
export function clientUserOf(changes: Partial<ClientUser> = {}): ClientUser {
  return {
    id: "u-luis",
    name: "Luis Ejemplo",
    email: "luis@ejemplo.test",
    status: "active",
    is_client_owner: false,
    two_factor_enabled: false,
    created_at: "2026-12-02T18:00:00Z",
    revoked_by_owner: false,
    invitation_expires_at: null,
    ...changes,
  };
}

/** Arma el cliente de la sesión con sus usuarios: la titular y un adicional. */
export function ownClientOf(changes: Partial<OwnClient> = {}): OwnClient {
  return {
    id: "c-ejemplo",
    name: "Familia Ejemplo",
    timezone: "America/Monterrey",
    require_2fa: false,
    max_extra_users: 2,
    extra_users: 1,
    users: [
      clientUserOf({
        id: "u-ana",
        name: "Ana Ejemplo",
        email: "ana@ejemplo.test",
        is_client_owner: true,
      }),
      clientUserOf(),
    ],
    ...changes,
  };
}

/** Arma un miembro de un espacio. Por omisión es Luis, Editor, con su persona. */
export function memberOf(changes: Partial<SpaceMember> = {}): SpaceMember {
  return {
    user_id: "u-luis",
    name: "Luis Ejemplo",
    email: "luis@ejemplo.test",
    status: "active",
    role: "editor",
    is_client_owner: false,
    person_id: "p-luis",
    person_name: "Luis Ejemplo",
    ...changes,
  };
}

/** Arma una persona de un espacio. Por omisión no tiene usuario ligado. */
export function personOf(changes: Partial<Person> = {}): Person {
  return {
    id: "p-sofia",
    name: "Sofía",
    color: "green",
    user_id: "",
    user_name: "",
    archived_at: null,
    ...changes,
  };
}
