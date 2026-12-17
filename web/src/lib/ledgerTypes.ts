// Tipos de los datos de finanzas que entrega la API (etapa 3): catálogo de bancos y monedas,
// cuentas y tarjetas, categorías, movimientos, transferencias, tipos de cambio, reglas,
// fuentes de ingreso, saldos y tablero. Los nombres de los campos son los del JSON que
// escriben internal/platform/catalog.go e internal/ledger.

import type { TransactionCfdi } from "./cfdiTypes";

/** Banco del catálogo. */
export interface Bank {
  id: string;
  name: string;
  short_name: string;
  active: boolean;
  sort_order: number;
}

/** Moneda del catálogo. */
export interface Currency {
  code: string;
  name: string;
  symbol: string;
  decimals: number;
  active: boolean;
  sort_order: number;
}

/** Catálogo de bancos y monedas. */
export interface Catalog {
  banks: Bank[];
  currencies: Currency[];
}

/** Datos de un banco en el alta del panel. */
export interface BankInput {
  name: string;
  short_name: string;
  active?: boolean;
  sort_order?: number;
}

/** Datos de una moneda en el alta del panel. */
export interface CurrencyInput {
  code: string;
  name: string;
  symbol: string;
  decimals?: number;
  active?: boolean;
  sort_order?: number;
}

/** Clase de cuenta. */
export type AccountKind = "debit" | "cash" | "credit_card";

/** Regla del límite de pago de una tarjeta. */
export type PaymentDueRule = "days_after_statement" | "fixed_day";

/** Plástico de una tarjeta de crédito: el titular o un adicional. */
export interface Plastic {
  id: string;
  account_id: string;
  person_id: string;
  person_name: string;
  last4: string | null;
  is_additional: boolean;
  label: string | null;
  archived_at: string | null;
}

/** Cuenta del espacio: débito, efectivo o tarjeta de crédito. */
export interface Account {
  id: string;
  kind: AccountKind;
  name: string;
  bank_id: string | null;
  bank_name: string;
  bank_other_name: string | null;
  last4: string | null;
  currency: string;
  opening_balance_cents: number;
  opening_date: string;
  owner_person_id: string | null;
  color: string;
  credit_limit_cents: number | null;
  statement_day: number | null;
  payment_due_rule: PaymentDueRule | null;
  payment_due_days: number | null;
  payment_due_day: number | null;
  archived_at: string | null;
  /** Saldo calculado al final de hoy, en la moneda de la cuenta; en tarjeta, la deuda. */
  balance_cents: number;
  plastics: Plastic[] | null;
}

/** Datos de una cuenta que se capturan en el alta y en la edición (que manda todos). */
export interface AccountFields {
  name: string;
  bank_id: string;
  bank_other_name: string;
  last4: string;
  opening_balance_cents: number;
  opening_date: string;
  owner_person_id: string;
  color: string;
  credit_limit_cents: number | null;
  statement_day: number;
  payment_due_rule: string;
  payment_due_days: number;
  payment_due_day: number;
}

/** Datos de un plástico en el alta y en la edición. */
export interface PlasticFields {
  person_id: string;
  last4: string;
  label: string;
}

/** Datos del alta de un plástico. */
export interface PlasticInput extends PlasticFields {
  is_additional: boolean;
}

/** Datos del alta de una cuenta. */
export interface AccountInput extends AccountFields {
  kind: AccountKind;
  currency: string;
  plastics: PlasticInput[];
}

/** Tipo de categoría. */
export type CategoryKind = "expense" | "income";

/** Categoría o subcategoría del espacio. */
export interface Category {
  id: string;
  parent_id: string | null;
  name: string;
  kind: CategoryKind;
  color: string;
  icon: string | null;
  is_system: boolean;
  system_key: string | null;
  sort_order: number;
  archived_at: string | null;
}

/** Datos de una categoría en el alta y en la edición. */
export interface CategoryFields {
  name: string;
  parent_id: string;
  color: string;
  icon: string;
  sort_order?: number;
}

/** Tipo de movimiento. */
export type TransactionType =
  "expense" | "income" | "refund" | "transfer" | "card_payment" | "adjustment" | "installment";

/** Origen de un movimiento. */
export type TransactionSource =
  "manual" | "quick" | "statement" | "cfdi" | "adjustment" | "installment";

