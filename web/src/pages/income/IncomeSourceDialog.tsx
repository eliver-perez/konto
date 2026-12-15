import { useState } from "react";

import { Button } from "../../components/Button";
import { Checkbox } from "../../components/Checkbox";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField, type SelectOption } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { centsToInput, parseAmount } from "../../lib/format";
import { createIncomeSource, updateIncomeSource } from "../../lib/ledgerEndpoints";
import { FREQUENCY_LABELS, WEEKDAY_LABELS } from "../../lib/ledgerLabels";
import { accountOptions, categoryOptions } from "../../lib/ledgerOptions";
import type { IncomeFrequency, IncomeSource, IncomeSourceInput } from "../../lib/ledgerTypes";

/** Opciones de la frecuencia. */
const FREQUENCY_OPTIONS: ReadonlyArray<SelectOption<IncomeFrequency>> = (
  Object.keys(FREQUENCY_LABELS) as IncomeFrequency[]
).map((value) => ({ value, label: FREQUENCY_LABELS[value] }));

/** Propiedades de IncomeSourceDialog. */
interface IncomeSourceDialogProps {
  spaceId: string;
  /** Fuente a editar. Sin ella, el diálogo da de alta una. */
  source?: IncomeSource;
  options: LedgerOptions;
  onClose: () => void;
  onSaved: (source: IncomeSource) => void;
}

/**
 * Diálogo para dar de alta o editar una fuente de ingreso (sección 7.9, D-042): nombre,
 * frecuencia, importe y día esperados, y lo que propone al capturar un ingreso con ella:
 * cuenta, categoría y si es del negocio. El día depende de la frecuencia: un día de la semana,
 * el primero de los dos de la quincena o el día del mes. La edición manda todos los datos.
 */
export function IncomeSourceDialog({
  spaceId,
  source,
  options,
  onClose,
  onSaved,
}: IncomeSourceDialogProps) {
  const [name, setName] = useState(source?.name ?? "");
  const [frequency, setFrequency] = useState<IncomeFrequency>(source?.frequency ?? "monthly");
  const [expected, setExpected] = useState(centsToInput(source?.expected_amount_cents));
  const [day, setDay] = useState(source?.expected_day ? String(source.expected_day) : "");
  const [accountId, setAccountId] = useState(source?.account_id ?? "");
  const [categoryId, setCategoryId] = useState(source?.category_id ?? "");
  const [business, setBusiness] = useState(source?.is_business ?? false);
  const submit = useSubmit();

  /** Cambia la frecuencia; el día de otra frecuencia ya no sirve. */
  const handleFrequency = (value: IncomeFrequency) => {
    setFrequency(value);
    setDay("");
  };

  /** Revisa el importe y manda el alta o la edición. */
  const handleSubmit = () => {
    const cents = expected.trim() === "" ? null : parseAmount(expected);
    if (expected.trim() !== "" && cents === null) {
      submit.fail({ expected_amount_cents: "Escribe un importe, como 15000.00." });
      return;
    }
    // El día es un número entero; un texto como «1o» no se manda vacío sin avisar. El rango
    // de cada frecuencia lo revisa el servidor.
    const dayText = day.trim();
    if (frequency !== "irregular" && dayText !== "" && !/^\d{1,2}$/.test(dayText)) {
      submit.fail({ expected_day: "Escribe el día con números, como 15." });
      return;
    }
    const input: IncomeSourceInput = {
      name: name.trim(),
      expected_amount_cents: cents,
      frequency,
      expected_day: frequency === "irregular" || dayText === "" ? null : Number(dayText),
      is_business: business,
      category_id: categoryId,
      account_id: accountId,
    };
    void submit.run(async () => {
      onSaved(
        source === undefined
          ? await createIncomeSource(spaceId, input)
          : await updateIncomeSource(spaceId, source.id, input),
      );
    });
  };

  return (
    <Dialog
      title={source === undefined ? "Agregar fuente de ingreso" : `Editar ${source.name}`}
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
            placeholder="Sueldo, renta, ventas…"
            error={submit.fields.name}
          />
          <SelectField
            label="Frecuencia"
            value={frequency}
            options={FREQUENCY_OPTIONS}
            onValueChange={handleFrequency}
            error={submit.fields.frequency}
          />
          {frequency !== "irregular" && (
            <Field
              label="Importe esperado"
              value={expected}
              onValueChange={setExpected}
              inputMode="decimal"
              autoComplete="off"
              hint="De cada pago. Vacío si varía."
              error={submit.fields.expected_amount_cents}
            />
          )}
          {frequency === "weekly" && (
            <SelectField
              label="Día de la semana"
              value={day}
              options={[
                { value: "", label: "Sin día fijo" },
                ...WEEKDAY_LABELS.map((label, index) => ({ value: String(index + 1), label })),
              ]}
              onValueChange={setDay}
              error={submit.fields.expected_day}
            />
          )}
          {(frequency === "biweekly" || frequency === "monthly") && (
            <Field
              label={frequency === "biweekly" ? "Primer día de la quincena" : "Día del mes"}
              value={day}
              onValueChange={setDay}
              inputMode="numeric"
              maxLength={2}
              autoComplete="off"
              hint={
                frequency === "biweekly"
                  ? "Del 1 al 15; el segundo pago se espera 15 días después."
                  : "Del 1 al 31. Opcional."
              }
              error={submit.fields.expected_day}
            />
          )}
          <SelectField
            label="Cuenta donde se deposita"
            value={accountId}
            options={[
              { value: "", label: "Sin cuenta fija" },
              ...accountOptions(
                options.accounts,
                source?.account_id ?? "",
                (account) => account.kind !== "credit_card",
              ),
            ]}
            onValueChange={setAccountId}
            error={submit.fields.account_id}
          />
          <SelectField
            label="Categoría"
            value={categoryId}
            options={[
              { value: "", label: "Sin categoría fija" },
              ...categoryOptions(options.categories, "income", source?.category_id ?? ""),
            ]}
            onValueChange={setCategoryId}
            error={submit.fields.category_id}
          />
          <Checkbox
            checked={business}
            onCheckedChange={setBusiness}
          >
            Es un ingreso del negocio
          </Checkbox>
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
            {source === undefined ? "Agregar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
