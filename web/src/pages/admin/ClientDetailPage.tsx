import { useCallback, useState } from "react";
import { Link, useParams } from "react-router";

import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDateTime } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import type { AdminUser, Client } from "../../lib/types";
import { ClientEditDialog } from "./ClientEditDialog";
import { ClientStatusBadge } from "./ClientStatusBadge";
import { UserDialog } from "./UserDialog";
import { UsersTable } from "./UsersTable";

/** Diálogo abierto en la pantalla. */
type OpenDialog = "edit" | "status" | null;

/**
 * Detalle de un cliente en el panel: sus datos, sus usuarios con su último acceso, y las
 * operaciones de editar, suspender y reactivar. No muestra datos financieros.
 */
export function ClientDetailPage() {
  const { id = "" } = useParams();
  const load = useCallback(() => endpoints.fetchClient(id), [id]);
  const detail = useLoad(load);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [managed, setManaged] = useState<AdminUser | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const status = useSubmit();

  /** Cierra el diálogo abierto, avisa del resultado y vuelve a leer el cliente. */
  const handleChanged = (text: string) => {
    setDialog(null);
    setMessage(text);
    detail.reload();
  };

  /** Suspende o reactiva al cliente, según su estado actual. */
  const handleStatus = (client: Client) => {
    void status.run(async () => {
      if (client.status === "active") {
        await endpoints.suspendClient(client.id);
        handleChanged("El cliente quedó suspendido.");
      } else {
        await endpoints.reactivateClient(client.id);
        handleChanged("El cliente quedó reactivado.");
      }
    });
  };

  /** Sustituye en la lista al usuario que cambió, sin volver a pedir todo el cliente. */
  const handleUserChanged = (user: AdminUser) => {
    if (detail.data !== null) {
      detail.replace({
        ...detail.data,
        users: detail.data.users.map((existing) => (existing.id === user.id ? user : existing)),
      });
    }
  };

  const back = <Link to="/admin/clientes">← Todos los clientes</Link>;
  if (detail.data === null) {
    return (
      <div className="stack">
        <p>{back}</p>
        {detail.error !== null ? (
          <ErrorState
            message={detail.error.message}
            onRetry={detail.reload}
          />
        ) : (
          <Loading />
        )}
      </div>
    );
  }

  const { client, users } = detail.data;
  const suspending = client.status === "active";
  return (
    <div className="stack stack--loose">
      <p>{back}</p>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {detail.error !== null && (
        <ErrorState
          message={detail.error.message}
          onRetry={detail.reload}
        />
      )}
      <Card
        title={client.name}
        actions={
          <div className="cluster">
            <Button
              variant="secondary"
              small
              onClick={() => setDialog("edit")}
            >
              Editar
            </Button>
            <Button
              variant={suspending ? "danger" : "primary"}
              small
              onClick={() => {
                status.clear();
                setDialog("status");
              }}
            >
              {suspending ? "Suspender" : "Reactivar"}
            </Button>
          </div>
        }
      >
        <dl className="details">
          <dt>Estado</dt>
          <dd>
            <ClientStatusBadge status={client.status} />
          </dd>
          <dt>Titular</dt>
          <dd>
            {client.owner_name} · {client.owner_email}
          </dd>
          <dt>Usuarios</dt>
          <dd>{client.user_count}</dd>
          <dt>Adicionales permitidos</dt>
          <dd>{client.max_extra_users}</dd>
          <dt>Zona horaria</dt>
          <dd>{client.timezone}</dd>
          <dt>Alta</dt>
          <dd>{formatDateTime(client.created_at)}</dd>
        </dl>
      </Card>
      <Card title="Usuarios">
        <UsersTable
          users={users}
          showClient={false}
          empty="Este cliente no tiene usuarios."
          onManage={setManaged}
        />
      </Card>
      {dialog === "edit" && (
        <ClientEditDialog
          client={client}
          onClose={() => setDialog(null)}
          onSaved={() => handleChanged("Los cambios quedaron guardados.")}
        />
      )}
      {dialog === "status" && (
        <ConfirmDialog
          title={suspending ? `Suspender a ${client.name}` : `Reactivar a ${client.name}`}
          confirmLabel={suspending ? "Suspender" : "Reactivar"}
          danger={suspending}
          busy={status.busy}
          error={status.error?.message}
          onConfirm={() => handleStatus(client)}
          onCancel={() => setDialog(null)}
        >
          {suspending
            ? "Sus usuarios no podrán entrar mientras esté suspendido y se cerrarán sus sesiones abiertas. No se borra ningún dato."
            : "Sus usuarios podrán volver a entrar con su contraseña."}
        </ConfirmDialog>
      )}
      {managed !== null && (
        <UserDialog
          user={managed}
          onClose={() => setManaged(null)}
          onChanged={handleUserChanged}
        />
      )}
    </div>
  );
}
