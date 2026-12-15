import { useCallback, useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { Money } from "../../components/Money";
import { Notice } from "../../components/Notice";
import { useLoad } from "../../hooks/useLoad";
import { useSubmit } from "../../hooks/useSubmit";
import { todayInZone } from "../../lib/dates";
import { parseAmount } from "../../lib/format";
import { checkBalance, fetchBalance } from "../../lib/ledgerEndpoints";
import type { Account, BalanceCheck } from "../../lib/ledgerTypes";

/** Propiedades de BalanceCheckDialog. */
interface BalanceCheckDialogProps {
  spaceId: string;
  /** Zona horaria del espacio: su «hoy» es el día por omisión. */
  timeZone: string;
  baseCurrency: string;
  account: Account;
  onClose: () => void;
  /** Se llama con la verificación registrada. */
  onSaved: (check: BalanceCheck) => void;
}

/**
 * Verificación de saldo (sección 8.4): el usuario escribe el saldo real que ve en el banco (o
 * el efectivo que trae) y Konto muestra la diferencia con el saldo calculado de ese día.
 * Puede registrar solo la verificación o, además, el ajuste «Sin registrar» por la diferencia:
 * dinero que salió o entró sin capturarse. En una tarjeta, el saldo es lo que se debe.
 */
export function BalanceCheckDialog({
  spaceId,
  timeZone,
  baseCurrency,
  account,
  onClose,
  onSaved,
}: BalanceCheckDialogProps) {
  const [date, setDate] = useState(todayInZone(timeZone));
  const [real, setReal] = useState("");
  const submit = useSubmit();
  const loadBalance = useCallback(
    () => fetchBalance(spaceId, account.id, date),
    [spaceId, account.id, date],
  );
  const computed = useLoad(loadBalance);
  const realCents = parseAmount(real, true);
  const difference =
    realCents !== null && computed.data !== null ? realCents - computed.data.balance_cents : null;
  const isCard = account.kind === "credit_card";

  /** Registra la verificación, con o sin ajuste. */
  const record = (adjust: boolean) => {
    if (realCents === null) {
      submit.fail({ real_balance_cents: "Escribe el saldo real, como 1500.00." });
      return;
    }
    void submit.run(async () => {
      onSaved(
        await checkBalance(spaceId, account.id, {
          check_date: date,
          real_balance_cents: realCents,
          adjust,
        }),
      );
    });
  };

  return (
    <Dialog
      title={`Verificar saldo de ${account.name}`}
      onClose={onClose}
      busy={submit.busy}
    >
      <Form
        className="dialog__form"
        onSubmit={() => record(true)}
      >
        <DialogBody>
          <FormError error={submit.error} />
          <Field
            label="Día"
            type="date"
            value={date}
            onValueChange={setDate}
            error={submit.fields.check_date ?? computed.error?.fields.date}
          />
          <p>
            {isCard ? "Deuda según Konto: " : "Saldo según Konto: "}
            {computed.data !== null ? (
              <Money
                cents={computed.data.balance_cents}
                currency={account.currency}
                baseCurrency={baseCurrency}
              />
            ) : (
              "…"
            )}
          </p>
          <Field
            label={isCard ? "Deuda que ves en el banco" : "Saldo real"}
            value={real}
            onValueChange={setReal}
            inputMode="decimal"
            autoComplete="off"
            hint={account.kind === "cash" ? "El efectivo que traes." : undefined}
            error={submit.fields.real_balance_cents}
          />
          {difference !== null && difference === 0 && (
            <Notice tone="success">El saldo cuadra: no hay diferencia.</Notice>
          )}
          {difference !== null && difference !== 0 && (
            <Notice title="Hay una diferencia">
              <p>
                Diferencia:{" "}
                <Money
                  cents={difference}
                  currency={account.currency}
                  baseCurrency={baseCurrency}
                />
                .{" "}
                {difference < 0 !== isCard
                  ? "Salió dinero que no se capturó."
                  : "Entró dinero que no se capturó."}
              </p>
              <p>
                Al ajustar se registra un movimiento «Sin registrar» por la diferencia, para que el
                saldo cuadre. Se puede borrar después si encuentras lo que faltaba.
              </p>
            </Notice>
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
          {difference !== 0 && (
            <Button
              variant="secondary"
              disabled={submit.busy}
              onClick={() => record(false)}
            >
              Solo registrar
            </Button>
          )}
          <Button
            type="submit"
            busy={submit.busy}
          >
            {difference === 0 ? "Registrar" : "Registrar y ajustar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
