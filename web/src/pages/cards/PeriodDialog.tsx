import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { useSubmit } from "../../hooks/useSubmit";
import { formatDate } from "../../lib/dates";
import { centsToInput, parseAmount } from "../../lib/format";
import { updateCardPeriod } from "../../lib/ledgerEndpoints";
import type { CardPeriod, CardPeriodInput } from "../../lib/ledgerTypes";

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

/** Propiedades de PeriodDialog. */
interface PeriodDialogProps {
  spaceId: string;
  accountId: string;
  period: CardPeriod;
  onClose: () => void;
  onSaved: (period: CardPeriod) => void;
}

/**
 * Datos del estado de cuenta de un periodo ya cortado (sección 9.2): saldo al corte, pago
 * para no generar intereses, pago mínimo, intereses y comisiones. Un campo vacío queda sin
 * capturar; con el pago para no generar intereses, el estado del periodo deja de ser estimado.
 */
export function PeriodDialog({ spaceId, accountId, period, onClose, onSaved }: PeriodDialogProps) {
  const [amounts, setAmounts] = useState<Record<AmountKey, string>>(() => ({
    statement_balance_cents: centsToInput(period.statement_balance_cents),
    no_interest_payment_cents: centsToInput(period.no_interest_payment_cents),
    minimum_payment_cents: centsToInput(period.minimum_payment_cents),
    interest_charged_cents: centsToInput(period.interest_charged_cents),
    fees_charged_cents: centsToInput(period.fees_charged_cents),
  }));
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
              hint={
                field.key === "statement_balance_cents"
                  ? "Negativo si quedó saldo a favor."
                  : undefined
              }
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
