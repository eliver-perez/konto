import { useState } from "react";

import { Button } from "../../components/Button";
import { Dialog, DialogBody, DialogFooter } from "../../components/Dialog";
import { Field } from "../../components/Field";
import { Form } from "../../components/Form";
import { FormError } from "../../components/FormError";
import { SelectField, type SelectOption } from "../../components/SelectField";
import type { LedgerOptions } from "../../hooks/useLedgerOptions";
import { useSubmit } from "../../hooks/useSubmit";
import { todayInZone } from "../../lib/dates";
import { createTransaction, updateTransaction } from "../../lib/ledgerEndpoints";
import {
  accountOptions,
  categoryOptions,
  personOptions,
  sourceOptions,
} from "../../lib/ledgerOptions";
import type { Account, Transaction } from "../../lib/ledgerTypes";
import type { Space } from "../../lib/types";
import {
  type BusinessChoice,
  impliedRate,
  initialForm,
  type PlainType,
  readForm,
  type TransactionForm,
} from "./transactionForm";

/** Opciones del tipo de movimiento. */
const TYPE_OPTIONS: ReadonlyArray<SelectOption<PlainType>> = [
  { value: "expense", label: "Gasto" },
  { value: "income", label: "Ingreso" },
  { value: "refund", label: "Devolución" },
];

/** Propiedades de TransactionDialog. */
interface TransactionDialogProps {
  space: Space;
  /** Cuentas, categorías, personas, fuentes y monedas del espacio. */
  options: LedgerOptions;
  /** Movimiento a editar. Sin él, el diálogo captura uno nuevo. */
  transaction?: Transaction;
  /** Cuenta con la que arranca un alta (por ejemplo, la del filtro de la lista). */
  initialAccountId?: string;
  onClose: () => void;
  onSaved: (transaction: Transaction) => void;
}

/** Cuenta con la que arranca un alta: la pedida si está en uso o, si no, el efectivo. */
function defaultAccount(accounts: ReadonlyArray<Account>, wanted: string): string {
  const active = accounts.filter((account) => account.archived_at === null);
  if (active.some((account) => account.id === wanted)) {
    return wanted;
  }
  return active.find((account) => account.kind === "cash")?.id ?? "";
}

/**
 * Captura completa de un gasto, un ingreso o una devolución (sección 8.2), y su edición: cuenta,
 * fecha, descripción, importe, moneda, categoría, persona, plástico, negocio o personal y notas.
 * En el alta, lo que se deja vacío lo proponen las reglas, la fuente de ingreso o el plástico
 * (D-041, D-042). Si la operación fue en otra moneda, se escriben los dos importes y el tipo de
 * cambio sale de ellos (sección 8.3).
 */
