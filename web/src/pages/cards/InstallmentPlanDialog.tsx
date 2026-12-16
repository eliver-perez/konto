import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { todayInZone } from "../../lib/dates";
import { formatMoney, parseAmount } from "../../lib/format";
import { createInstallmentPlan } from "../../lib/ledgerEndpoints";
import { categoryOptions, personOptions } from "../../lib/ledgerOptions";
import type { CardSummary, InstallmentPlan } from "../../lib/ledgerTypes";
import type { Space } from "../../lib/types";

/** Meses permitidos, igual que en el servidor. */
const MIN_MONTHS = 2;
const MAX_MONTHS = 60;

/** En qué corte cae la primera mensualidad. */
const OFFSET_OPTIONS = [
  { value: "0", label: "En el corte de la compra" },
  { value: "1", label: "Un corte después" },
  { value: "2", label: "Dos cortes después" },
];

/**
 * Describe las mensualidades de un total a ciertos meses, como las genera el servidor: todas
 * iguales y la última con los centavos que sobran. Sin un total y meses válidos, nada.
 */
function scheduleText(
  totalCents: number | null,
  months: number,
  currency: string,
  baseCurrency: string,
): string | undefined {
  const valid = Number.isInteger(months) && months >= MIN_MONTHS && months <= MAX_MONTHS;
  if (totalCents === null || !valid || totalCents < months) {
    return undefined;
  }
  const monthly = Math.floor(totalCents / months);
  const last = totalCents - monthly * (months - 1);
  const money = (cents: number) => formatMoney(cents, currency, baseCurrency);
  return monthly === last
    ? `${months} mensualidades de ${money(monthly)}.`
    : `${months - 1} mensualidades de ${money(monthly)} y la última de ${money(last)}.`;
}

/** Propiedades de InstallmentPlanDialog. */
interface InstallmentPlanDialogProps {
  space: Space;
  card: CardSummary;
  options: LedgerOptions;
  onClose: () => void;
  onSaved: (plan: InstallmentPlan) => void;
}

/**
 * Da de alta una compra a meses sin intereses (sección 9.3). La compra cuenta completa como
 * gasto en su mes y Konto genera las mensualidades en los cortes siguientes; la última absorbe
 * los centavos del redondeo. Muestra la mensualidad mientras se escribe.
 */
export function InstallmentPlanDialog({
  space,
  card,
  options,
  onClose,
  onSaved,
}: InstallmentPlanDialogProps) {
  const [description, setDescription] = useState("");
  const [date, setDate] = useState(todayInZone(space.timezone));
  const [total, setTotal] = useState("");
  const [months, setMonths] = useState("12");
  const [offset, setOffset] = useState("0");
  const [categoryId, setCategoryId] = useState("");
  const [personId, setPersonId] = useState("");
  const [plasticId, setPlasticId] = useState("");
  const [notes, setNotes] = useState("");
  const submit = useSubmit();
  const plastics = (card.plastics ?? []).filter((plastic) => plastic.archived_at === null);
  const totalCents = parseAmount(total);
  const monthCount = Number.parseInt(months, 10);
  const validMonths =
    Number.isInteger(monthCount) && monthCount >= MIN_MONTHS && monthCount <= MAX_MONTHS;

  /** Revisa el total y los meses y da de alta el plan. */
  const handleSubmit = () => {
    const problems: Record<string, string> = {};
    if (totalCents === null || totalCents === 0) {
      problems.total_cents = "Escribe el total de la compra, como 12000.00.";
    }
    if (!validMonths) {
      problems.months = `Los meses van de ${MIN_MONTHS} a ${MAX_MONTHS}.`;
    }
    if (totalCents === null || Object.keys(problems).length > 0) {
      submit.fail(problems);
      return;
    }
    void submit.run(async () => {
      onSaved(
        await createInstallmentPlan(space.id, card.id, {
          date,
          description: description.trim(),
          notes: notes.trim(),
          total_cents: totalCents,
          months: monthCount,
          first_statement_offset: Number(offset),
          category_id: categoryId,
          person_id: personId,
          plastic_id: plasticId,
        }),
      );
    });
  };

  return (
    <Dialog
      title={`Compra a meses sin intereses en ${card.name}`}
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
            label="Descripción"
            value={description}
            onValueChange={setDescription}
            maxLength={500}
            autoComplete="off"
            placeholder="Comercio o artículo"
            error={submit.fields.description}
          />
          <Field
            label="Día de la compra"
            type="date"
            value={date}
            onValueChange={setDate}
            error={submit.fields.date}
          />
          <Field
            label={`Total (${card.currency})`}
            value={total}
            onValueChange={setTotal}
            inputMode="decimal"
            autoComplete="off"
            error={submit.fields.total_cents}
          />
          <Field
            label="Meses"
            type="number"
            min={MIN_MONTHS}
            max={MAX_MONTHS}
            value={months}
            onValueChange={setMonths}
            hint={scheduleText(totalCents, monthCount, card.currency, space.base_currency)}
            error={submit.fields.months}
          />
          <SelectField
            label="Primera mensualidad"
            value={offset}
            options={OFFSET_OPTIONS}
            onValueChange={setOffset}
            hint="Revisa en tu estado de cuenta en qué corte aparece la primera mensualidad."
            error={submit.fields.first_statement_offset}
          />
          <SelectField
            label="Categoría"
            value={categoryId}
            options={[
              { value: "", label: "Automática (reglas)" },
              ...categoryOptions(options.categories, "expense"),
            ]}
            onValueChange={setCategoryId}
            error={submit.fields.category_id}
          />
          {plastics.length > 0 && (
            <SelectField
              label="Plástico"
              value={plasticId}
              options={[
                { value: "", label: "Sin indicar" },
                ...plastics.map((plastic) => ({
                  value: plastic.id,
                  label: [plastic.person_name, plastic.last4 ?? ""]
                    .filter((part) => part !== "")
                    .join(" · "),
                })),
              ]}
              onValueChange={setPlasticId}
              error={submit.fields.plastic_id}
            />
          )}
          <SelectField
            label="Persona"
            value={personId}
            options={[
              { value: "", label: "Automática (plástico o quien captura)" },
              ...personOptions(options.people),
            ]}
            onValueChange={setPersonId}
            error={submit.fields.person_id}
          />
          <Field
            label="Notas"
            value={notes}
            onValueChange={setNotes}
            maxLength={2000}
            autoComplete="off"
            error={submit.fields.notes}
          />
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
            Dar de alta
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
