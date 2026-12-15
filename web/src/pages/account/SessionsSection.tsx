import { useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ErrorState } from "../../components/ErrorState";
import { FormError } from "../../components/FormError";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDateTime } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import type { SessionInfo } from "../../lib/types";

/**
 * Sesiones abiertas del usuario: en qué dispositivos tiene iniciada la sesión. Puede cerrar
 * una en particular o todas menos la de este navegador.
 */
export function SessionsSection() {
  const sessions = useLoad(endpoints.fetchSessions);
  const submit = useSubmit();
  const [message, setMessage] = useState<string | null>(null);

  /** Cierra una sesión de otro dispositivo. */
  const handleRevoke = (session: SessionInfo) => {
    setMessage(null);
    void submit.run(async () => {
      await endpoints.revokeSession(session.id);
      setMessage("La sesión se cerró.");
      sessions.reload();
    });
  };

  /** Cierra todas las sesiones menos esta. */
  const handleRevokeOthers = () => {
    setMessage(null);
    void submit.run(async () => {
      const result = await endpoints.revokeOtherSessions();
      setMessage(
        result.closed === 1 ? "Se cerró 1 sesión." : `Se cerraron ${result.closed} sesiones.`,
      );
      sessions.reload();
    });
  };

  const columns: Column<SessionInfo>[] = [
    {
      key: "device",
      header: "Dispositivo",
      render: (session) => (
        <div className="stack stack--tight">
          <span className="table__primary">{session.device}</span>
          {session.current && (
            <span>
              <Badge tone="positive">Esta sesión</Badge>
            </span>
          )}
        </div>
      ),
    },
    { key: "ip", header: "Dirección IP", render: (session) => session.ip },
    {
      key: "created",
      header: "Inicio",
      render: (session) => formatDateTime(session.created_at),
    },
    {
      key: "seen",
      header: "Última actividad",
      render: (session) => formatDateTime(session.last_seen_at),
    },
    {
      key: "actions",
      card: "actions",
      header: "Acciones",
      align: "right",
      render: (session) =>
        session.current ? null : (
          <Button
            variant="secondary"
            small
            disabled={submit.busy}
            onClick={() => handleRevoke(session)}
          >
            Cerrar
          </Button>
        ),
    },
  ];

  const items = sessions.data?.items ?? null;
  const hasOthers = items !== null && items.some((session) => !session.current);
  return (
    <Card
      title="Sesiones abiertas"
      actions={
        hasOthers && (
          <Button
            variant="secondary"
            small
            disabled={submit.busy}
            onClick={handleRevokeOthers}
          >
            Cerrar las demás sesiones
          </Button>
        )
      }
    >
      {message !== null && <Notice tone="success">{message}</Notice>}
      <FormError error={submit.error} />
      {items === null && sessions.loading && <Loading />}
      {sessions.error !== null && (
        <ErrorState
          message={sessions.error.message}
          onRetry={sessions.reload}
        />
      )}
      {items !== null && (
        <DataList
          caption="Sesiones abiertas"
          columns={columns}
          rows={items}
          rowKey={(session) => session.id}
          empty="No hay sesiones abiertas."
        />
      )}
    </Card>
  );
}