/** Movimiento del espacio con los nombres de lo que lleva. */
export interface Transaction {
  id: string;
  account_id: string;
  account_name: string;
  account_kind: AccountKind;
  account_currency: string;
  date: string;
  description: string;
  merchant_key: string;
  notes: string;
  direction: "in" | "out";
  amount_cents: number;
  original_currency: string | null;
  original_amount_cents: number | null;
  exchange_rate: string | null;
  type: TransactionType;
  category_id: string | null;
  category_name: string;
  category_color: string;
  person_id: string | null;
  person_name: string;
  plastic_id: string | null;
  income_source_id: string | null;
  income_source_name: string;
  is_business: boolean;
  source: TransactionSource;
  status: "confirmed" | "to_identify";
  transfer_id: string | null;
  transfer_kind: string;
  counterpart_account_id: string | null;
  counterpart_account_name: string;
  /** Plan de meses sin intereses de la compra o de la mensualidad. */
  installment_plan_id: string | null;
  /** Número de la mensualidad; null en la compra y en lo demás. */
  installment_number: number | null;
  created_by: string;
  created_by_name: string;
  created_at: string;
  updated_at: string;
  deleted_at: string | null;
  /** Quien pide la lista puede cambiar este movimiento. */
  can_edit: boolean;
}

/** Un cambio de la historia de un movimiento. */
export interface HistoryEntry {
  id: string;
  created_at: string;
  action: string;
  actor_name: string;
  before: Record<string, unknown> | null;
  after: Record<string, unknown> | null;
}

/** Movimiento con su historia. */
export interface TransactionDetail extends Transaction {
  history: HistoryEntry[];
  /**
   * Facturas ligadas al movimiento y lo que le queda sin factura (etapa 8). El servidor siempre lo
   * manda; null si no tiene ninguna.
   */
  cfdi?: TransactionCfdi | null;
}

/** Datos de un gasto, ingreso o devolución en la captura y en la edición. */
export interface TransactionInput {
  type: "expense" | "income" | "refund";
  account_id: string;
  date?: string;
  description?: string;
  notes?: string;
  amount_cents: number;
  currency?: string;
  original_amount_cents?: number;
  category_id?: string;
  person_id?: string;
  plastic_id?: string;
  income_source_id?: string;
  is_business?: boolean;
  source?: "manual" | "quick";
}

/**
 * Lo que se completa de un movimiento «Por identificar» en la edición rápida. Lo que no se manda
 * se queda como está.
 */
export interface IdentifyInput {
  category_id?: string;
  person_id?: string;
}

/** Identificación por lote: la misma categoría o persona para varios movimientos. */
export interface IdentifyBatch {
  transaction_ids: string[];
  category_id?: string;
  person_id?: string;
}

/** Resultado de una identificación por lote: cuántos cambiaron y cuántos no le correspondían. */
export interface IdentifyResult {
  updated: number;
  skipped: number;
}

/** Filtros de la lista de movimientos. Vacío es «todos». */
export interface TransactionFilter {
  from: string;
  to: string;
  account_id: string;
  category_id: string;
  person_id: string;
  type: string;
  is_business: string;
  source: string;
  status: string;
  q: string;
}

/** Clase de transferencia: la deciden las cuentas. */
export type TransferKind = "transfer" | "card_payment" | "cash_withdrawal";

/** Transferencia con sus dos patas. */
export interface Transfer {
  id: string;
  kind: TransferKind;
  from: Transaction;
  to: Transaction;
  can_edit: boolean;
}

/** Datos de una transferencia en el alta y en la edición. */
export interface TransferInput {
  from_account_id: string;
  to_account_id: string;
  date?: string;
  amount_cents: number;
  to_amount_cents?: number;
  description?: string;
  notes?: string;
}

/** Tipo de cambio manual del espacio. */
export interface ExchangeRate {
  id: string;
  currency: string;
  rate_date: string;
  /** Unidades de la moneda base por unidad de la moneda, con seis decimales. */
  rate: string;
  updated_at: string;
}

/** Forma de comparar de una regla. */
export type MatchType = "contains" | "starts_with" | "regex";

/** Regla de categorización del espacio. */
export interface Rule {
  id: string;
  match_type: MatchType;
  pattern: string;
  account_id: string | null;
  account_name: string;
  category_id: string;
  category_name: string;
  category_kind: CategoryKind;
  person_id: string | null;
  person_name: string;
  is_business: boolean | null;
  priority: number;
  hits: number;
  created_from: "manual" | "learned";
  created_at: string;
}

/** Datos de una regla en el alta, la edición y la prueba. */
export interface RuleInput {
  match_type: MatchType;
  pattern: string;
  account_id: string;
  category_id: string;
  person_id: string;
  is_business: boolean | null;
  priority?: number;
}

/** Resultado de probar una regla contra los movimientos recientes. */
export interface RuleTest {
  scanned: number;
  items: Transaction[];
}

/** Frecuencia de una fuente de ingreso. */
export type IncomeFrequency = "weekly" | "biweekly" | "monthly" | "irregular";

/** Fuente de ingreso del espacio. */
export interface IncomeSource {
  id: string;
  name: string;
  expected_amount_cents: number | null;
  frequency: IncomeFrequency;
  expected_day: number | null;
  is_business: boolean;
  category_id: string | null;
  category_name: string;
  account_id: string | null;
  account_name: string;
  archived_at: string | null;
  created_at: string;
}

