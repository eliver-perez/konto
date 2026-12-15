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
import { accountOptions } from "../../lib/ledgerOptions";
import type { Category, Transaction } from "../../lib/ledgerTypes";
import { QuickCategoryGrid } from "./QuickCategoryGrid";

/** Propiedades de QuickExpenseForm. */
interface QuickExpenseFormProps {
  spaceId: string;
  options: LedgerOptions;
  /** Las 8 categorías de la captura rápida de quien captura. */
  categories: ReadonlyArray<Category>;
  /** Cuenta con la que arranca: el efectivo. */
  defaultAccountId: string;
  onSaved: (transaction: Transaction) => void;
}

/**
 * Captura rápida de un gasto (sección 8.2): importe, una de las 8 categorías como botón, cuenta
 * (el efectivo por omisión) y, si se quiere, la descripción. La fecha es hoy y la persona, la
 * de quien captura. Después de guardar se limpia y conserva la cuenta, para capturar otro.
 */
export function QuickExpenseForm({
  spaceId,
  options,
  categories,
  defaultAccountId,
  onSaved,
}: QuickExpenseFormProps) {
  const [amount, setAmount] = useState("");
  const [categoryId, setCategoryId] = useState("");
  const [accountId, setAccountId] = useState(defaultAccountId);
  const [description, setDescription] = useState("");
  const submit = useSubmit();

  /** Revisa el importe, guarda el gasto y limpia el formulario. */
  const handleSubmit = () => {
    const cents = parseAmount(amount);
    if (cents === null || cents === 0) {
      submit.fail({ amount_cents: "Escribe un importe mayor que cero, como 245.50." });
      return;
    }
    void submit.run(async () => {
      const saved = await createTransaction(spaceId, {
        type: "expense",
        account_id: accountId,
        amount_cents: cents,
        category_id: categoryId,
        description: description.trim(),
        source: "quick",
      });
      setAmount("");
      setCategoryId("");
      setDescription("");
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
      <QuickCategoryGrid
        categories={categories}
        value={categoryId}
        onChange={setCategoryId}
        error={submit.fields.category_id}
      />
      <SelectField
        label="Cuenta"
        value={accountId}
        options={[{ value: "", label: "Elige la cuenta" }, ...accountOptions(options.accounts)]}
        onValueChange={setAccountId}
        error={submit.fields.account_id}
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
      <div className="quick-submit">
        <Button
          type="submit"
          block
          busy={submit.busy}
        >
          Guardar gasto
        </Button>
      </div>
    </Form>
  );
}
