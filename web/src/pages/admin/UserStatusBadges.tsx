import { Badge, type BadgeTone } from "../../components/Badge";
import { USER_STATUS_LABELS } from "../../lib/labels";
import type { AdminUser, UserStatus } from "../../lib/types";

/** Tono de la etiqueta de cada estado. */
const STATUS_TONES: Record<UserStatus, BadgeTone> = {
  invited: "warning",
  active: "positive",
  disabled: "negative",
};

/** Propiedades de UserStatusBadges. */
interface UserStatusBadgesProps {
  user: AdminUser;
}

/**
 * Etiquetas que describen a un usuario en el panel: su estado (y, si está desactivado, si fue
 * su titular quien le revocó el acceso), si está bloqueado por intentos fallidos y si es
 * superadministrador o titular de su cliente.
 */
export function UserStatusBadges({ user }: UserStatusBadgesProps) {
  return (
    <span className="cluster cluster--tight">
      <Badge tone={STATUS_TONES[user.status] ?? "neutral"}>
        {USER_STATUS_LABELS[user.status] ?? user.status}
      </Badge>
      {user.status === "disabled" && user.revoked_by_owner && (
        <Badge>Revocado por su titular</Badge>
      )}
      {user.locked && <Badge tone="negative">Bloqueado</Badge>}
      {user.is_superadmin && <Badge>Superadministrador</Badge>}
      {user.is_client_owner && !user.is_superadmin && <Badge>Titular</Badge>}
    </span>
  );
}
