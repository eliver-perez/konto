// Tipos del análisis de la etapa 8 (secciones 12 y 13): gastos recurrentes, gastos fijos, gasto
// hormiga, fugas y topes. Son la forma de las respuestas de internal/ledger/recurring.go, fixed.go,
// ant.go, leaks.go y budgets.go.

/** Frecuencia de una serie recurrente (sección 12.2). */
export type RecurringFrequency =
  "weekly" | "biweekly" | "monthly" | "bimonthly" | "quarterly" | "yearly";

/** Estado de una serie: sugerida por la detección, confirmada, ignorada o terminada. */
export type RecurringStatus = "suggested" | "confirmed" | "ignored" | "ended";

/** Origen de una serie: la detectó el análisis o la dio de alta el Titular. */
export type RecurringSource = "detected" | "manual";

/** Una serie de cargos recurrentes del espacio. */
export interface RecurringSeries {
  id: string;
  /** Nombre que le dio el Titular; vacío en una sugerida (se muestra el comercio). */
  name: string;
  merchant_key: string;
  account_id: string | null;
  account_name: string;
  /** Moneda de los importes: la de la cuenta o la base del espacio. */
  currency: string;
  frequency: RecurringFrequency;
  typical_amount_cents: number;
  last_amount_cents: number | null;
  first_date: string | null;
  last_date: string | null;
  next_expected_date: string | null;
  charge_count: number;
  status: RecurringStatus;
  source: RecurringSource;
  category_id: string | null;
  category_name: string;
  category_color: string;
  /** Lo que compromete al mes, en su moneda. */
  monthly_cents: number;
  /** El cargo esperado no llegó a tiempo. */
  overdue: boolean;
  /** Dejó de cobrar hace dos periodos. */
  lapsed: boolean;
  /** El último cargo pasó del típico por más de 5 %. */
  price_up: boolean;
  status_changed_at: string | null;
  created_at: string;
}

/** Un cargo de una serie. */
export interface RecurringCharge {
  transaction_id: string;
  date: string;
  description: string;
  amount_cents: number;
}

/** Una serie con sus cargos de los últimos 13 meses. */
export interface RecurringDetail extends RecurringSeries {
  charges: RecurringCharge[];
}

/**
 * Datos de una serie que captura el Titular: al confirmar una sugerencia cuentan el nombre y la
 * categoría; en una manual, todos.
 */
export interface RecurringInput {
  name: string;
  category_id: string;
  frequency?: RecurringFrequency;
  amount_cents?: number;
  next_expected_date?: string;
  account_id?: string;
}

/** Resultado de «Buscar ahora». */
export interface RecurringDetection {
  created: number;
  reopened: number;
  updated: number;
  date: string;
}

/** Un plan de MSI vigente en la vista de gastos fijos. */
export interface FixedInstallment {
  plan_id: string;
  description: string;
  account_id: string;
  account_name: string;
  currency: string;
  monthly_cents: number;
  next_date: string | null;
  remaining_count: number;
  ends_on: string;
}

/** La vista «Gastos fijos» del mes en curso. */
export interface FixedExpenses {
  month: string;
  currency: string;
  series: RecurringSeries[];
  suggested: RecurringSeries[];
  closed: RecurringSeries[];
  plans: FixedInstallment[];
  series_monthly_cents: number;
  installments_monthly_cents: number;
  monthly_total_cents: number;
  expected_income_cents: number | null;
  share_percent: number | null;
  unconverted: number;
}

/** Ajustes del análisis de un espacio: el umbral de gasto hormiga, en la moneda base. */
export interface AnalysisSettings {
  ant_expense_threshold_cents: number;
  currency: string;
}

/** Un comercio o una categoría con sus compras chicas del mes. */
export interface AntGroup {
  /** Clave del comercio o identificador de la categoría (vacío sin categoría). */
  key: string;
  name: string;
  color?: string;
  count: number;
  total_cents: number;
}

/** El gasto hormiga de un mes (sección 12.3), en la moneda base. */
export interface AntExpenses {
  month: string;
  currency: string;
  threshold_cents: number;
  total_cents: number;
  count: number;
  previous_average_cents: number;
  /** Cuánto cambió contra el promedio de los tres meses anteriores; nulo si fue cero. */
  change_percent: number | null;
  merchants: AntGroup[];
  categories: AntGroup[];
  unconverted: number;
}

/** Motivo por el que una categoría aparece en las fugas: su promedio o su tope. */
export type LeakReason = "average" | "budget";

/** Una categoría que se pasó de su promedio de tres meses o de su tope. */
export interface LeakCategory {
  category_id: string;
  name: string;
  color: string;
  icon: string;
  spent_cents: number;
  average_cents: number;
  change_percent: number | null;
  limit_cents: number | null;
  reasons: LeakReason[];
}

/** El tablero «Fugas del mes» (sección 12.4), en la moneda base. */
export interface Leaks {
  month: string;
  currency: string;
  /** Neto de los ajustes de verificación de saldo: positivo si salió dinero sin registro. */
  unrecorded_cents: number;
  unrecorded_count: number;
  interest_fees_cents: number;
  interest_fees_count: number;
  ant: AntExpenses;
  recurring: {
    monthly_cents: number;
    confirmed_count: number;
    suggested_count: number;
    /** Los que empezaron en el mes o en los dos anteriores. */
    new: RecurringSeries[];
  };
  categories: LeakCategory[];
  /** Lo que sigue «Por identificar», de cualquier mes. */
  to_identify: {
    count: number;
    out_cents: number;
    in_cents: number;
  };
  unconverted: number;
}

/** Un tope mensual de una categoría de gasto (sección 13.1), con su avance del mes. */
export interface Budget {
  id: string;
  category_id: string;
  category_name: string;
  category_color: string;
  category_icon: string;
  /** Nombre de la categoría madre si el tope es de una subcategoría. */
  parent_name: string;
  monthly_limit_cents: number;
  alert_at_percent: number;
  active: boolean;
  spent_cents: number;
  /** Lo que queda; negativo si ya se pasó. */
  remaining_cents: number;
  /** Lo gastado como porcentaje del tope, redondeado hacia abajo. */
  percent: number;
  created_at: string;
  updated_at: string;
}

/** La vista de topes de un mes. */
export interface BudgetList {
  month: string;
  currency: string;
  items: Budget[];
  /** Suma de los topes prendidos y de lo gastado en ellos. */
  limit_cents: number;
  spent_cents: number;
  unconverted: number;
}

/** Datos de un tope que captura el Titular. La categoría solo cuenta en el alta. */
export interface BudgetInput {
  category_id?: string;
  monthly_limit_cents: number;
  alert_at_percent: number;
}
