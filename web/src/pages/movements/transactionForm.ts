// Estado y validación del formulario de captura completa de un movimiento (gasto, ingreso o
// devolución), separados del componente para que la regla de qué se manda se pueda probar sola.

import { centsToInput, parseAmount } from "../../lib/format";
import type { Account, Transaction, TransactionInput } from "../../lib/ledgerTypes";

/** Tipos que se capturan con el formulario completo. */
export type PlainType = "expense" | "income" | "refund";

/** Marca de negocio elegida: vacía en el alta deja que decidan las reglas o la fuente. */
export type BusinessChoice = "" | "personal" | "business";

/** Lo que el usuario lleva escrito en el formulario. Los importes, como texto. */
export interface TransactionForm {
  type: PlainType;
  accountId: string;
  date: string;
  description: string;
  notes: string;
  /** Importe en la moneda de la cuenta: lo que cobró o abonó. */
  amount: string;
  /** Moneda de la operación; vacía es la de la cuenta. */
  currency: string;
  /** Importe en la moneda de la operación, si es otra. */
  originalAmount: string;
  categoryId: string;
  personId: string;
  plasticId: string;
  incomeSourceId: string;
  business: BusinessChoice;
}

/** Arma el formulario: vacío para un alta, o con los datos del movimiento que se edita. */
export function initialForm(
  transaction: Transaction | undefined,
  defaults: { accountId: string; date: string },
): TransactionForm {
  if (transaction === undefined) {
    return {
      type: "expense",
      accountId: defaults.accountId,
      date: defaults.date,
      description: "",
      notes: "",
      amount: "",
      currency: "",
      originalAmount: "",
      categoryId: "",
      personId: "",
      plasticId: "",
      incomeSourceId: "",
      business: "",
    };
  }
  return {
    type: transaction.type as PlainType,
    accountId: transaction.account_id,
    date: transaction.date,
    description: transaction.description,
    notes: transaction.notes,
    amount: centsToInput(transaction.amount_cents),
    currency: transaction.original_currency ?? "",
    originalAmount: centsToInput(transaction.original_amount_cents),
    categoryId: transaction.category_id ?? "",
    personId: transaction.person_id ?? "",
    plasticId: transaction.plastic_id ?? "",
    incomeSourceId: transaction.income_source_id ?? "",
    business: transaction.is_business ? "business" : "personal",
  };
}

/** Resultado de leer el formulario: los datos para la API o los problemas por campo. */
export type FormReading =
  { input: TransactionInput; problems: null } | { input: null; problems: Record<string, string> };

/**
 * Convierte el formulario en los datos que recibe la API. Revisa en el navegador solo lo que
 * no se puede mandar (importes ilegibles); lo demás lo valida el servidor. En la edición se
 * manda todo, como pide la API (D-038); en el alta, lo vacío deja que el servidor proponga.
 */
export function readForm(
  form: TransactionForm,
  account: Account | undefined,
  editing: boolean,
): FormReading {
  const problems: Record<string, string> = {};
  const amount = parseAmount(form.amount);
  if (amount === null || amount === 0) {
    problems.amount_cents = "Escribe un importe mayor que cero, como 245.50.";
  }
  const foreign = form.currency !== "" && form.currency !== account?.currency;
  const original = foreign ? parseAmount(form.originalAmount) : null;
  if (foreign && (original === null || original === 0)) {
    problems.original_amount_cents = `Escribe el importe en ${form.currency}.`;
  }
  if (Object.keys(problems).length > 0) {
    return { input: null, problems };
  }

  const input: TransactionInput = {
    type: form.type,
    account_id: form.accountId,
    date: form.date,
    description: form.description.trim(),
    notes: form.notes.trim(),
    amount_cents: amount ?? 0,
    currency: foreign ? form.currency : "",
    category_id: form.categoryId,
    person_id: form.personId,
    plastic_id: account?.kind === "credit_card" ? form.plasticId : "",
    income_source_id: form.type === "income" ? form.incomeSourceId : "",
  };
  if (foreign && original !== null) {
    input.original_amount_cents = original;
  }
  if (form.business !== "") {
    input.is_business = form.business === "business";
  }
  if (!editing) {
    input.source = "manual";
  }
  return { input, problems: null };
}

/**
 * Tipo de cambio que resulta de los dos importes, para mostrarlo mientras se escribe: unidades
 * de la moneda de la cuenta por 1 de la moneda de la operación. null si falta un importe.
 */
export function impliedRate(form: TransactionForm): string | null {
  const amount = parseAmount(form.amount);
  const original = parseAmount(form.originalAmount);
  if (amount === null || original === null || amount === 0 || original === 0) {
    return null;
  }
  return (amount / original).toFixed(4);
}
