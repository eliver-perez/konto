import { useState } from "react";

import { Badge, type BadgeTone } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { Notice } from "../../components/Notice";
import { type Column, Table } from "../../components/Table";
import { useSubmit } from "../../hooks/useSubmit";
import { formatInstantDay } from "../../lib/dates";
import * as endpoints from "../../lib/endpoints";
import type { ClientUser, OwnClient, UserStatus } from "../../lib/types";
import { availableClientUserActions, type ClientUserActionSpec } from "./clientUserActions";
import { InviteUserDialog } from "./InviteUserDialog";

/** Nombre de cada estado como lo ve el titular: él no «desactiva», revoca el acceso. */
const STATUS_LABELS: Record<UserStatus, string> = {
  invited: "Invitado",
  active: "Activo",
  disabled: "Acceso revocado",
};

/** Tono de la etiqueta de cada estado. */
const STATUS_TONES: Record<UserStatus, BadgeTone> = {
  invited: "warning",
  active: "positive",
  disabled: "negative",
};

/** Operación que se está confirmando y sobre quién. */
interface PendingAction {
  spec: ClientUserActionSpec;
  user: ClientUser;
}

/** Propiedades de ClientUsersCard. */
interface ClientUsersCardProps {
  /** El cliente con sus usuarios. */
  client: OwnClient;
  /** Se llama cuando cambió algún usuario: la página vuelve a leer el cliente. */
  onChanged: () => void;
}

/**
 * Nombre del estado de un usuario. Un usuario desactivado puede tener el acceso revocado por
 * el titular o haber sido desactivado por el administrador de Konto, y se nombran distinto
 * porque el titular solo puede deshacer lo primero.
 */
function statusLabel(user: ClientUser): string {
  if (user.status === "disabled" && !user.revoked_by_owner) {
    return "Desactivado por Konto";
  }
  return STATUS_LABELS[user.status] ?? user.status;
}

/**
 * Nota bajo el estado: cuándo vence la invitación de quien todavía no la acepta, o por qué el
 * titular no puede devolverle el acceso a quien desactivó el administrador de Konto.
 */
function statusNote(user: ClientUser): string | null {
  if (user.status === "disabled" && !user.revoked_by_owner) {
    return "Lo desactivó el administrador de Konto: solo él puede reactivarlo.";
  }
  if (user.status !== "invited") {
    return null;
  }
  if (user.invitation_expires_at === null) {
    return "Su invitación venció: reenvíala.";
  }
  return `Su invitación vence el ${formatInstantDay(user.invitation_expires_at)}.`;
}

/**
 * Usuarios del cliente en su configuración (secciones 6.3 y 15.3): quiénes son, en qué
 * estado están y cuántos más caben. El titular invita a los adicionales, les reenvía la
 * invitación, les revoca el acceso y se los restaura.
 */
export function ClientUsersCard({ client, onChanged }: ClientUsersCardProps) {
  const [inviting, setInviting] = useState(false);
  const [pending, setPending] = useState<PendingAction | null>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cierra los diálogos, avisa del resultado y pide leer de nuevo el cliente. */
  const handleDone = (text: string) => {
    setInviting(false);
    setPending(null);
    setMessage(text);
    onChanged();
  };

  /** Ejecuta la operación que se está confirmando. */
  const handleConfirm = ({ spec, user }: PendingAction) => {
    void submit.run(async () => {
      await endpoints.runClientUserAction(user.id, spec.action);
      handleDone(spec.done);
    });
  };

  const columns: ReadonlyArray<Column<ClientUser>> = [
    {
      key: "user",
      header: "Usuario",
      render: (user) => (
        <div className="stack stack--tight table__person">
          <span className="table__primary">{user.name}</span>
          <span className="table__secondary">{user.email}</span>
        </div>
      ),
    },
    {
      key: "status",
      header: "Estado",
      render: (user) => (
        <div className="stack stack--tight">
          <span className="cluster cluster--tight">
            <Badge tone={STATUS_TONES[user.status] ?? "neutral"}>{statusLabel(user)}</Badge>
            {user.is_client_owner && <Badge>Titular</Badge>}
          </span>
          {statusNote(user) !== null && (
            <span className="table__secondary">{statusNote(user)}</span>
          )}
        </div>
      ),
    },
    {
      key: "two_factor",
      header: "Dos pasos",
      render: (user) => (user.two_factor_enabled ? "Activada" : "No"),
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      render: (user) => (
        <span className="cluster cluster--tight cluster--end">
          {availableClientUserActions(user).map((spec) => (
            <Button
              key={spec.action}
              variant={spec.danger ? "danger" : "secondary"}
              small
              onClick={() => {
                submit.clear();
                setPending({ spec, user });
              }}
            >
              {spec.label}
            </Button>
          ))}
        </span>
      ),
    },
  ];

  const full = client.extra_users >= client.max_extra_users;
  return (
    <Card
      title="Usuarios"
      actions={
        <Button
          small
          onClick={() => setInviting(true)}
        >
          Invitar usuario
        </Button>
      }
    >
      {message !== null && <Notice tone="success">{message}</Notice>}
      <p className="muted">
        Usuarios adicionales: {client.extra_users} de {client.max_extra_users}
        {full ? " (límite alcanzado)." : "."} El titular no cuenta, ni quienes tienen el acceso
        revocado o desactivado.
      </p>
      <Table
        caption="Usuarios del cliente"
        columns={columns}
        rows={client.users}
        rowKey={(user) => user.id}
        empty="Tu cliente no tiene usuarios."
      />
      {inviting && (
        <InviteUserDialog
          onClose={() => setInviting(false)}
          onInvited={(user) => handleDone(`Se envió la invitación a ${user.email}.`)}
        />
      )}
      {pending !== null && (
        <ConfirmDialog
          title={`${pending.spec.label}: ${pending.user.name}`}
          confirmLabel={pending.spec.label}
          danger={pending.spec.danger}
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => handleConfirm(pending)}
          onCancel={() => setPending(null)}
        >
          {pending.spec.explanation}
        </ConfirmDialog>
      )}
    </Card>
  );
}
