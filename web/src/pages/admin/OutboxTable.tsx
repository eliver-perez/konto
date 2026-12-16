import { Button } from "../../components/Button";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { formatDateTime } from "../../lib/dates";
import { NO_VALUE } from "../../lib/format";
import { mailKindLabel, OUTBOX_STATUS_LABELS } from "../../lib/labels";
import type { OutboxItem, OutboxStatus } from "../../lib/types";

/** Propiedades de OutboxTable. */
interface OutboxTableProps {
  status: OutboxStatus;
  items: ReadonlyArray<OutboxItem>;
  /** Correo que se está reintentando, para mostrar su botón ocupado. */
  retrying: string | null;
  onRetry: (item: OutboxItem) => void;
}

/** Texto cuando no hay correos en un estado. */
const EMPTY: Record<OutboxStatus, string> = {
  pending: "No hay correos esperando.",
  sent: "No se ha enviado ningún correo en los últimos 30 días.",
  failed: "No hay correos fallidos.",
};

/**
 * Tabla de la cola de correo (paso 6 del prompt de la etapa 4): destinatario, tipo, fechas,
 * intentos y el último error. Nunca muestra el asunto ni el cuerpo, que la API no entrega. En
 * los fallidos que siguen vigentes ofrece «Reintentar».
 */
export function OutboxTable({ status, items, retrying, onRetry }: OutboxTableProps) {
  const columns: Column<OutboxItem>[] = [
    {
      key: "to",
      header: "Destinatario",
      card: "title",
      render: (item) => (
        <div className="stack stack--tight">
          <span className="table__primary">{item.to_email}</span>
          <span className="table__secondary">{mailKindLabel(item.kind)}</span>
        </div>
      ),
    },
    {
      key: "created",
      header: "Encolado",
      render: (item) => <span className="nowrap">{formatDateTime(item.created_at)}</span>,
    },
    {
      key: "when",
      header: status === "pending" ? "Siguiente intento" : status === "sent" ? "Enviado" : "Falló",
      render: (item) => (
        <span className="nowrap">
          {formatDateTime(
            status === "pending"
              ? item.next_attempt_at
              : status === "sent"
                ? item.sent_at
                : item.updated_at,
          )}
        </span>
      ),
    },
  ];
  if (status !== "sent") {
    columns.push({
      key: "expires",
      header: "Vence",
      render: (item) => <span className="nowrap">{formatDateTime(item.expires_at)}</span>,
    });
  }
  columns.push(
    {
      key: "attempts",
      header: "Intentos",
      align: "right",
      render: (item) => <span className="amount">{item.attempts}</span>,
    },
    {
      key: "error",
      header: "Último error",
      render: (item) =>
        item.error === "" ? NO_VALUE : <span className="small">{item.error}</span>,
    },
  );
  if (status === "failed") {
    columns.push({
      key: "actions",
      card: "actions",
      header: "Acciones",
      align: "right",
      render: (item) =>
        item.retryable ? (
          <Button
            variant="secondary"
            small
            busy={retrying === item.id}
            disabled={retrying !== null && retrying !== item.id}
            onClick={() => onRetry(item)}
          >
            Reintentar
          </Button>
        ) : (
          <span className="small">Ya no se puede reintentar</span>
        ),
    });
  }
  return (
    <DataList
      caption={`Correos ${OUTBOX_STATUS_LABELS[status].toLowerCase()}`}
      columns={columns}
      rows={items}
      rowKey={(item) => item.id}
      empty={EMPTY[status]}
    />
  );
}
