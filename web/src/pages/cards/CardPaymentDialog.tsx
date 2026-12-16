import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import { useSubmit } from "../../hooks/useSubmit";
import { todayInZone } from "../../lib/dates";
import { centsToInput, parseAmount } from "../../lib/format";
import { createCardCredit, createTransfer } from "../../lib/ledgerEndpoints";
import { accountOptions } from "../../lib/ledgerOptions";
import type { Account, CardSummary } from "../../lib/ledgerTypes";
import type { Space } from "../../lib/types";

/** Valor del origen «Fuera de Konto»: los identificadores de cuenta son UUID y no chocan. */
const OUTSIDE = "outside";

/** Propiedades de CardPaymentDialog. */
interface CardPaymentDialogProps {
  space: Space;
  card: CardSummary;
  /** Cuentas del espacio: se ofrecen las de débito y efectivo en uso de la misma moneda. */
  accounts: ReadonlyArray<Account>;
  onClose: () => void;
  /** Se llama al registrar el pago, con el texto del aviso. */
  onSaved: (text: string) => void;
}

/**
 * Registra un pago a la tarjeta (sección 9.2): una transferencia desde una cuenta de débito o
 * el efectivo, o un abono sin cuenta de origen si se pagó desde algo que no está en Konto. El
 * importe propuesto es lo que falta del último corte. Un pago desde otra moneda se captura como
 * transferencia en Movimientos, donde se escribe cuánto llegó.
 */
export function CardPaymentDialog({
  space,
  card,
  accounts,
  onClose,
  onSaved,
}: CardPaymentDialogProps) {
  const sources = accountOptions(
    accounts,
    "",
    (account) =>
      account.kind !== "credit_card" &&
      account.archived_at === null &&
      account.currency === card.currency,
  );
  const [fromId, setFromId] = useState(sources[0]?.value ?? OUTSIDE);
  const [date, setDate] = useState(todayInZone(space.timezone));
  const remaining = card.payment_period?.remaining_cents ?? 0;
  const [amount, setAmount] = useState(remaining > 0 ? centsToInput(remaining) : "");
  const [description, setDescription] = useState("");
  const [notes, setNotes] = useState("");
  const submit = useSubmit();

  /** Revisa el importe y registra la transferencia o el abono. */
  const handleSubmit = () => {
    const cents = parseAmount(amount);
    if (cents === null || cents === 0) {
      submit.fail({ amount_cents: "Escribe un importe mayor que cero, como 1500.00." });
      return;
    }
    void submit.run(async () => {
      if (fromId === OUTSIDE) {
        await createCardCredit(space.id, card.id, {
          date,
          amount_cents: cents,
          description: description.trim(),
          notes: notes.trim(),
        });
      } else {
        await createTransfer(space.id, {
          from_account_id: fromId,
          to_account_id: card.id,
          date,
          amount_cents: cents,
          description: description.trim(),
          notes: notes.trim(),
        });
      }
      onSaved(`Pago a ${card.name} registrado.`);
    });
  };

  return (
    <Dialog
      title={`Pagar ${card.name}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={handleSubmit}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <SelectField
            label="Desde"
            value={fromId}
            options={[
              ...sources,
              { value: OUTSIDE, label: "Fuera de Konto (otra cuenta o persona)" },
            ]}
            onValueChange={setFromId}
            hint={
              fromId === OUTSIDE
                ? "Baja la deuda de la tarjeta sin sacar dinero de ninguna cuenta de Konto."
                : undefined
            }
            error={submit.fields.from_account_id}
          />
          <Field
            label="Día"
            type="date"
            value={date}
            onValueChange={setDate}
            error={submit.fields.date}
          />
          <Field
            label={`Importe (${card.currency})`}
            value={amount}
            onValueChange={setAmount}
            inputMode="decimal"
            autoComplete="off"
            error={submit.fields.amount_cents}
          />
          <Field
            label="Descripción"
            value={description}
            onValueChange={setDescription}
            maxLength={500}
            autoComplete="off"
            placeholder="Pago de la tarjeta"
            error={submit.fields.description}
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
            Registrar pago
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
