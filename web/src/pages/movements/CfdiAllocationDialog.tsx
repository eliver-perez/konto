import { useEffect, useRef, useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { ErrorState } from "../../components/ErrorState";
import { FormError } from "../../components/FormError";
import { Loading } from "../../components/Loading";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { useSubmit } from "../../hooks/useSubmit";
import { type ApiError, toApiError } from "../../lib/api";
import { fetchCfdiAllocation, saveCfdiAllocation } from "../../lib/cfdiEndpoints";
import type { CfdiAllocation, CfdiAllocationInvoice } from "../../lib/cfdiTypes";
import type { Transaction } from "../../lib/ledgerTypes";
import { AllocationOffered } from "./AllocationOffered";
import { AllocationRowFields } from "./AllocationRowFields";
import { type AllocationRow, proposeRow, readRows, rowsFrom, rowsTaken } from "./cfdiAllocation";

/** Propiedades de CfdiAllocationDialog. */
interface CfdiAllocationDialogProps {
  spaceId: string;
  transaction: Transaction;
  /** Factura que se agrega al abrir (cuando se llega desde el detalle de esa factura). */
  includeDocument?: string;
  onClose: () => void;
  onSaved: () => void;
}

/**
 * Repartir un movimiento entre varias facturas (paso 3 del prompt de la etapa 8): las facturas ya
 * ligadas a mano, las que se agregan y lo que se aplica a cada una. Konto propone el reparto por
 * fecha, primero las más viejas, hasta lo que tenga el movimiento; quien liga lo corrige. Lo que no
 * se reparte queda como importe sin factura. Las ligas de complementos de pago se ven en el detalle
 * del movimiento y no se cambian aquí.
 */
export function CfdiAllocationDialog({
  spaceId,
  transaction,
  includeDocument,
  onClose,
  onSaved,
}: CfdiAllocationDialogProps) {
  const [allocation, setAllocation] = useState<CfdiAllocation | null>(null);
  const [rows, setRows] = useState<AllocationRow[]>([]);
  const [offered, setOffered] = useState<CfdiAllocationInvoice[]>([]);
  const [search, setSearch] = useState("");
  const [loadError, setLoadError] = useState<ApiError | null>(null);
  const known = useRef(new Map<string, CfdiAllocationInvoice>());
  const submit = useSubmit();
  const currency = transaction.account_currency;

  /** Recuerda las facturas que llegan, para devolver a la lista una que se quita del reparto. */
  const remember = (loaded: CfdiAllocation) => {
    for (const invoice of loaded.invoices) {
      known.current.set(invoice.document.id, invoice);
    }
  };

  // Al abrir: el reparto guardado y, si se llegó desde una factura que no está en él, la propuesta
  // de Konto con esa factura agregada.
  useEffect(() => {
    let active = true;
    const open = async () => {
      try {
        let loaded = await fetchCfdiAllocation(spaceId, transaction.id);
        const chosen = loaded.invoices
          .filter((invoice) => invoice.selected)
          .map((invoice) => invoice.document.id);
        if (includeDocument !== undefined && !chosen.includes(includeDocument)) {
          loaded = await fetchCfdiAllocation(spaceId, transaction.id, {
            documents: [...chosen, includeDocument],
          });
        }
        if (active) {
          for (const invoice of loaded.invoices) {
            known.current.set(invoice.document.id, invoice);
          }
          setAllocation(loaded);
          setRows(rowsFrom(loaded));
          setOffered(loaded.invoices.filter((invoice) => !invoice.selected));
        }
      } catch (caught) {
        if (active) {
          setLoadError(toApiError(caught));
        }
      }
    };
    void open();
    return () => {
      active = false;
    };
  }, [spaceId, transaction.id, includeDocument]);

  const chosenIds = rows.map((row) => row.documentId);

  /** Busca otras facturas para agregar, sin tocar lo que ya se escribió. */
  const handleSearch = (text: string) => {
    setSearch(text);
    void submit.run(async () => {
      const loaded = await fetchCfdiAllocation(spaceId, transaction.id, {
        documents: chosenIds,
        search: text,
      });
      remember(loaded);
      setOffered(loaded.invoices.filter((invoice) => !invoice.selected));
    });
  };

  /** Vuelve a pedir la propuesta de Konto para las facturas elegidas. */
  const repropose = () => {
    void submit.run(async () => {
      const loaded = await fetchCfdiAllocation(spaceId, transaction.id, {
        documents: chosenIds,
        search,
      });
      remember(loaded);
      setRows(rowsFrom(loaded));
      setOffered(loaded.invoices.filter((invoice) => !invoice.selected));
    });
  };

  /** Agrega una factura con lo que le cabe del movimiento. */
  const add = (invoice: CfdiAllocationInvoice) => {
    const room = allocation?.room_cents ?? 0;
    setRows([...rows, proposeRow(invoice, room - rowsTaken(rows, currency), currency)]);
    setOffered(offered.filter((item) => item.document.id !== invoice.document.id));
  };

  /** Quita una factura del reparto y la devuelve a la lista para agregar. */
  const remove = (index: number) => {
    const row = rows[index];
    if (row === undefined) {
      return;
    }
    setRows(rows.filter((_, position) => position !== index));
    const invoice = known.current.get(row.documentId);
    if (invoice !== undefined && !offered.some((item) => item.document.id === row.documentId)) {
      setOffered([{ ...invoice, selected: false }, ...offered]);
    }
  };

  /** Guarda el reparto: las ligas a mano del movimiento quedan como dicen las filas. */
  const save = () => {
    const { links, errors } = readRows(rows, currency);
    if (Object.keys(errors).length > 0) {
      submit.fail(errors);
      return;
    }
    void submit.run(async () => {
      await saveCfdiAllocation(spaceId, transaction.id, links);
      onSaved();
    });
  };

  const taken = rowsTaken(rows, currency);
  const unassigned = transaction.amount_cents - (allocation?.complement_cents ?? 0) - taken;

  return (
    <Dialog
      title="Repartir entre facturas"
      onClose={onClose}
      busy={submit.busy}
    >
      <DialogBody>
        {loadError !== null ? (
          <ErrorState message={loadError.message} />
        ) : allocation === null ? (
          <Loading />
        ) : (
          <div className="stack">
            <FormError error={submit.error} />
            {submit.fields.links !== undefined && (
              <Notice tone="error">{submit.fields.links}</Notice>
            )}
            <p>
              El movimiento es de{" "}
              <Money
                cents={transaction.amount_cents}
                currency={currency}
              />
              {allocation.complement_cents > 0 && (
                <>
                  ;{" "}
                  <Money
                    cents={allocation.complement_cents}
                    currency={currency}
                  />{" "}
                  ya van a facturas por complementos de pago
                </>
              )}
              .
            </p>
            {rows.length === 0 ? (
              <p className="muted">Agrega las facturas que paga este movimiento.</p>
            ) : (
              <ul
                className="upload-results"
                aria-label="Reparto"
              >
                {rows.map((row, index) => (
                  <AllocationRowFields
                    key={row.documentId}
                    row={row}
                    index={index}
                    accountCurrency={currency}
                    fields={submit.fields}
                    busy={submit.busy}
                    onChange={(changed) =>
                      setRows(rows.map((item, position) => (position === index ? changed : item)))
                    }
                    onRemove={() => remove(index)}
                  />
                ))}
              </ul>
            )}
            <p>
              Repartido:{" "}
              <Money
                cents={taken}
                currency={currency}
              />{" "}
              · Sin factura:{" "}
              <Money
                cents={unassigned}
                currency={currency}
              />
            </p>
            {unassigned < 0 && (
              <p className="field__error">El reparto pasa del importe del movimiento.</p>
            )}
            {rows.length > 1 && (
              <div className="cluster">
                <Button
                  small
                  variant="secondary"
                  disabled={submit.busy}
                  onClick={repropose}
                >
                  Proponer de nuevo
                </Button>
                <span className="muted">Konto reparte por fecha, primero las más viejas.</span>
              </div>
            )}
            <AllocationOffered
              invoices={offered}
              search={search}
              busy={submit.busy}
              onSearch={handleSearch}
              onAdd={add}
            />
          </div>
        )}
      </DialogBody>
      <DialogFooter>
        <Button
          variant="secondary"
          disabled={submit.busy}
          onClick={onClose}
        >
          Cancelar
        </Button>
        <Button
          busy={submit.busy}
          disabled={allocation === null}
          onClick={save}
        >
          Guardar reparto
        </Button>
      </DialogFooter>
    </Dialog>
  );
}
