// Operaciones del titular sobre los usuarios de su cliente (sección 6.3): cuándo se ofrecen,
// qué se le explica antes de confirmar y qué se le dice al terminar.

import type { ClientUser, ClientUserAction } from "../../lib/types";

/** Descripción de una operación sobre un usuario del cliente. */
export interface ClientUserActionSpec {
  /** Operación de la API. */
  action: ClientUserAction;
  /** Texto del botón. */
  label: string;
  /** Explicación de lo que va a pasar, para confirmar. */
  explanation: string;
  /** Mensaje al terminar bien. */
  done: string;
  /** La operación quita acceso: el botón de confirmar va en rojo. */
  danger?: boolean;
  /** Texto del botón que cierra la confirmación sin hacer nada, si no es «Cancelar». */
  dismissLabel?: string;
  /** Dice si la operación aplica al usuario en su estado actual. */
  available: (user: ClientUser) => boolean;
}

/** Operaciones, en el orden en que se ofrecen. Ninguna aplica al propio titular. */
const CLIENT_USER_ACTIONS: ReadonlyArray<ClientUserActionSpec> = [
  {
    action: "resend-invitation",
    label: "Reenviar invitación",
    explanation:
      "Se le enviará por correo un enlace nuevo para definir su contraseña, válido 48 horas. El enlace anterior dejará de servir.",
    done: "Se envió una invitación nueva.",
    available: (user) => user.status === "invited",
  },
  {
    action: "cancel-invitation",
    label: "Cancelar invitación",
    explanation:
      "El enlace que recibió dejará de servir, su lugar en el límite de usuarios quedará libre y su correo se podrá invitar de nuevo. Si le habías dado roles en algún espacio, se quitan; su persona se conserva. El envío sigue contando para el tope de invitaciones del día.",
    done: "La invitación quedó cancelada.",
    danger: true,
    dismissLabel: "Conservarla",
    available: (user) => user.status === "invited",
  },
  {
    action: "revoke",
    label: "Revocar acceso",
    explanation:
      "No podrá entrar a Konto: se cerrarán sus sesiones en este momento y se olvidarán sus dispositivos recordados. Lo que haya capturado y sus roles en los espacios se conservan, por si después le restauras el acceso.",
    done: "El acceso quedó revocado y sus sesiones se cerraron.",
    danger: true,
    // A quien todavía no acepta su invitación se le cancela, que además libera su correo (D-036).
    available: (user) => user.status === "active",
  },
  {
    action: "restore",
    label: "Restaurar acceso",
    explanation:
      "Podrá entrar de nuevo, con los roles que tenía en los espacios. Si nunca aceptó su invitación, se le enviará una nueva. Vuelve a contar para el límite de usuarios de tu cliente.",
    done: "El acceso quedó restaurado.",
    // A quien desactivó el administrador de Konto solo lo reactiva él (D-035).
    available: (user) => user.status === "disabled" && user.revoked_by_owner,
  },
];

/** Devuelve las operaciones que el titular puede hacer sobre un usuario de su cliente. */
export function availableClientUserActions(user: ClientUser): ClientUserActionSpec[] {
  if (user.is_client_owner) {
    return [];
  }
  return CLIENT_USER_ACTIONS.filter((spec) => spec.available(user));
}
