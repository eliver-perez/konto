import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField, type SelectOption } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { confirmRecurring, createRecurring, updateRecurring } from "../../lib/analysisEndpoints";
import { RECURRING_FREQUENCY_LABELS, seriesName } from "../../lib/analysisLabels";
import type { RecurringFrequency, RecurringInput, RecurringSeries } from "../../lib/analysisTypes";
import { centsToInput, parseAmount } from "../../lib/format";
import { accountOptions, categoryOptions } from "../../lib/ledgerOptions";

/** Opciones de la frecuencia. */
const FREQUENCY_OPTIONS: ReadonlyArray<SelectOption<RecurringFrequency>> = (
  Object.keys(RECURRING_FREQUENCY_LABELS) as RecurringFrequency[]
).map((value) => ({ value, label: RECURRING_FREQUENCY_LABELS[value] }));

/** Qué hace el diálogo: confirmar una sugerencia, dar de alta un gasto fijo o cambiar uno. */
export type RecurringDialogMode =
  | { kind: "confirm"; series: RecurringSeries }
  | { kind: "create" }
  | { kind: "edit"; series: RecurringSeries };

/** Propiedades de RecurringDialog. */
interface RecurringDialogProps {
  spaceId: string;
  mode: RecurringDialogMode;
  options: LedgerOptions;
  onClose: () => void;
  onSaved: (series: RecurringSeries) => void;
}

/**
 * Diálogo de un gasto fijo (sección 12.2). Al confirmar una sugerencia se pide su nombre y su
 * categoría (lo demás sale de sus cargos). Al dar de alta uno a mano (renta, colegiaturas) o
 * cambiarlo, también la frecuencia, el importe, la fecha del siguiente pago y la cuenta.
 */
export function RecurringDialog({
  spaceId,
  mode,
  options,
  onClose,
  onSaved,
}: RecurringDialogProps) {
  const series = mode.kind === "create" ? undefined : mode.series;
  const full = mode.kind === "create" || series?.source === "manual";
  const [name, setName] = useState(series === undefined ? "" : seriesName(series));
  const [categoryId, setCategoryId] = useState(series?.category_id ?? "");
  const [frequency, setFrequency] = useState<RecurringFrequency>(series?.frequency ?? "monthly");
  const [amount, setAmount] = useState(centsToInput(series?.typical_amount_cents));
  const [nextDate, setNextDate] = useState(series?.next_expected_date ?? "");
  const [accountId, setAccountId] = useState(series?.account_id ?? "");
  const submit = useSubmit();

  /** Revisa el importe y manda la confirmación, el alta o el cambio. */
  const handleSubmit = () => {
    const input: RecurringInput = { name: name.trim(), category_id: categoryId };
    if (full) {
      const cents = parseAmount(amount);
      if (cents === null || cents <= 0) {
        submit.fail({ amount_cents: "Escribe el importe de cada pago, como 4500.00." });
        return;
      }
      input.frequency = frequency;
      input.amount_cents = cents;
      input.next_expected_date = nextDate;
      input.account_id = accountId;
    }
    void submit.run(async () => {
      if (mode.kind === "confirm") {
        onSaved(await confirmRecurring(spaceId, mode.series.id, input));
      } else if (mode.kind === "edit") {
        onSaved(await updateRecurring(spaceId, mode.series.id, input));
      } else {
        onSaved(await createRecurring(spaceId, input));
      }
    });
  };

  const title =
    mode.kind === "confirm"
      ? "Confirmar gasto recurrente"
      : mode.kind === "edit"
        ? `Cambiar ${seriesName(mode.series)}`
        : "Agregar gasto fijo";

  return (
    <Dialog
      title={title}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <Field
            label="Nombre"
            value={name}
            onValueChange={setName}
            maxLength={100}
            autoComplete="off"
            placeholder="Renta, Netflix, colegiatura…"
            error={submit.fields.name}
          />
          <SelectField
            label="Categoría"
            value={categoryId}
            options={[
              { value: "", label: "Sin categoría" },
              ...categoryOptions(options.categories, "expense", series?.category_id ?? ""),
            ]}
            onValueChange={setCategoryId}
            error={submit.fields.category_id}
          />
          {full && (
            <>
              <SelectField
                label="Frecuencia"
                value={frequency}
                options={FREQUENCY_OPTIONS}
                onValueChange={setFrequency}
                error={submit.fields.frequency}
              />
              <Field
                label="Importe de cada pago"
                value={amount}
                onValueChange={setAmount}
                inputMode="decimal"
                autoComplete="off"
                error={submit.fields.amount_cents}
              />
              <Field
                label="Siguiente pago"
                type="date"
                value={nextDate}
                onValueChange={setNextDate}
                error={submit.fields.next_expected_date}
              />
              <SelectField
                label="Cuenta con la que se paga"
                value={accountId}
                options={[
                  { value: "", label: "Sin cuenta fija" },
                  ...accountOptions(options.accounts, series?.account_id ?? ""),
                ]}
                onValueChange={setAccountId}
                error={submit.fields.account_id}
              />
            </>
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
            type="submit"
            disabled={submit.busy}
          >
            {mode.kind === "confirm" ? "Confirmar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
