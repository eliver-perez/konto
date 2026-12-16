import { useState } from "react";

import { Button } from "../../components/Button";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { parseAmount } from "../../lib/format";
import { createTransaction } from "../../lib/ledgerEndpoints";
import { accountOptions, sourceOptions } from "../../lib/ledgerOptions";
import type { Transaction } from "../../lib/ledgerTypes";

/** Propiedades de QuickIncomeForm. */
interface QuickIncomeFormProps {
  spaceId: string;
  options: LedgerOptions;
  /** Día de hoy en la zona del espacio. */
  today: string;
  /** Fuente con la que arranca, la que propone el servidor (D-046); vacía si no hay. */
  suggestedSourceId: string;
  /** Cuenta con la que arranca si la fuente no trae una: el efectivo. */
  defaultAccountId: string;
  onSaved: (transaction: Transaction) => void;
}

/**
 * Captura rápida de un ingreso (sección 8.2): importe, fuente, cuenta y fecha. Arranca con la
 * fuente que propone el servidor (D-046) y su cuenta. Elegir la fuente pone su cuenta; su
 * categoría y la marca de negocio las pone el servidor (D-042).
 */
export function QuickIncomeForm({
  spaceId,
  options,
  today,
  suggestedSourceId,
  defaultAccountId,
  onSaved,
}: QuickIncomeFormProps) {
  /** Cuenta donde se deposita una fuente, si sigue en uso; si no, ninguna. */
  const accountOfSource = (id: string | undefined): string | undefined => {
    const source = options.sources.find((item) => item.id === id);
    return options.accounts.find(
      (account) => account.id === source?.account_id && account.archived_at === null,
    )?.id;
  };

  const suggested = options.sources.find(
    (source) => source.id === suggestedSourceId && source.archived_at === null,
  );
  const [amount, setAmount] = useState("");
  const [sourceId, setSourceId] = useState(suggested?.id ?? "");
  const [accountId, setAccountId] = useState(
    () => accountOfSource(suggested?.id) ?? defaultAccountId,
  );
  const [date, setDate] = useState(today);
  const submit = useSubmit();

  /** Elige la fuente y, si se deposita en una cuenta en uso, la pone. */
  const handleSource = (value: string) => {
    setSourceId(value);
    const sourceAccount = accountOfSource(value);
    if (sourceAccount !== undefined) {
      setAccountId(sourceAccount);
    }
  };

  /** Revisa el importe, guarda el ingreso y limpia el importe. */
  const handleSubmit = () => {
    const cents = parseAmount(amount);
    if (cents === null || cents === 0) {
      submit.fail({ amount_cents: "Escribe un importe mayor que cero, como 15000.00." });
      return;
    }
    void submit.run(async () => {
      const saved = await createTransaction(spaceId, {
        type: "income",
        account_id: accountId,
        amount_cents: cents,
        income_source_id: sourceId,
        date,
        source: "quick",
      });
      setAmount("");
      onSaved(saved);
    });
  };

  return (
    <Form
      className="stack"
      onSubmit={handleSubmit}
    >
      <FormError error={submit.error} />
      <div className="quick-amount">
        <Field
          label="Importe"
          value={amount}
          onValueChange={setAmount}
          inputMode="decimal"
          autoComplete="off"
          placeholder="0.00"
          error={submit.fields.amount_cents}
        />
      </div>
      <SelectField
        label="Fuente"
        value={sourceId}
        options={[{ value: "", label: "Sin fuente" }, ...sourceOptions(options.sources)]}
        onValueChange={handleSource}
        error={submit.fields.income_source_id}
      />
      <SelectField
        label="Cuenta"
        value={accountId}
        options={[
          { value: "", label: "Elige la cuenta" },
          ...accountOptions(options.accounts, "", (account) => account.kind !== "credit_card"),
        ]}
        onValueChange={setAccountId}
        error={submit.fields.account_id}
      />
      <Field
        label="Fecha"
        type="date"
        value={date}
        onValueChange={setDate}
        error={submit.fields.date}
      />
      <div className="quick-submit">
        <Button
          type="submit"
          block
          busy={submit.busy}
        >
          Guardar ingreso
        </Button>
      </div>
    </Form>
  );
}
