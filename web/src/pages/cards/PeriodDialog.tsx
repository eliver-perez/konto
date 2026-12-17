import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import { centsToInput, formatMoney, parseAmount } from "../../lib/format";
import { updateCardPeriod } from "../../lib/ledgerEndpoints";
import type { CardPeriod, CardPeriodInput, PaymentSource } from "../../lib/ledgerTypes";

/** Importes del estado de cuenta, en el orden del formulario, con su etiqueta. */
const AMOUNT_FIELDS = [
  { key: "statement_balance_cents", label: "Saldo al corte", negative: true },
  { key: "no_interest_payment_cents", label: "Pago para no generar intereses", negative: false },
  { key: "minimum_payment_cents", label: "Pago mínimo", negative: false },
  { key: "interest_charged_cents", label: "Intereses cobrados", negative: false },
  { key: "fees_charged_cents", label: "Comisiones cobradas", negative: false },
] as const;

/** Nombre de un importe del estado de cuenta. */
type AmountKey = (typeof AMOUNT_FIELDS)[number]["key"];

/**
 * Origen de un importe del formulario: solo el pago mínimo y el pago para no generar intereses
 * tienen origen (D-062); los demás dan null.
 */
function sourceOf(period: CardPeriod, key: AmountKey): PaymentSource | null {
  if (key === "minimum_payment_cents") {
    return period.minimum_payment_source;
  }
  if (key === "no_interest_payment_cents") {
    return period.no_interest_payment_source;
  }
  return null;
}

/** Propiedades de PeriodDialog. */
interface PeriodDialogProps {
  spaceId: string;
  accountId: string;
  period: CardPeriod;
  /** Moneda de la tarjeta y del espacio, para escribir las estimaciones de Konto. */
  currency: string;
  baseCurrency: string;
  onClose: () => void;
  onSaved: (period: CardPeriod) => void;
}

/**
 * Datos del estado de cuenta de un periodo ya cortado (sección 9.2): saldo al corte, pago
 * para no generar intereses, pago mínimo, intereses y comisiones. Un campo vacío queda sin
 * capturar. Los dos pagos que estimó Konto empiezan vacíos, con la estimación como ayuda; al
 * escribirlos quedan confirmados y ya no se pueden dejar vacíos, solo corregir (D-062).
 */
export function PeriodDialog({
  spaceId,
  accountId,
  period,
  currency,
  baseCurrency,
  onClose,
  onSaved,
}: PeriodDialogProps) {
  const [amounts, setAmounts] = useState<Record<AmountKey, string>>(() => {
    const initial = {} as Record<AmountKey, string>;
    for (const field of AMOUNT_FIELDS) {
      const estimated = sourceOf(period, field.key) === "estimated";
      initial[field.key] = estimated ? "" : centsToInput(period[field.key]);
    }
    return initial;
  });

  /** Ayuda de un campo: la estimación de Konto, que el pago ya está confirmado o el signo. */
  const hintOf = (key: AmountKey): string | undefined => {
    const source = sourceOf(period, key);
    const cents = period[key];
    if (source === "estimated" && cents !== null) {
      return `Konto lo estima en ${formatMoney(cents, currency, baseCurrency)}. Escríbelo como viene en tu estado de cuenta.`;
    }
    if (source === "statement") {
      return "Leído del estado de cuenta importado.";
    }
    if (key === "statement_balance_cents") {
      return "Negativo si quedó saldo a favor.";
    }
    return undefined;
  };
  const [notes, setNotes] = useState(period.notes);
  const submit = useSubmit();

  /** Revisa los importes escritos y guarda los datos del periodo. */
  const handleSubmit = () => {
    const problems: Record<string, string> = {};
    const input: CardPeriodInput = {
      statement_balance_cents: null,
      no_interest_payment_cents: null,
      minimum_payment_cents: null,
      interest_charged_cents: null,
      fees_charged_cents: null,
      notes: notes.trim(),
    };
    for (const field of AMOUNT_FIELDS) {
      const text = amounts[field.key].trim();
      const source = sourceOf(period, field.key);
      if (text === "" && source !== null && source !== "estimated") {
        problems[field.key] =
          "Ya está confirmado: escribe el monto correcto; no vuelve a estimarse.";
        continue;
      }
      if (text === "") {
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
      onSaved(await updateCardPeriod(spaceId, accountId, period.id, input));
    });
  };

  return (
    <Dialog
      title={`Estado de cuenta del corte del ${formatDate(period.statement_date)}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <p className="muted">
            Copia los importes de tu estado de cuenta. Deja vacío lo que no aparezca.
          </p>
          {AMOUNT_FIELDS.map((field) => (
            <Field
              key={field.key}
              label={field.label}
              value={amounts[field.key]}
              onValueChange={(value) =>
                setAmounts((current) => ({ ...current, [field.key]: value }))
              }
              inputMode="decimal"
              autoComplete="off"
              hint={hintOf(field.key)}
              error={submit.fields[field.key]}
            />
          ))}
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
            Guardar
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
