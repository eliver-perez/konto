import { useCallback, useState } from "react";

import { Button } from "../../components/Button";
import { ConfirmDialog } from "../../components/ConfirmDialog";
import { DataList } from "../../components/DataList";
import { ErrorState } from "../../components/ErrorState";
import { Loading } from "../../components/Loading";
import { Notice } from "../../components/Notice";
import type { Column } from "../../components/Table";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { listTaxIds, removeTaxId } from "../../lib/cfdiEndpoints";
import type { AddedTaxId, TaxId } from "../../lib/cfdiTypes";
import { NO_VALUE } from "../../lib/format";
import { useCurrentSpace } from "../../spaces/SpaceContext";
import { TaxIdDialog } from "./TaxIdDialog";

/** Diálogo abierto en la pantalla. */
type OpenDialog = { kind: "add" } | { kind: "remove"; taxId: TaxId } | null;

/** Aviso después de agregar un RFC: cuántos CFDI quedaron clasificados con él. */
function addedText(taxId: AddedTaxId): string {
  if (taxId.classified === 0) {
    return `El RFC ${taxId.rfc} quedó agregado.`;
  }
  return taxId.classified === 1
    ? `El RFC ${taxId.rfc} quedó agregado y clasificó un CFDI que no tenía sentido.`
    : `El RFC ${taxId.rfc} quedó agregado y clasificó ${taxId.classified} CFDI que no tenían sentido.`;
}

/**
 * RFC del espacio (paso 4 del prompt de la etapa 7), para su Titular. Con ellos Konto sabe si un
 * CFDI se emitió (el emisor es del espacio) o se recibió (lo es el receptor). Al agregar uno se
 * clasifican los CFDI sin sentido que lo traen; quitarlo no cambia lo ya clasificado.
 */
export function TaxIdsPage() {
  const space = useCurrentSpace();
  const load = useCallback(() => listTaxIds(space.id), [space.id]);
  const data = useLoad(load);
  const [dialog, setDialog] = useState<OpenDialog>(null);
  const [message, setMessage] = useState<string | null>(null);
  const submit = useSubmit();

  /** Cierra el diálogo, avisa del resultado y vuelve a leer la lista. */
  const handleDone = (text: string) => {
    setDialog(null);
    setMessage(text);
    data.reload();
  };

  /** Quita el RFC confirmado. */
  const remove = (taxId: TaxId) => {
    void submit.run(async () => {
      await removeTaxId(space.id, taxId.id);
      handleDone(`El RFC ${taxId.rfc} quedó quitado.`);
    });
  };

  if (data.data === null) {
    return data.error !== null ? (
      <ErrorState
        message={data.error.message}
        onRetry={data.reload}
      />
    ) : (
      <Loading />
    );
  }

  const columns: ReadonlyArray<Column<TaxId>> = [
    {
      key: "rfc",
      header: "RFC",
      card: "title",
      render: (taxId) => <span className="table__primary code">{taxId.rfc}</span>,
    },
    {
      key: "name",
      header: "Nombre",
      render: (taxId) => (taxId.name === "" ? NO_VALUE : taxId.name),
    },
    {
      key: "actions",
      header: "Acciones",
      align: "right",
      card: "actions",
      render: (taxId) => (
        <Button
          variant="secondary"
          small
          onClick={() => setDialog({ kind: "remove", taxId })}
        >
          Quitar
        </Button>
      ),
    },
  ];

  return (
    <div className="stack">
      <div className="cluster cluster--between">
        <h2>RFC del espacio</h2>
        <Button
          small
          onClick={() => setDialog({ kind: "add" })}
        >
          Agregar RFC
        </Button>
      </div>
      <p className="muted">
        Con tus RFC, Konto sabe si un CFDI lo emitiste o lo recibiste. Si un CFDI no trae ninguno,
        pregunta.
      </p>
      {message !== null && <Notice tone="success">{message}</Notice>}
      {submit.error !== null && dialog === null && (
        <Notice tone="error">{submit.error.message}</Notice>
      )}
      <DataList
        caption="RFC del espacio"
        columns={columns}
        rows={data.data.items}
        rowKey={(taxId) => taxId.id}
        empty="Todavía no hay RFC en este espacio."
      />
      {dialog?.kind === "add" && (
        <TaxIdDialog
          spaceId={space.id}
          onClose={() => setDialog(null)}
          onSaved={(taxId) => handleDone(addedText(taxId))}
        />
      )}
      {dialog?.kind === "remove" && (
        <ConfirmDialog
          title={`¿Quitar el RFC ${dialog.taxId.rfc}?`}
          confirmLabel="Quitar"
          danger
          busy={submit.busy}
          error={submit.error?.message ?? null}
          onConfirm={() => remove(dialog.taxId)}
          onCancel={() => setDialog(null)}
        >
          Los CFDI que ya tienen sentido lo conservan. Los que se suban después con este RFC
          quedarán sin sentido.
        </ConfirmDialog>
      )}
    </div>
  );
}
