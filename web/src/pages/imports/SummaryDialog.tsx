import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import { centsToInput, parseAmount } from "../../lib/format";
import { updateImportSummary } from "../../lib/importEndpoints";
import type { ImportSummaryInput, StatementImport } from "../../lib/importTypes";

/** Fechas del resumen, en el orden del formulario, con su etiqueta. */
const DATE_FIELDS = [
  { key: "period_start", label: "Inicio del periodo", cardOnly: false },
  { key: "statement_date", label: "Fecha de corte", cardOnly: false },
  { key: "due_date", label: "Fecha límite de pago", cardOnly: true },
] as const;

/** Importes del resumen, en el orden del formulario, con su etiqueta. */
const AMOUNT_FIELDS = [
  { key: "opening_balance_cents", label: "Saldo anterior", negative: true, cardOnly: false },
  { key: "statement_balance_cents", label: "Saldo al corte", negative: true, cardOnly: false },
  {
    key: "no_interest_payment_cents",
    label: "Pago para no generar intereses",
    negative: false,
    cardOnly: true,
  },
  { key: "minimum_payment_cents", label: "Pago mínimo", negative: false, cardOnly: true },
  { key: "total_charges_cents", label: "Total de cargos", negative: false, cardOnly: false },
  { key: "total_credits_cents", label: "Total de abonos", negative: false, cardOnly: false },
] as const;

/** Nombre de una fecha del resumen. */
type DateKey = (typeof DATE_FIELDS)[number]["key"];

/** Nombre de un importe del resumen. */
type AmountKey = (typeof AMOUNT_FIELDS)[number]["key"];

/** Propiedades de SummaryDialog. */
interface SummaryDialogProps {
  spaceId: string;
  item: StatementImport;
  onClose: () => void;
  onSaved: (item: StatementImport) => void;
}

/**
 * Corrección del resumen de una importación en revisión: fechas e importes tal como vienen en el
 * estado de cuenta. Un campo vacío queda sin dato. En una cuenta de débito no se piden la fecha
 * límite ni los pagos.
 */
export function SummaryDialog({ spaceId, item, onClose, onSaved }: SummaryDialogProps) {
  const card = item.account_kind === "credit_card";
  const [dates, setDates] = useState<Record<DateKey, string>>(() => ({
    period_start: item.summary.period_start ?? "",
    statement_date: item.summary.statement_date ?? "",
    due_date: item.summary.due_date ?? "",
  }));
  const [amounts, setAmounts] = useState<Record<AmountKey, string>>(() => {
    const initial = {} as Record<AmountKey, string>;
    for (const field of AMOUNT_FIELDS) {
      initial[field.key] = centsToInput(item.summary[field.key]);
    }
    return initial;
  });
  const submit = useSubmit();

  /** Revisa los importes escritos y guarda el resumen. */
  const handleSubmit = () => {
    const problems: Record<string, string> = {};
    const input: ImportSummaryInput = {
      period_start: dates.period_start,
      statement_date: dates.statement_date,
      due_date: card ? dates.due_date : "",
      opening_balance_cents: null,
      statement_balance_cents: null,
      minimum_payment_cents: null,
      no_interest_payment_cents: null,
      total_charges_cents: null,
      total_credits_cents: null,
    };
    for (const field of AMOUNT_FIELDS) {
      const text = amounts[field.key].trim();
      if (text === "" || (field.cardOnly && !card)) {
        continue;
      }
      const cents = parseAmount(text, field.negative);
      if (cents === null) {
        problems[field.key] = "Escribe un importe como 1500.00, o déjalo vacío.";
      } else {
        input[field.key] = cents;
      }
    }
    if (Object.keys(problems).length > 0) {
      submit.fail(problems);
      return;
    }
    void submit.run(async () => {
      onSaved(await updateImportSummary(spaceId, item.id, input));
    });
  };

  return (
    <Dialog
      title="Corregir el resumen"
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          {DATE_FIELDS.filter((field) => card || !field.cardOnly).map((field) => (
            <Field
              key={field.key}
              label={field.label}
              type="date"
              value={dates[field.key]}
              onValueChange={(value) => setDates((current) => ({ ...current, [field.key]: value }))}
              error={submit.fields[field.key]}
            />
          ))}
          {AMOUNT_FIELDS.filter((field) => card || !field.cardOnly).map((field) => (
            <Field
              key={field.key}
              label={field.label}
              value={amounts[field.key]}
              onValueChange={(value) =>
                setAmounts((current) => ({ ...current, [field.key]: value }))
              }
              inputMode="decimal"
              autoComplete="off"
              error={submit.fields[field.key]}
            />
          ))}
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
            type="submit"
            busy={submit.busy}
          >
            Guardar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
