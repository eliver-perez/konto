import { useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import * as endpoints from "../../lib/endpoints";
import { timezoneLabel } from "../../lib/timezones";
import type { ClientSpace } from "../../lib/types";
import { useSpaces } from "../../spaces/SpaceContext";
import { SpaceCreateDialog } from "./SpaceCreateDialog";
import { SpaceRenameDialog } from "./SpaceRenameDialog";

/** Diálogo abierto en la tarjeta. */
type OpenDialog =
  | { kind: "create" }
  | { kind: "rename"; space: ClientSpace }
  | { kind: "archive"; space: ClientSpace }
  | { kind: "restore"; space: ClientSpace }
  | null;

/** Propiedades de ClientSpacesCard. */
interface ClientSpacesCardProps {
  /** Zona horaria del cliente: la que se propone al crear un espacio. */
  defaultTimezone: string;
}

/**
 * Espacios del cliente en su configuración (sección 15.3): el titular los crea, los
 * renombra, los archiva y los restaura. Archivar no borra nada: el espacio deja de aparecer
 * para sus miembros hasta que se restaure.
 *
 * Después de cada cambio se vuelve a leer la lista y se avisa al selector de espacio, que
 * también la muestra.
 */
export function ClientSpacesCard({ defaultTimezone }: ClientSpacesCardProps) {
  const list = useLoad(endpoints.listClientSpaces);
  const { reload: reloadSelector } = useSpaces();
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cierra el diálogo, avisa del resultado y vuelve a leer los espacios. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    list.reload();
    reloadSelector();
  };

  /** Archiva o restaura el espacio que se está confirmando. */
  const handleConfirm = (kind: "archive" | "restore", space: ClientSpace) => {
    void submit.run(async () => {
      if (kind === "archive") {
        await endpoints.archiveSpace(space.id);
        handleDone(`El espacio «${space.name}» quedó archivado.`);
      } else {
        await endpoints.restoreSpace(space.id);
        handleDone(`El espacio «${space.name}» quedó restaurado.`);
      }
    });
  };

  /** Abre un diálogo de confirmación, sin el error de la confirmación anterior. */
  const openConfirm = (kind: "archive" | "restore", space: ClientSpace) => {
    submit.clear();
    setDialog({ kind, space });
  };

  const columns: ReadonlyArray<Column<ClientSpace>> = [
    {
      key: "name",
      header: "Espacio",
      render: (space) => (
        <span className="cluster cluster--tight">
          <span className="table__primary">{space.name}</span>
          {space.archived_at !== null && <Badge tone="warning">Archivado</Badge>}
        </span>
      ),
    },
    {
      key: "timezone",
      header: "Zona horaria",
      render: (space) => timezoneLabel(space.timezone),
    },
    {
      key: "members",
      header: "Miembros",
      align: "right",
      // El servidor cuenta a quienes tienen rol; el titular del cliente siempre es miembro.
      render: (space) => <span className="amount">{space.members + 1}</span>,
    },
    {
      key: "actions",
      card: "actions",
      header: "Acciones",
      align: "right",
      render: (space) =>
        space.archived_at === null ? (
          <span className="cluster cluster--tight cluster--end">
            <Button
              variant="secondary"
              small
              onClick={() => setDialog({ kind: "rename", space })}
            >
              Renombrar
            </Button>
            <Button
              variant="danger"
              small
              onClick={() => openConfirm("archive", space)}
            >
              Archivar
            </Button>
          </span>
        ) : (
          <Button
            variant="secondary"
            small
            onClick={() => openConfirm("restore", space)}
          >
            Restaurar
          </Button>
        ),
    },
  ];

  return (
    <Card
      title="Espacios"
      actions={
        <Button
          small
          onClick={() => setDialog({ kind: "create" })}
        >
          Crear espacio
        </Button>
      }
    >
      {message !== null && <Notice tone="success">{message}</Notice>}
      <p className="muted">
        Cada espacio tiene sus propias cuentas, movimientos y miembros. Los miembros y sus roles se
        administran en la configuración de cada espacio.
      </p>
      {list.error !== null && (
        <ErrorState
          message={list.error.message}
          onRetry={list.reload}
        />
      )}
      {list.data === null && list.loading && <Loading />}
      {list.data !== null && (
        <DataList
          caption="Espacios del cliente"
          columns={columns}
          rows={list.data.items}
          rowKey={(space) => space.id}
          empty="Tu cliente todavía no tiene espacios. Crea el primero."
        />
      )}
      {dialog?.kind === "create" && (
        <SpaceCreateDialog
          defaultTimezone={defaultTimezone}
          onClose={() => setDialog(null)}
          onCreated={(space) => handleDone(`Se creó el espacio «${space.name}».`)}
        />
      )}
      {dialog?.kind === "rename" && (
        <SpaceRenameDialog
          space={dialog.space}
          onClose={() => setDialog(null)}
          onRenamed={(space) => handleDone(`El espacio ahora se llama «${space.name}».`)}
        />
      )}
      {dialog?.kind === "archive" && (
        <ConfirmDialog
          title={`Archivar «${dialog.space.name}»`}
          confirmLabel="Archivar"
          danger
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => handleConfirm("archive", dialog.space)}
          onCancel={() => setDialog(null)}
        >
          El espacio dejará de aparecer para sus miembros y no se podrá modificar. No se borra nada:
          puedes restaurarlo cuando quieras.
        </ConfirmDialog>
      )}
      {dialog?.kind === "restore" && (
        <ConfirmDialog
          title={`Restaurar «${dialog.space.name}»`}
          confirmLabel="Restaurar"
          busy={submit.busy}
          error={submit.error?.message}
          onConfirm={() => handleConfirm("restore", dialog.space)}
          onCancel={() => setDialog(null)}
        >
          El espacio volverá a aparecer para sus miembros, con los roles que tenían.
        </ConfirmDialog>
      )}
    </Card>
  );
}
