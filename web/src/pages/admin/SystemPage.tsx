import { Link } from "react-router";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import { formatDateTime } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import { formatBytes, formatCount } from "../../lib/format";
import { ENV_LABELS } from "../../lib/labels";
import type { SystemStatus } from "../../lib/types";
import { ImportQueueCard } from "./ImportQueueCard";
import { MailDeliveryNotice } from "./MailDeliveryNotice";
import { SystemToolsList } from "./SystemToolsList";

/** Por debajo de esta fracción de espacio libre se avisa. */
const LOW_DISK_FRACTION = 0.1;

/** Describe cómo se entrega el correo. */
function deliveryText(mail: SystemStatus["mail"]): string {
  switch (mail.delivery) {
    case "smtp":
      return `Por SMTP (${mail.server})`;
    case "folder":
      return "En la carpeta de desarrollo";
    default:
      return "Sin servidor de correo";
  }
}

/**
 * Estado del sistema (sección 16, paso 7 del prompt de la etapa 4): versión del binario,
 * última migración, entorno, correo, herramientas para leer PDF, cola de importaciones de
 * estados de cuenta (etapa 6), espacio libre en la carpeta de datos y último respaldo correcto.
 * No muestra datos financieros ni secretos.
 */
export function SystemPage() {
  const status = useLoad(endpoints.fetchSystemStatus);

  if (status.data === null) {
    return status.error !== null ? (
      <ErrorState
        message={status.error.message}
        onRetry={status.reload}
      />
    ) : (
      <Loading />
    );
  }
  const { schema, mail, disk, backup } = status.data;
  const lowDisk = disk.total_bytes > 0 && disk.free_bytes / disk.total_bytes < LOW_DISK_FRACTION;
  return (
    <div className="stack stack--loose">
      <div className="cluster">
        <p className="small">Revisado el {formatDateTime(status.data.checked_at)}.</p>
        <Button
          variant="secondary"
          small
          busy={status.loading}
          onClick={status.reload}
        >
          Actualizar
        </Button>
      </div>
      <Card title="Konto">
        <dl className="details">
          <dt>Versión</dt>
          <dd>{status.data.version}</dd>
          <dt>Entorno</dt>
          <dd>{ENV_LABELS[status.data.env]}</dd>
          <dt>Última migración</dt>
          <dd>
            {schema.version} · {schema.name}
            {schema.applied_at !== null && ` · aplicada el ${formatDateTime(schema.applied_at)}`}
          </dd>
          {schema.version !== schema.expected && (
            <>
              <dt>Migración esperada</dt>
              <dd>
                <Badge tone="negative">{schema.expected}</Badge>
              </dd>
            </>
          )}
        </dl>
      </Card>
      <Card
        title="Correo"
        actions={<Link to="/admin/correo">Ver la cola</Link>}
      >
        <div className="stack">
          <MailDeliveryNotice delivery={mail.delivery} />
          <dl className="details">
            <dt>Entrega</dt>
            <dd>{deliveryText(mail)}</dd>
            <dt>Pendientes</dt>
            <dd>
              {formatCount(mail.pending)}
              {mail.oldest_pending !== null &&
                ` · el más antiguo desde el ${formatDateTime(mail.oldest_pending)}`}
            </dd>
            <dt>Fallidos</dt>
            <dd>{formatCount(mail.failed)}</dd>
          </dl>
        </div>
      </Card>
      <Card title="Herramientas para leer PDF">
        <SystemToolsList tools={status.data.tools} />
      </Card>
      <ImportQueueCard
        queue={status.data.imports}
        missingTools={status.data.tools.some((tool) => !tool.found)}
      />
      <Card title="Disco">
        <div className="stack">
          {lowDisk && (
            <Notice tone="warning">Queda menos del 10 % libre en la carpeta de datos.</Notice>
          )}
          <dl className="details">
            <dt>Carpeta de datos</dt>
            <dd>{disk.path || "Sin configurar"}</dd>
            <dt>Espacio libre</dt>
            <dd>
              {disk.problem !== ""
                ? disk.problem
                : `${formatBytes(disk.free_bytes)} de ${formatBytes(disk.total_bytes)}`}
            </dd>
          </dl>
        </div>
      </Card>
      <Card title="Respaldo">
        {backup.found && backup.finished_at !== null ? (
          <div className="stack">
            {backup.stale && (
              <Notice tone="warning">
                El último respaldo correcto tiene más de 26 horas: revisa el temporizador del
                respaldo en el servidor.
              </Notice>
            )}
            {!backup.encrypted && (
              <Notice tone="warning">
                El último respaldo no está cifrado: es de una versión anterior. Corre uno nuevo con
                la versión actual del script de respaldo.
              </Notice>
            )}
            <dl className="details">
              <dt>Último respaldo correcto</dt>
              <dd>{formatDateTime(backup.finished_at)}</dd>
              <dt>Archivo de la base</dt>
              <dd>
                {backup.dump} · {formatBytes(backup.dump_bytes)}
              </dd>
              <dt>Cifrado</dt>
              <dd>{backup.encrypted ? "Cifrado con age" : "Sin cifrar"}</dd>
            </dl>
          </div>
        ) : (
          <Notice tone="warning">{backup.problem}</Notice>
        )}
      </Card>
    </div>
  );
}
