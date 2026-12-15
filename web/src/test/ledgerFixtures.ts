// Datos sintéticos de finanzas para las pruebas del frontend: cuentas, categorías, reglas y
// movimientos inventados de un espacio de ejemplo. No son datos reales.

import type {
  Account,
  Bank,
  Catalog,
  Category,
  Currency,
  IncomeSource,
  Plastic,
  Rule,
  Transaction,
} from "../lib/ledgerTypes";

/** Arma un banco del catálogo. Por omisión, un banco de ejemplo activo. */
export function bankOf(changes: Partial<Bank> = {}): Bank {
  return {
    id: "b-norte",
    name: "Banco del Norte de Ejemplo",
    short_name: "Banco Norte",
    active: true,
    sort_order: 10,
    ...changes,
  };
}

/** Arma una moneda del catálogo. Por omisión, el peso mexicano. */
export function currencyOf(changes: Partial<Currency> = {}): Currency {
  return {
    code: "MXN",
    name: "Peso mexicano",
    symbol: "$",
    decimals: 2,
    active: true,
    sort_order: 10,
    ...changes,
  };
}

/** Catálogo de ejemplo: un banco y dos monedas activas. */
export function catalogOf(changes: Partial<Catalog> = {}): Catalog {
  return {
    banks: [bankOf()],
    currencies: [
      currencyOf(),
      currencyOf({ code: "USD", name: "Dólar estadounidense", sort_order: 20 }),
    ],
    ...changes,
  };
}

/** Arma un plástico de tarjeta. Por omisión, el titular de Ana. */
export function plasticOf(changes: Partial<Plastic> = {}): Plastic {
  return {
    id: "pl-ana",
    account_id: "a-oro",
    person_id: "p-ana",
    person_name: "Ana Ejemplo",
    last4: "1111",
    is_additional: false,
    label: null,
    archived_at: null,
    ...changes,
  };
}

/** Arma una cuenta. Por omisión, una cuenta de débito en pesos con saldo. */
export function accountOf(changes: Partial<Account> = {}): Account {
  return {
    id: "a-nomina",
    kind: "debit",
    name: "Nómina",
    bank_id: "b-norte",
    bank_name: "Banco Norte",
    bank_other_name: null,
    last4: "4321",
    currency: "MXN",
    opening_balance_cents: 1_000_000,
    opening_date: "2026-11-01",
    owner_person_id: null,
    color: "blue",
    credit_limit_cents: null,
    statement_day: null,
    payment_due_rule: null,
    payment_due_days: null,
    payment_due_day: null,
    archived_at: null,
    balance_cents: 850_000,
    plastics: null,
    ...changes,
  };
}

/** El efectivo del espacio, que se crea con él. */
export function cashOf(changes: Partial<Account> = {}): Account {
  return accountOf({
    id: "a-efectivo",
    kind: "cash",
    name: "Efectivo",
    bank_id: null,
    bank_name: "",
    last4: null,
    opening_balance_cents: 0,
    color: "green",
    balance_cents: 50_000,
    ...changes,
  });
}

/** Una tarjeta de crédito con el plástico titular de Ana. */
export function cardOf(changes: Partial<Account> = {}): Account {
  return accountOf({
    id: "a-oro",
    kind: "credit_card",
    name: "Oro",
    last4: "1111",
    opening_balance_cents: 0,
    color: "orange",
    credit_limit_cents: 5_000_000,
    statement_day: 5,
    payment_due_rule: "days_after_statement",
    payment_due_days: 20,
    balance_cents: 120_000,
    plastics: [plasticOf()],
    ...changes,
  });
}

/** Arma una categoría. Por omisión, una categoría principal de gasto. */
export function categoryOf(changes: Partial<Category> = {}): Category {
  return {
    id: "c-comida",
    parent_id: null,
    name: "Comida",
    kind: "expense",
    color: "orange",
    icon: null,
    is_system: false,
    system_key: null,
    sort_order: 10,
    archived_at: null,
    ...changes,
  };
}

/** Categorías de ejemplo: un árbol de gasto, una de sistema y una de ingreso. */
export function categoriesOf(): Category[] {
  return [
    categoryOf(),
    categoryOf({ id: "c-super", parent_id: "c-comida", name: "Súper", sort_order: 10 }),
    categoryOf({
      id: "c-restaurantes",
      parent_id: "c-comida",
      name: "Restaurantes",
      sort_order: 20,
    }),
    categoryOf({ id: "c-transporte", name: "Transporte", color: "blue", sort_order: 20 }),
    categoryOf({
      id: "c-sin-registrar",
      name: "Sin registrar",
      color: "gray",
      is_system: true,
      system_key: "unrecorded",
      sort_order: 900,
    }),
    categoryOf({
      id: "c-viejos",
      name: "Gastos viejos",
      archived_at: "2026-12-01T18:00:00Z",
      sort_order: 30,
    }),
    categoryOf({ id: "c-sueldo", name: "Sueldo", kind: "income", color: "green" }),
  ];
}

/** Arma una regla de categorización. Por omisión, «contiene OXXO» propone Súper. */
export function ruleOf(changes: Partial<Rule> = {}): Rule {
  return {
    id: "r-oxxo",
    match_type: "contains",
    pattern: "OXXO",
    account_id: null,
    account_name: "",
    category_id: "c-super",
    category_name: "Súper",
    category_kind: "expense",
    person_id: null,
    person_name: "",
    is_business: null,
    priority: 10,
    hits: 3,
    created_from: "manual",
    created_at: "2026-12-10T18:00:00Z",
    ...changes,
  };
}

/** Arma una fuente de ingreso. Por omisión, el sueldo quincenal a la nómina. */
export function incomeSourceOf(changes: Partial<IncomeSource> = {}): IncomeSource {
  return {
    id: "s-sueldo",
    name: "Sueldo",
    expected_amount_cents: 1_500_000,
    frequency: "biweekly",
    expected_day: 15,
    is_business: false,
    category_id: "c-sueldo",
    category_name: "Sueldo",
    account_id: "a-nomina",
    account_name: "Nómina",
    archived_at: null,
    created_at: "2026-12-01T18:00:00Z",
    ...changes,
  };
}

/** Arma un movimiento. Por omisión, un gasto en el súper pagado con la nómina. */
export function transactionOf(changes: Partial<Transaction> = {}): Transaction {
  return {
    id: "t-super",
    account_id: "a-nomina",
    account_name: "Nómina",
    account_kind: "debit",
    account_currency: "MXN",
    date: "2026-12-12",
    description: "OXXO SUC 123",
    merchant_key: "OXXO",
    notes: "",
    direction: "out",
    amount_cents: 15_050,
    original_currency: null,
    original_amount_cents: null,
    exchange_rate: null,
    type: "expense",
    category_id: "c-super",
    category_name: "Súper",
    category_color: "orange",
    person_id: "p-ana",
    person_name: "Ana Ejemplo",
    plastic_id: null,
    income_source_id: null,
    income_source_name: "",
    is_business: false,
    source: "manual",
    status: "confirmed",
    transfer_id: null,
    transfer_kind: "",
    counterpart_account_id: null,
    counterpart_account_name: "",
    created_by: "u-ana",
    created_by_name: "Ana Ejemplo",
    created_at: "2026-12-12T18:00:00Z",
    updated_at: "2026-12-12T18:00:00Z",
    deleted_at: null,
    can_edit: true,
    ...changes,
  };
}
