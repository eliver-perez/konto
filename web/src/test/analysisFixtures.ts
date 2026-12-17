// Datos sintéticos del análisis de la etapa 8 para las pruebas del frontend: series recurrentes,
// la vista de gastos fijos, las fugas del mes y los topes. Todo es inventado.

import type {
  Budget,
  BudgetList,
  FixedExpenses,
  Leaks,
  RecurringSeries,
} from "../lib/analysisTypes";

/** Arma una serie. Por omisión, Netflix sugerida: $219 al mes en la tarjeta Oro. */
export function seriesOf(changes: Partial<RecurringSeries> = {}): RecurringSeries {
  return {
    id: "r-netflix",
    name: "",
    merchant_key: "NETFLIX COM",
    account_id: "a-oro",
    account_name: "Oro",
    currency: "MXN",
    frequency: "monthly",
    typical_amount_cents: 21_900,
    last_amount_cents: 21_900,
    first_date: "2025-12-12",
    last_date: "2026-12-12",
    next_expected_date: "2027-01-12",
    charge_count: 13,
    status: "suggested",
    source: "detected",
    category_id: "c-comida",
    category_name: "Comida",
    category_color: "orange",
    monthly_cents: 21_900,
    overdue: false,
    lapsed: false,
    price_up: false,
    status_changed_at: null,
    created_at: "2026-12-14T18:00:00Z",
    ...changes,
  };
}

/**
 * Arma la vista de gastos fijos: la renta confirmada (atrasada), Netflix por confirmar, un
 * gimnasio ignorado y una pantalla a 12 MSI, con el ingreso esperado de $50,000.
 */
export function fixedOf(changes: Partial<FixedExpenses> = {}): FixedExpenses {
  return {
    month: "2026-12",
    currency: "MXN",
    series: [
      seriesOf({
        id: "r-renta",
        name: "Renta",
        merchant_key: "",
        account_id: null,
        account_name: "",
        typical_amount_cents: 1_200_000,
        last_amount_cents: null,
        monthly_cents: 1_200_000,
        status: "confirmed",
        source: "manual",
        next_expected_date: "2027-01-01",
        overdue: true,
      }),
    ],
    suggested: [seriesOf()],
    closed: [seriesOf({ id: "r-gym", merchant_key: "SMART FIT", status: "ignored" })],
    plans: [
      {
        plan_id: "m-pantalla",
        description: "Pantalla",
        account_id: "a-oro",
        account_name: "Oro",
        currency: "MXN",
        monthly_cents: 100_000,
        next_date: "2027-01-05",
        remaining_count: 12,
        ends_on: "2027-12-05",
      },
    ],
    series_monthly_cents: 1_200_000,
    installments_monthly_cents: 100_000,
    monthly_total_cents: 1_300_000,
    expected_income_cents: 5_000_000,
    share_percent: 26,
    unconverted: 0,
    ...changes,
  };
}

/**
 * Arma las fugas de diciembre: $1,500 sin registrar, $450 de intereses, 18 compras hormiga
 * (25 % más que el promedio), Netflix confirmado y Disney nuevo por confirmar, el súper arriba de
 * su promedio, café y antojos arriba de su tope, y 3 movimientos por identificar.
 */
export function leaksOf(changes: Partial<Leaks> = {}): Leaks {
  return {
    month: "2026-12",
    currency: "MXN",
    unrecorded_cents: 150_000,
    unrecorded_count: 1,
    interest_fees_cents: 45_000,
    interest_fees_count: 2,
    ant: {
      month: "2026-12",
      currency: "MXN",
      threshold_cents: 20_000,
      total_cents: 125_000,
      count: 18,
      previous_average_cents: 100_000,
      change_percent: 25,
      merchants: [
        { key: "OXXO", name: "OXXO", count: 12, total_cents: 80_000 },
        { key: "STARBUCKS", name: "STARBUCKS", count: 6, total_cents: 45_000 },
      ],
      categories: [
        { key: "c-comida", name: "Comida fuera", color: "orange", count: 18, total_cents: 125_000 },
      ],
      unconverted: 0,
    },
    recurring: {
      monthly_cents: 21_900,
      confirmed_count: 1,
      suggested_count: 1,
      new: [
        seriesOf({
          id: "r-disney",
          merchant_key: "DISNEY PLUS",
          typical_amount_cents: 15_900,
          first_date: "2026-10-06",
        }),
      ],
    },
    categories: [
      {
        category_id: "c-super",
        name: "Supermercado",
        color: "green",
        icon: "cart",
        spent_cents: 900_000,
        average_cents: 600_000,
        change_percent: 50,
        limit_cents: null,
        reasons: ["average"],
      },
      {
        category_id: "c-cafe",
        name: "Café y antojos",
        color: "orange",
        icon: "",
        spent_cents: 125_000,
        average_cents: 0,
        change_percent: null,
        limit_cents: 100_000,
        reasons: ["budget"],
      },
    ],
    to_identify: { count: 3, out_cents: 64_000, in_cents: 0 },
    unconverted: 0,
    ...changes,
  };
}

/** Arma un tope. Por omisión, Comida fuera: $5,000 al mes, $4,100 gastados (82 %). */
export function budgetOf(changes: Partial<Budget> = {}): Budget {
  return {
    id: "b-comida",
    category_id: "c-comida",
    category_name: "Comida fuera",
    category_color: "orange",
    category_icon: "utensils",
    parent_name: "",
    monthly_limit_cents: 500_000,
    alert_at_percent: 80,
    active: true,
    spent_cents: 410_000,
    remaining_cents: 90_000,
    percent: 82,
    created_at: "2026-12-01T18:00:00Z",
    updated_at: "2026-12-01T18:00:00Z",
    ...changes,
  };
}

/**
 * Arma la vista de topes: Comida fuera cerca del tope, Transporte pasado del tope y Viejos
 * apagado.
 */
export function budgetsOf(changes: Partial<BudgetList> = {}): BudgetList {
  return {
    month: "2026-12",
    currency: "MXN",
    items: [
      budgetOf(),
      budgetOf({
        id: "b-transporte",
        category_id: "c-transporte",
        category_name: "Transporte",
        category_color: "indigo",
        monthly_limit_cents: 200_000,
        spent_cents: 250_000,
        remaining_cents: -50_000,
        percent: 125,
      }),
      budgetOf({
        id: "b-viejos",
        category_id: "c-viejos",
        category_name: "Viejos",
        active: false,
        spent_cents: 0,
        remaining_cents: 500_000,
        percent: 0,
      }),
    ],
    limit_cents: 700_000,
    spent_cents: 660_000,
    unconverted: 0,
    ...changes,
  };
}