/** Por qué la captura rápida propone una fuente: su día esperado, el último uso o nada. */
export type IncomeSuggestionReason = "expected" | "last_used" | "none";

/** Fuente que la captura rápida de ingreso propone a quien la abre (D-046). */
export interface IncomeSuggestion {
  source_id: string | null;
  reason: IncomeSuggestionReason;
}

/** Datos de una fuente en el alta y en la edición (que manda todos). */
export interface IncomeSourceInput {
  name: string;
  expected_amount_cents: number | null;
  frequency: IncomeFrequency;
  expected_day: number | null;
  is_business: boolean;
  category_id: string;
  account_id: string;
}

/** Una fuente con lo esperado y lo recibido en un mes. */
export interface IncomeSourceMonth extends IncomeSource {
  expected_cents: number | null;
  received_cents: number;
  received_count: number;
}

/** Ingreso esperado contra recibido de un mes, en la moneda base. */
export interface IncomeMonth {
  month: string;
  currency: string;
  sources: IncomeSourceMonth[];
  unassigned_cents: number;
  unassigned_count: number;
  expected_cents: number;
  received_cents: number;
  unconverted: number;
}

/** Saldo calculado de una cuenta al final de un día. */
export interface Balance {
  account_id: string;
  date: string;
  balance_cents: number;
}

/** Verificación de saldo de una cuenta. */
export interface BalanceCheck {
  id: string;
  account_id: string;
  check_date: string;
  real_balance_cents: number;
  computed_balance_cents: number;
  difference_cents: number;
  adjustment_transaction_id: string | null;
  created_by_name: string;
  created_at: string;
}

/** Datos de una verificación de saldo. */
export interface BalanceCheckInput {
  check_date: string;
  real_balance_cents: number;
  adjust: boolean;
}

/** Gasto neto de un mes en una categoría principal. */
export interface CategorySpend {
  category_id: string;
  name: string;
  color: string;
  icon: string;
  amount_cents: number;
  count: number;
}

/** Ámbito del tablero: solo negocio, solo personal o todo (vacío). */
export type DashboardScope = "" | "business" | "personal";

/** Filtros globales del tablero (sección 12.5). Un mes, o un rango con desde y hasta. */
export interface DashboardQuery {
  month?: string;
  from?: string;
  to?: string;
  person_id?: string;
  account_id?: string;
  scope?: DashboardScope;
}

/** Totales de un periodo, para comparar con el anterior. */
export interface DashboardTotals {
  from: string;
  to: string;
  income_cents: number;
  expense_cents: number;
  difference_cents: number;
}

/** Gasto de una categoría principal en cada uno de los meses de la evolución. */
export interface TrendSeries {
  category_id: string;
  name: string;
  color: string;
  amounts_cents: number[];
}

/**
 * Evolución del gasto en los seis meses que terminan en el del periodo: el total de cada mes y
 * las categorías principales con más gasto en esos meses.
 */
export interface DashboardTrend {
  months: string[];
  total_cents: number[];
  series: TrendSeries[];
}

/** Gasto neto de una persona o de una cuenta. La persona vacía junta los gastos sin persona. */
export interface GroupSpend {
  id: string;
  name: string;
  color: string;
  amount_cents: number;
  count: number;
}

/** Gastos e ingresos de negocio separados de los personales. */
export interface BusinessSplit {
  business_expense_cents: number;
  personal_expense_cents: number;
  business_income_cents: number;
  personal_income_cents: number;
}

/** Lo facturado en el periodo y lo que falta por cobrar de las facturas emitidas. */
export interface InvoicedSummary {
  issued_count: number;
  issued_total_cents: number;
  pending_count: number;
  pending_balance_cents: number;
}

/** Tablero principal de un periodo, en la moneda base (sección 12.5). */
export interface Dashboard {
  /** Mes «AAAA-MM» si se pidió un mes; vacío si se pidió un rango. */
  month: string;
  from: string;
  to: string;
  currency: string;
  person_id: string;
  account_id: string;
  scope: DashboardScope;
  income_cents: number;
  expense_cents: number;
  difference_cents: number;
  unrecorded_cents: number;
  previous: DashboardTotals;
  by_category: CategorySpend[];
  trend: DashboardTrend;
  by_person: GroupSpend[];
  by_account: GroupSpend[];
  business: BusinessSplit;
  invoiced: InvoicedSummary;
  unconverted: number;
}

// --- Tarjetas de crédito (sección 9, etapa 5) ------------------------------------------

/**
 * Estado calculado de un periodo: en curso, pendiente de pago, pagado sin intereses, pago
 * parcial (pasó el límite con al menos el mínimo) y vencido.
 */
