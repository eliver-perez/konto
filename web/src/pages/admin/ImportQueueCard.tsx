import { Badge, type BadgeTone } from "../../components/Badge";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import { Notice } from "../../components/Notice";
import type { Column } from "../../components/Table";
import { formatDateTime } from "../../lib/dates";
import { formatCount, NO_VALUE } from "../../lib/format";
import { IMPORT_STATUS_LABELS } from "../../lib/labels";
import type { ImportQueue, ImportQueueItem, ImportStatus } from "../../lib/types";

/** Propiedades de ImportQueueCard. */
interface ImportQueueCardProps {
  queue: ImportQueue;
  /** Faltan herramientas para leer PDF: la cola no avanza bien sin ellas. */
  missingTools: boolean;
}

/** Color de la etiqueta de cada estado que puede aparecer en la cola. */
function statusTone(status: ImportStatus): BadgeTone {
  switch (status) {
    case "failed":
      return "negative";
    case "processing":
      return "warning";
    default:
      return "neutral";
  }
}

/** Momento más relevante de una importación: cuándo terminó, empezó o entró a la cola. */
function lastMoment(item: ImportQueueItem): string {
  if (item.finished_at !== null) {
    return `Terminó el ${formatDateTime(item.finished_at)}`;
  }
  if (item.started_at !== null) {
    return `Empezó el ${formatDateTime(item.started_at)}`;
  }
  return `En cola desde el ${formatDateTime(item.queued_at)}`;
}

/**
 * Cola de importaciones de estados de cuenta en el estado del sistema (paso 10 del prompt de la
 * etapa 6): cuántas hay en cola, en proceso y fallidas recientes, y la lista con el cliente, el
 * estado, los intentos y el motivo del error. Es lo que el superadministrador necesita para
 * saber si el worker avanza; nunca muestra datos del estado de cuenta.
 */
export function ImportQueueCard({ queue, missingTools }: ImportQueueCardProps) {
  const columns: Column<ImportQueueItem>[] = [
    {
      key: "client",
      header: "Cliente",
      card: "title",
      render: (item) => <span className="table__primary">{item.client_name}</span>,
    },
    {
      key: "status",
      header: "Estado",
      card: "aside",
      render: (item) => (
        <Badge tone={statusTone(item.status)}>{IMPORT_STATUS_LABELS[item.status]}</Badge>
      ),
    },
    {
      key: "when",
      header: "Cuándo",
      render: (item) => <span className="small">{lastMoment(item)}</span>,
    },
    {
      key: "attempts",
      header: "Intentos",
      render: (item) => formatCount(item.attempts),
    },
    {
      key: "error",
      header: "Motivo",
      render: (item) => item.error || NO_VALUE,
    },
  ];
  return (
    <Card title="Importaciones de estados de cuenta">
      <div className="stack">
        {missingTools && queue.queued > 0 && (
          <Notice tone="warning">
            Hay importaciones en cola y faltan herramientas para leer PDF: instálalas en el servidor
            para que el worker pueda leerlas.
          </Notice>
        )}
        <dl className="details">
          <dt>En cola</dt>
          <dd>{formatCount(queue.queued)}</dd>
          <dt>Leyendo</dt>
          <dd>{formatCount(queue.processing)}</dd>
          <dt>Fallidas en las últimas 24 horas</dt>
          <dd>{formatCount(queue.failed_recently)}</dd>
        </dl>
        <DataList
          caption="Cola de importaciones"
          columns={columns}
          rows={queue.items}
          rowKey={(item) => item.id}
          empty="No hay importaciones en cola ni fallidas recientes."
        />
      </div>
    </Card>
  );
}
