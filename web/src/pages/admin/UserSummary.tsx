import { formatDateTime } from "../../lib/dates";
import type { AdminUser } from "../../lib/types";
import { UserStatusBadges } from "./UserStatusBadges";

/** Propiedades de UserSummary. */
interface UserSummaryProps {
  user: AdminUser;
}

/**
 * Situación de un usuario para el panel: de quién es la cuenta y cómo está su acceso. No
 * incluye ningún dato financiero.
 */
export function UserSummary({ user }: UserSummaryProps) {
  return (
    <dl className="details">
      <dt>Correo</dt>
      <dd>{user.email}</dd>
      <dt>Cliente</dt>
      <dd>{user.client_name}</dd>
      <dt>Estado</dt>
      <dd>
        <UserStatusBadges user={user} />
      </dd>
      <dt>Dos pasos</dt>
      <dd>{user.two_factor_enabled ? "Activada" : "No activada"}</dd>
      <dt>Último acceso</dt>
      <dd>{user.last_login_at === null ? "Nunca" : formatDateTime(user.last_login_at)}</dd>
      <dt>Sesiones abiertas</dt>
      <dd>{user.active_sessions}</dd>
      {user.locked && (
        <>
          <dt>Bloqueada hasta</dt>
          <dd>{formatDateTime(user.locked_until)}</dd>
        </>
      )}
      {user.status === "invited" && (
        <>
          <dt>Invitación</dt>
          <dd>
            {user.invitation_expires_at === null
              ? "Sin enlace vigente: hay que reenviarla."
              : `Vence el ${formatDateTime(user.invitation_expires_at)}`}
          </dd>
        </>
      )}
      <dt>Alta</dt>
      <dd>{formatDateTime(user.created_at)}</dd>
    </dl>
  );
}