export type CardPeriodStatus = "open" | "pending" | "paid" | "partial" | "overdue";

/**
 * Origen del pago mínimo y del pago para no generar intereses de un periodo (D-062): estimado por
 * Konto, capturado o corregido a mano, o leído del estado de cuenta importado.
 */
export type PaymentSource = "estimated" | "manual" | "statement";

/** Periodo de una tarjeta: fechas, datos del estado de cuenta y lo calculado con Konto. */
export interface CardPeriod {
  id: string;
  account_id: string;
  period_start: string;
  statement_date: string;
  due_date: string;
  statement_balance_cents: number | null;
  /** Pago mínimo confirmado o, si falta, estimado por Konto (ver minimum_payment_source). */
  minimum_payment_cents: number | null;
  minimum_payment_source: PaymentSource;
  /** Pago para no generar intereses confirmado o estimado (ver no_interest_payment_source). */
  no_interest_payment_cents: number | null;
  no_interest_payment_source: PaymentSource;
  interest_charged_cents: number | null;
  fees_charged_cents: number | null;
  /** «manual» si se capturaron sus datos a mano, «statement» si se importaron; null sin datos. */
  source: string | null;
  notes: string;
  status: CardPeriodStatus;
  /** Cargos del periodo capturados en Konto, sin las mensualidades de MSI. */
  charges_cents: number;
  /** Mensualidades de MSI que se cargan en este corte. */
  installments_cents: number;
  debt_at_statement_cents: number;
  /** Meta de pago: el pago para no generar intereses, confirmado o estimado. */
  target_cents: number;
  target_estimated: boolean;
  /** Lo pagado después del corte y hasta el límite. */
  paid_cents: number;
  /** Lo pagado entre el límite anterior y el corte (ya bajó el saldo al corte). */
  paid_before_statement_cents: number;
  remaining_cents: number;
  days_to_statement: number;
  days_to_due: number;
  updated_at: string;
}

/** Tarjeta con su resumen: crédito disponible, periodo en curso y último periodo cortado. */
export interface CardSummary extends Account {
  available_credit_cents: number | null;
  current_period: CardPeriod | null;
  payment_period: CardPeriod | null;
  installments_monthly_cents: number;
}

/** Estado calculado de un plan de meses sin intereses. */
export type PlanStatus = "active" | "finished" | "cancelled";

/** Mensualidad de un plan de MSI: se carga en el corte de su periodo. */
export interface Installment {
  id: string;
  number: number;
  date: string;
  amount_cents: number;
  period_id: string;
  charged: boolean;
  cancelled: boolean;
}

/** Plan de meses sin intereses con su compra y su calendario. */
export interface InstallmentPlan {
  id: string;
  account_id: string;
  account_name: string;
  account_currency: string;
  purchase_id: string;
  description: string;
  purchase_date: string;
  category_name: string;
  person_name: string;
  total_cents: number;
  months: number;
  monthly_cents: number;
  status: PlanStatus;
  charged_count: number;
  charged_cents: number;
  remaining_count: number;
  remaining_cents: number;
  next_date: string | null;
  last_date: string;
  created_by: string;
  cancelled_at: string | null;
  created_at: string;
  can_edit: boolean;
  installments: Installment[];
}

/** Pantalla de una tarjeta: resumen, historial de periodos (más reciente primero) y MSI. */
export interface CardDetail extends CardSummary {
  periods: CardPeriod[];
  plans: InstallmentPlan[];
}

/** Datos del estado de cuenta de un periodo; null deja el dato sin capturar. */
export interface CardPeriodInput {
  statement_balance_cents: number | null;
  minimum_payment_cents: number | null;
  no_interest_payment_cents: number | null;
  interest_charged_cents: number | null;
  fees_charged_cents: number | null;
  notes: string;
}

/** Datos de un abono a la tarjeta sin cuenta de origen. */
export interface CardCreditInput {
  date: string;
  amount_cents: number;
  description: string;
  notes: string;
}

/** Datos del alta de una compra a meses sin intereses. */
export interface InstallmentPlanInput {
  date: string;
  description: string;
  notes: string;
  total_cents: number;
  months: number;
  /** 0: la primera mensualidad en el corte de la compra; 1 o 2: en los siguientes. */
  first_statement_offset: number;
  category_id: string;
  person_id: string;
  plastic_id: string;
}

/** Importe en una moneda. */
export interface CurrencyAmount {
  currency: string;
  cents: number;
}

/** Vista de compromisos de MSI del espacio. */
export interface Commitments {
  plans: InstallmentPlan[];
  cards: Array<{
    account_id: string;
    account_name: string;
    currency: string;
    monthly_cents: number;
    plans_count: number;
    ends_on: string;
  }>;
  months: Array<{ month: string; amounts: CurrencyAmount[] }>;
}
