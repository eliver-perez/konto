// Operaciones del panel sobre un usuario (sección 16): cuándo se ofrecen, qué se le
// explica al superadministrador antes de confirmar y qué se le dice al terminar.

import type { AdminUser, UserAction } from "../../lib/types";

/** Descripción de una operación sobre un usuario. */
export interface UserActionSpec {
  /** Operación de la API. */
  action: UserAction;
  /** Texto del botón. */
  label: string;
  /** Explicación de lo que va a pasar, para confirmar. */
  explanation: string;
  /** Mensaje al terminar bien. */
  done: string;
  /** La operación quita acceso o protección: el botón de confirmar va en rojo. */
  danger?: boolean;
  /** Dice si la operación aplica al usuario en su estado actual. */
  available: (user: AdminUser) => boolean;
}

/** Operaciones, en el orden en que se ofrecen. */
const USER_ACTIONS: ReadonlyArray<UserActionSpec> = [
  {
    action: "resend-invitation",
    label: "Reenviar invitación",
    explanation:
      "Se le enviará por correo un enlace nuevo para definir su contraseña. Si no hay servidor de correo configurado, el enlace se mostrará aquí una sola vez para que lo copies. El enlace anterior dejará de servir.",
    done: "Se envió una invitación nueva.",
    available: (user) => user.status === "invited",
  },
  {
    action: "unlock",
    label: "Desbloquear",
    explanation:
      "Su cuenta está bloqueada por intentos fallidos. Al desbloquearla podrá intentar entrar de nuevo sin esperar, y se le avisará por correo.",
    done: "La cuenta quedó desbloqueada.",
    available: (user) => user.locked,
  },
  {
    action: "revoke-sessions",
    label: "Cerrar sesiones",
    explanation:
      "Se cerrarán todas sus sesiones y se olvidarán sus dispositivos recordados. Tendrá que volver a entrar con su contraseña y, si la tiene, su código de dos pasos.",
    done: "Se cerraron sus sesiones.",
    available: (user) => user.status === "active",
  },
  {
    action: "reset-2fa",
    label: "Restablecer dos pasos",
    explanation:
      "Se quitará su verificación en dos pasos y se cerrarán sus sesiones. Úsalo solo si perdió su teléfono y sus códigos de recuperación, y confirma antes que de verdad es esa persona. Se le avisará por correo.",
    done: "Se restableció su verificación en dos pasos.",
    danger: true,
    available: (user) => user.two_factor_enabled,
  },
  {
    action: "disable",
    label: "Desactivar",
    explanation:
      "No podrá entrar hasta que se reactive desde este panel: el titular de su cliente no podrá restaurarle el acceso. Se cerrarán sus sesiones y se anularán sus enlaces pendientes. No se borra ningún dato.",
    done: "El usuario quedó desactivado.",
    danger: true,
    // A quien su titular le revocó el acceso también se le puede desactivar: así la decisión
    // pasa a la plataforma y su titular ya no puede restaurarlo (D-035).
    available: (user) => user.status !== "disabled" || user.revoked_by_owner,
  },
  {
    action: "enable",
    label: "Reactivar",
    explanation:
      "Podrá entrar de nuevo. Si nunca aceptó su invitación, habrá que reenviársela. Si es un usuario adicional, vuelve a contar para el límite de su cliente.",
    done: "El usuario quedó reactivado.",
    available: (user) => user.status === "disabled",
  },
];

/** Devuelve las operaciones que aplican a un usuario en su estado actual. */
export function availableUserActions(user: AdminUser): UserActionSpec[] {
  return USER_ACTIONS.filter((spec) => spec.available(user));
}
