import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Form } from "../../components/Form";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import type { TransactionFilter } from "../../lib/ledgerTypes";
import { EMPTY_FILTER } from "../../lib/movements";
import { MovementFilterFields } from "./MovementFilterFields";

/** Propiedades de MovementFiltersDialog. */
interface MovementFiltersDialogProps {
  filter: TransactionFilter;
  options: LedgerOptions;
  onClose: () => void;
  /** Se llama con los filtros elegidos al pulsar «Ver movimientos». */
  onApply: (filter: TransactionFilter) => void;
}

/**
 * Panel de filtros de la lista de movimientos en el celular (punto 17 del prompt). Los cambios
 * se juntan en un borrador y se aplican de una vez al confirmar, para no recargar la lista
 * detrás del panel con cada campo.
 */
export function MovementFiltersDialog({
  filter,
  options,
  onClose,
  onApply,
}: MovementFiltersDialogProps) {
  const [draft, setDraft] = useState(filter);

  /** Cambia un filtro del borrador. */
  const handleChange = (key: keyof TransactionFilter, value: string) => {
    setDraft((current) => ({ ...current, [key]: value }));
  };

  return (
    <Dialog
      title="Filtros"
      onClose={onClose}
    >
      <Form
        className="dialog__form"
        onSubmit={() => onApply(draft)}
      >
        <DialogBody>
          <MovementFilterFields
            filter={draft}
            options={options}
            onChange={handleChange}
          />
        </DialogBody>
        <DialogFooter>
          <Button
            variant="secondary"
            onClick={() => setDraft({ ...EMPTY_FILTER, q: draft.q })}
          >
            Quitar filtros
          </Button>
          <Button type="submit">Ver movimientos</Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
