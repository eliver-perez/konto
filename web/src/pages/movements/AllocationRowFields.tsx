import { Link } from "react-router";

import { Button } from "../../components/Button";
import { Field } from "../../components/Field";
import { Money } from "../../components/Money";
import { formatDate } from "../../lib/dates";
import { centsToInput, parseAmount } from "../../lib/format";
import { type AllocationRow, sameCurrency, takenFor } from "./cfdiAllocation";

/** Propiedades de AllocationRowFields. */
interface AllocationRowFieldsProps {
  row: AllocationRow;
  index: number;
  accountCurrency: string;
  fields: Record<string, string>;
  busy: boolean;
  onChange: (row: AllocationRow) => void;
  onRemove: () => void;
}

/**
 * Una factura en el reparto de un movimiento: cuál es, cuánto le falta y lo que se le aplica. Si la
 * factura está en otra moneda que la cuenta, también lo que se toma del movimiento; al cambiar lo
 * aplicado, Konto lo convierte con la equivalencia que conoce, y se puede corregir.
 */
export function AllocationRowFields({
  row,
  index,
  accountCurrency,
  fields,
  busy,
  onChange,
  onRemove,
}: AllocationRowFieldsProps) {
  const single = sameCurrency(row, accountCurrency);

  /** Cambia lo aplicado y, en otra moneda, propone lo que se toma del movimiento. */
  const changeApplied = (text: string) => {
    const cents = parseAmount(text);
    const taken = single || cents === null ? null : takenFor(cents, row.rate);
    onChange({ ...row, applied: text, taken: taken === null ? row.taken : centsToInput(taken) });
  };

  return (
    <li className="upload-results__item stack stack--tight">
      <div className="cluster cluster--between">
        <span className="stack stack--tight">
          <Link to={`/cfdi/${row.documentId}`}>Factura {row.label}</Link>
          <span className="muted">
            {row.counterpart === "" ? "" : `${row.counterpart} · `}
            {formatDate(row.issueDate)} · le faltan{" "}
            <Money
              cents={row.availableCents}
              currency={row.currency}
            />
          </span>
        </span>
        <Button
          small
          variant="secondary"
          disabled={busy}
          onClick={onRemove}
        >
          Quitar
        </Button>
      </div>
      <div className="cluster">
        <Field
          label={`Aplicar (${row.currency})`}
          inputMode="decimal"
          value={row.applied}
          onValueChange={changeApplied}
          error={fields[`links.${index}.applied_cents`] ?? fields[`links.${index}.document_id`]}
        />
        {!single && (
          <Field
            label={`Del movimiento (${accountCurrency})`}
            inputMode="decimal"
            value={row.taken}
            onValueChange={(text) => onChange({ ...row, taken: text })}
            error={fields[`links.${index}.transaction_cents`]}
          />
        )}
      </div>
    </li>
  );
}