export function TransactionDialog({
  space,
  options,
  transaction,
  initialAccountId = "",
  onClose,
  onSaved,
}: TransactionDialogProps) {
  const editing = transaction !== undefined;
  const [form, setForm] = useState<TransactionForm>(() =>
    initialForm(transaction, {
      accountId: defaultAccount(options.accounts, initialAccountId),
      date: todayInZone(space.timezone),
    }),
  );
  const submit = useSubmit();
  const account = options.accounts.find((item) => item.id === form.accountId);
  const accountCurrency = account?.currency ?? space.base_currency;
  const foreign = form.currency !== "" && form.currency !== accountCurrency;
  const plastics = (account?.plastics ?? []).filter(
    (plastic) => plastic.archived_at === null || plastic.id === transaction?.plastic_id,
  );
  const rate = foreign ? impliedRate(form) : null;

  /** Cambia un campo del formulario. */
  const set = <Key extends keyof TransactionForm>(key: Key, value: TransactionForm[Key]) => {
    setForm((current) => ({ ...current, [key]: value }));
  };

  /** Cambia el tipo; la categoría y la fuente de otro tipo ya no sirven. */
  const handleType = (type: PlainType) => {
    setForm((current) => {
      const category = options.categories.find((item) => item.id === current.categoryId);
      const kind = type === "income" ? "income" : "expense";
      return {
        ...current,
        type,
        categoryId: category?.kind === kind ? current.categoryId : "",
        incomeSourceId: type === "income" ? current.incomeSourceId : "",
      };
    });
  };

  /** Cambia la cuenta; el plástico es de la cuenta anterior y se quita. */
  const handleAccount = (accountId: string) => {
    setForm((current) => ({ ...current, accountId, plasticId: "" }));
  };

  /**
   * Elige la fuente de un ingreso. En el alta pone la cuenta de la fuente (si sigue en uso) y
   * su categoría si todavía no se eligió una, para que se vea lo que se va a guardar.
   */
  const handleSource = (sourceId: string) => {
    const source = options.sources.find((item) => item.id === sourceId);
    const sourceAccount = options.accounts.find(
      (item) => item.id === source?.account_id && item.archived_at === null,
    );
    setForm((current) => ({
      ...current,
      incomeSourceId: sourceId,
      accountId: !editing && sourceAccount !== undefined ? sourceAccount.id : current.accountId,
      categoryId:
        !editing && current.categoryId === "" && source?.category_id
          ? source.category_id
          : current.categoryId,
    }));
  };

  /** Revisa los importes y manda el alta o la edición. */
  const handleSubmit = () => {
    const reading = readForm(form, account, editing);
    if (reading.problems !== null) {
      submit.fail(reading.problems);
      return;
    }
    void submit.run(async () => {
      onSaved(
        transaction === undefined
          ? await createTransaction(space.id, reading.input)
          : await updateTransaction(space.id, transaction.id, reading.input),
      );
    });
  };

  const categoryKind = form.type === "income" ? "income" : "expense";
  const emptyCategory = editing
    ? form.type === "income"
      ? "Ninguna"
      : "Sin categoría"
    : "Automática (reglas o fuente)";
  const currencyOptions = options.currencies
    .filter((item) => item.active || item.code === form.currency || item.code === accountCurrency)
    .map((item) => ({
      value: item.code === accountCurrency ? "" : item.code,
      label:
        item.code === accountCurrency
          ? `${item.code} · la de la cuenta`
          : `${item.code} · ${item.name}`,
    }));

  return (
    <Dialog
      title={editing ? "Editar movimiento" : "Capturar movimiento"}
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
            label="Tipo"
            value={form.type}
            options={TYPE_OPTIONS}
            onValueChange={handleType}
            error={submit.fields.type}
          />
          <Field
            label={foreign ? `Importe cobrado en ${accountCurrency}` : "Importe"}
            value={form.amount}
            onValueChange={(value) => set("amount", value)}
            inputMode="decimal"
            autoComplete="off"
            hint={foreign ? "Lo que cobró o abonó la cuenta." : undefined}
            error={submit.fields.amount_cents}
          />
          <SelectField
            label="Cuenta"
            value={form.accountId}
            options={[
              { value: "", label: "Elige la cuenta" },
              ...accountOptions(options.accounts, transaction?.account_id),
            ]}
            onValueChange={handleAccount}
            error={submit.fields.account_id}
          />
          <SelectField
            label="Moneda de la operación"
            value={foreign ? form.currency : ""}
            options={currencyOptions}
            onValueChange={(value) => set("currency", value)}
            error={submit.fields.currency}
          />
          {foreign && (
            <Field
              label={`Importe en ${form.currency}`}
              value={form.originalAmount}
              onValueChange={(value) => set("originalAmount", value)}
              inputMode="decimal"
              autoComplete="off"
              hint={
                rate === null
                  ? "El tipo de cambio sale de los dos importes."
                  : `Tipo de cambio: 1 ${form.currency} = ${rate} ${accountCurrency}.`
              }
              error={submit.fields.original_amount_cents}
            />
          )}
          <Field
            label="Fecha"
            type="date"
            value={form.date}
            onValueChange={(value) => set("date", value)}
            error={submit.fields.date}
          />
          <Field
            label="Descripción"
            value={form.description}
            onValueChange={(value) => set("description", value)}
            maxLength={500}
            autoComplete="off"
            placeholder="Comercio o concepto"
            error={submit.fields.description}
          />
          {form.type === "income" && (
            <SelectField
              label="Fuente de ingreso"
              value={form.incomeSourceId}
              options={[
                { value: "", label: "Sin fuente" },
                ...sourceOptions(options.sources, transaction?.income_source_id ?? ""),
              ]}
              onValueChange={handleSource}
              error={submit.fields.income_source_id}
            />
          )}
          <SelectField
            label="Categoría"
            value={form.categoryId}
            options={[
              { value: "", label: emptyCategory },
              ...categoryOptions(options.categories, categoryKind, transaction?.category_id ?? ""),
            ]}
            onValueChange={(value) => set("categoryId", value)}
            error={submit.fields.category_id}
          />
          {account?.kind === "credit_card" && plastics.length > 0 && (
            <SelectField
              label="Plástico"
              value={form.plasticId}
              options={[
                { value: "", label: "Sin indicar" },
                ...plastics.map((plastic) => ({
                  value: plastic.id,
                  label: [
                    plastic.person_name,
                    plastic.last4 ?? "",
                    plastic.is_additional ? "adicional" : "titular",
                  ]
                    .filter((part) => part !== "")
                    .join(" · "),
                })),
              ]}
              onValueChange={(value) => set("plasticId", value)}
              error={submit.fields.plastic_id}
            />
          )}
          <SelectField
            label="Persona"
            value={form.personId}
            options={[
              {
                value: "",
                label: editing ? "Ninguna" : "Automática (plástico o quien captura)",
              },
              ...personOptions(options.people, transaction?.person_id ?? ""),
            ]}
            onValueChange={(value) => set("personId", value)}
            error={submit.fields.person_id}
          />
          <SelectField<BusinessChoice>
            label="Negocio o personal"
            value={form.business}
            options={[
              ...(editing ? [] : [{ value: "" as const, label: "Automático (reglas o fuente)" }]),
              { value: "personal", label: "Personal" },
              { value: "business", label: "Negocio" },
            ]}
            onValueChange={(value) => set("business", value)}
            error={submit.fields.is_business}
          />
          <Field
            label="Notas"
            value={form.notes}
            onValueChange={(value) => set("notes", value)}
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
            {editing ? "Guardar" : "Capturar"}
          </Button>
        </DialogFooter>
      </Form>
    </Dialog>
  );
}
