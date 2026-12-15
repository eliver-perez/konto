import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { Notice } from "../../components/Notice";
import { SelectField } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { todayInZone } from "../../lib/dates";
import { centsToInput, parseAmount } from "../../lib/format";
import { createTransfer, updateTransfer } from "../../lib/ledgerEndpoints";
import { TRANSFER_KIND_LABELS } from "../../lib/ledgerLabels";
import { accountOptions } from "../../lib/ledgerOptions";
import type { Account, Transfer, TransferInput, TransferKind } from "../../lib/ledgerTypes";
import type { Space } from "../../lib/types";

/** Propiedades de TransferDialog. */
interface TransferDialogProps {
  space: Space;
  options: LedgerOptions;
  /** Transferencia a editar. Sin ella, el diálogo captura una nueva. */
  transfer?: Transfer;
  onClose: () => void;
  onSaved: (transfer: Transfer) => void;
}

/** Clase de transferencia que resulta de las dos cuentas, igual que en el servidor (D-040). */
function kindOf(from: Account | undefined, to: Account | undefined): TransferKind | null {
  if (from === undefined || to === undefined) {
    return null;
  }
  if (to.kind === "credit_card") {
    return "card_payment";
  }
  return to.kind === "cash" && from.kind !== "cash" ? "cash_withdrawal" : "transfer";
}

/**
 * Captura o edita una transferencia entre cuentas del espacio: un pago de tarjeta si el destino
 * es una tarjeta, un retiro si va de una cuenta al efectivo (sección 8.1). Son dos movimientos
 * ligados que no cuentan como gasto ni como ingreso. Si las cuentas tienen monedas distintas,
 * se escribe también cuánto llegó.
 */
export function TransferDialog({
  space,
  options,
  transfer,
  onClose,
  onSaved,
}: TransferDialogProps) {
  const [fromId, setFromId] = useState(transfer?.from.account_id ?? "");
  const [toId, setToId] = useState(transfer?.to.account_id ?? "");
  const [date, setDate] = useState(transfer?.from.date ?? todayInZone(space.timezone));
  const [amount, setAmount] = useState(centsToInput(transfer?.from.amount_cents));
  const [toAmount, setToAmount] = useState(centsToInput(transfer?.to.amount_cents));
  const [description, setDescription] = useState(transfer?.from.description ?? "");
  const [notes, setNotes] = useState(transfer?.from.notes ?? "");
  const submit = useSubmit();
  const from = options.accounts.find((account) => account.id === fromId);
  const to = options.accounts.find((account) => account.id === toId);
  const kind = kindOf(from, to);
  const twoCurrencies = from !== undefined && to !== undefined && from.currency !== to.currency;

  /** Revisa los importes y manda el alta o la edición. */
  const handleSubmit = () => {
    const problems: Record<string, string> = {};
    const cents = parseAmount(amount);
    if (cents === null || cents === 0) {
      problems.amount_cents = "Escribe un importe mayor que cero, como 1500.00.";
    }
    const toCents = twoCurrencies ? parseAmount(toAmount) : null;
    if (twoCurrencies && (toCents === null || toCents === 0)) {
      problems.to_amount_cents = `Escribe cuánto entró, en ${to?.currency ?? ""}.`;
    }
    if (Object.keys(problems).length > 0) {
      submit.fail(problems);
      return;
    }
    const input: TransferInput = {
      from_account_id: fromId,
      to_account_id: toId,
      date,
      amount_cents: cents ?? 0,
      description: description.trim(),
      notes: notes.trim(),
    };
    if (twoCurrencies && toCents !== null) {
      input.to_amount_cents = toCents;
    }
    void submit.run(async () => {
      onSaved(
        transfer === undefined
          ? await createTransfer(space.id, input)
          : await updateTransfer(space.id, transfer.id, input),
      );
    });
  };

  return (
    <Dialog
      title={transfer === undefined ? "Capturar transferencia" : "Editar transferencia"}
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
            label="Sale de"
            value={fromId}
            options={[
              { value: "", label: "Elige la cuenta" },
              ...accountOptions(options.accounts, transfer?.from.account_id),
            ]}
            onValueChange={setFromId}
            error={submit.fields.from_account_id}
          />
          <SelectField
            label="Entra a"
            value={toId}
            options={[
              { value: "", label: "Elige la cuenta" },
              ...accountOptions(options.accounts, transfer?.to.account_id),
            ]}
            onValueChange={setToId}
            error={submit.fields.to_account_id}
          />
          {kind !== null && (
            <Notice>
              Se guarda como <strong>{TRANSFER_KIND_LABELS[kind].toLowerCase()}</strong>: no cuenta
              como gasto ni como ingreso.
            </Notice>
          )}
          <Field
            label={twoCurrencies ? `Importe que salió, en ${from.currency}` : "Importe"}
            value={amount}
            onValueChange={setAmount}
            inputMode="decimal"
            autoComplete="off"
            error={submit.fields.amount_cents}
          />
          {twoCurrencies && (
            <Field
              label={`Importe que entró, en ${to.currency}`}
              value={toAmount}
              onValueChange={setToAmount}
              inputMode="decimal"
              autoComplete="off"
              error={submit.fields.to_amount_cents}
            />
          )}
          <Field
            label="Fecha"
            type="date"
            value={date}
            onValueChange={setDate}
            error={submit.fields.date}
          />
          <Field
            label="Descripción"
            value={description}
            onValueChange={setDescription}
            maxLength={500}
            autoComplete="off"
            hint="Opcional."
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
            {transfer === undefined ? "Capturar" : "Guardar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
