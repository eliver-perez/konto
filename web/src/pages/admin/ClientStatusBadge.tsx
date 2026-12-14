import { Badge } from "../../components/Badge";
import { CLIENT_STATUS_LABELS } from "../../lib/labels";
import type { ClientStatus } from "../../lib/types";

/** Propiedades de ClientStatusBadge. */
interface ClientStatusBadgeProps {
  status: ClientStatus;
}

/** Etiqueta con el estado de un cliente: activo o suspendido. */
export function ClientStatusBadge({ status }: ClientStatusBadgeProps) {
  return (
    <Badge tone={status === "active" ? "positive" : "negative"}>
      {CLIENT_STATUS_LABELS[status] ?? status}
    </Badge>
  );
}
