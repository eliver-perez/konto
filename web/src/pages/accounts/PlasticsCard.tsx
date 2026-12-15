import { useState } from "react";

import { Badge } from "../../components/Badge";
import { Button } from "../../components/Button";
import { Card } from "../../components/Card";
import { DataList } from "../../components/DataList";
import type { Column } from "../../components/Table";
import { useSubmit } from "../../hooks/useSubmit";
import { NO_VALUE } from "../../lib/format";
import { setPlasticArchived } from "../../lib/ledgerEndpoints";
import type { Account, Plastic } from "../../lib/ledgerTypes";
import type { Person } from "../../lib/types";
import { PlasticDialog } from "./PlasticDialog";

/** Propiedades de PlasticsCard. */
interface PlasticsCardProps {
  spaceId: string;
  card: Account;
  people: ReadonlyArray<Person>;
  /** El usuario es Titular del espacio: puede agregar, editar y archivar. */
  canManage: boolean;
  /** Se llama con un aviso después de cada cambio, para volver a leer la tarjeta. */
  onChanged: (message: string) => void;
}

/**
 * Plásticos de una tarjeta de crédito: el titular y los adicionales, cada uno con su persona.
 * Al capturar un cargo con un plástico, el gasto se le atribuye a esa persona.
 */
export function PlasticsCard({ spaceId, card, people, canManage, onChanged }: PlasticsCardProps) {
  const [editing, setEditing] = useState<Plastic | "new" | null>(null);
  const [error, setError] = useState<string | null>(null);
  const submit = useSubmit();

  /** Archiva o restaura un plástico. */
  const toggle = (plastic: Plastic) => {
    const archive = plastic.archived_at === null;
    setError(null);
    void submit
      .run(async () => {
        await setPlasticArchived(spaceId, card.id, plastic.id, archive);
        onChanged(archive ? "El plástico quedó archivado." : "El plástico quedó restaurado.");
      })
      .then((ok) => {
        if (!ok) {
          setError("No se pudo cambiar el plástico.");
        }
      });
  };

  const columns: ReadonlyArray<Column<Plastic>> = [
    {
      key: "person",
      header: "Persona",
      render: (plastic) => (
        <span className="cluster cluster--tight">
          <span className="table__primary">{plastic.person_name}</span>
          {plastic.archived_at !== null && <Badge tone="warning">Archivado</Badge>}
        </span>
      ),
    },
    {
      key: "kind",
      header: "Plástico",
      card: "aside",
      render: (plastic) => (plastic.is_additional ? "Adicional" : "Titular"),
    },
    {
      key: "last4",
      header: "Últimos 4",
      render: (plastic) => plastic.last4 ?? NO_VALUE,
    },
    {
      key: "label",
      header: "Nombre",
      render: (plastic) => plastic.label ?? NO_VALUE,
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: canManage ? "actions" : "hidden",
      render: (plastic) =>
        canManage ? (
          <span className="cluster cluster--tight cluster--end">
            {plastic.archived_at === null && (
              <Button
                variant="secondary"
                small
                onClick={() => setEditing(plastic)}
              >
                Editar
              </Button>
            )}
            <Button
              variant="secondary"
              small
              onClick={() => toggle(plastic)}
            >
              {plastic.archived_at === null ? "Archivar" : "Restaurar"}
            </Button>
          </span>
        ) : null,
    },
  ];

  return (
    <Card
      title="Plásticos"
      actions={
        canManage && card.archived_at === null ? (
          <Button
            small
            onClick={() => setEditing("new")}
          >
            Agregar plástico
          </Button>
        ) : undefined
      }
    >
      {(error ?? submit.error?.message) && (
        <p className="field__error">{submit.error?.message ?? error}</p>
      )}
      <DataList
        caption="Plásticos de la tarjeta"
        columns={columns}
        rows={card.plastics ?? []}
        rowKey={(plastic) => plastic.id}
        empty="Esta tarjeta no tiene plásticos."
      />
      {editing !== null && (
        <PlasticDialog
          spaceId={spaceId}
          card={card}
          plastic={editing === "new" ? undefined : editing}
          people={people}
          onClose={() => setEditing(null)}
          onSaved={() => {
            setEditing(null);
            onChanged("El plástico quedó guardado.");
          }}
        />
      )}
    </Card>
  );
}
