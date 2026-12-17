// Una función por cada operación del análisis de la etapa 8: gastos recurrentes, gastos fijos,
// gasto hormiga, fugas y topes. Como en ledgerEndpoints.ts, las pantallas llaman a estas funciones
// y nunca arman las rutas a mano. El contrato está en internal/httpapi/routes.go,
// handlers_recurring.go y handlers_analysis.go.

import { request } from "./api";
import type {
  AnalysisSettings,
  Budget,
  BudgetInput,
  BudgetList,
  FixedExpenses,
  Leaks,
  RecurringDetail,
  RecurringDetection,
  RecurringInput,
  RecurringSeries,
} from "./analysisTypes";

/** Codifica un identificador para ponerlo en la ruta. */
function segment(id: string): string {
  return encodeURIComponent(id);
}

/** Prefijo de las rutas de un espacio. */
function spacePath(spaceId: string): string {
  return `/spaces/${segment(spaceId)}`;
}

/** La vista «Gastos fijos» del mes en curso. */
export function fetchFixedExpenses(spaceId: string): Promise<FixedExpenses> {
  return request("GET", `${spacePath(spaceId)}/fixed-expenses`);
}

/** Una serie con sus cargos. */
export function fetchRecurring(spaceId: string, seriesId: string): Promise<RecurringDetail> {
  return request("GET", `${spacePath(spaceId)}/recurring/${segment(seriesId)}`);
}

/** Da de alta un gasto fijo a mano. */
export function createRecurring(spaceId: string, input: RecurringInput): Promise<RecurringSeries> {
  return request("POST", `${spacePath(spaceId)}/recurring`, input);
}

/** Cambia un gasto fijo confirmado. */
export function updateRecurring(
  spaceId: string,
  seriesId: string,
  input: RecurringInput,
): Promise<RecurringSeries> {
  return request("PUT", `${spacePath(spaceId)}/recurring/${segment(seriesId)}`, input);
}

/** Confirma una sugerencia con su nombre y su categoría. */
export function confirmRecurring(
  spaceId: string,
  seriesId: string,
  input: RecurringInput,
): Promise<RecurringSeries> {
  return request("POST", `${spacePath(spaceId)}/recurring/${segment(seriesId)}/confirm`, input);
}

/** Cambio de estado de una serie: ignorarla, terminarla o volverla a abrir. */
export type RecurringAction = "ignore" | "end" | "restore";

/** Ignora, termina o vuelve a abrir una serie. */
export function changeRecurringStatus(
  spaceId: string,
  seriesId: string,
  action: RecurringAction,
): Promise<RecurringSeries> {
  return request("POST", `${spacePath(spaceId)}/recurring/${segment(seriesId)}/${action}`);
}

/** Corre la detección de recurrentes del espacio en ese momento. */
export function detectRecurring(spaceId: string): Promise<RecurringDetection> {
  return request("POST", `${spacePath(spaceId)}/recurring/detect`);
}

/** Agrega el mes a una ruta, si se eligió uno. */
function withMonth(path: string, month?: string): string {
  return month === undefined ? path : `${path}?month=${encodeURIComponent(month)}`;
}

/** Los ajustes del análisis del espacio (el umbral hormiga). */
export function fetchAnalysisSettings(spaceId: string): Promise<AnalysisSettings> {
  return request("GET", `${spacePath(spaceId)}/analysis-settings`);
}

/** Cambia el umbral de gasto hormiga del espacio. */
export function updateAnalysisSettings(
  spaceId: string,
  antThresholdCents: number,
): Promise<AnalysisSettings> {
  return request("PUT", `${spacePath(spaceId)}/analysis-settings`, {
    ant_expense_threshold_cents: antThresholdCents,
  });
}

/** Las fugas de un mes (AAAA-MM; sin él, el mes en curso). */
export function fetchLeaks(spaceId: string, month?: string): Promise<Leaks> {
  return request("GET", withMonth(`${spacePath(spaceId)}/leaks`, month));
}

/** Los topes con su avance en un mes (AAAA-MM; sin él, el mes en curso). */
export function fetchBudgets(spaceId: string, month?: string): Promise<BudgetList> {
  return request("GET", withMonth(`${spacePath(spaceId)}/budgets`, month));
}

/** Pone un tope a una categoría. */
export function createBudget(spaceId: string, input: BudgetInput): Promise<Budget> {
  return request("POST", `${spacePath(spaceId)}/budgets`, input);
}

/** Cambia el tope del mes y el porcentaje del primer aviso. */
export function updateBudget(
  spaceId: string,
  budgetId: string,
  input: BudgetInput,
): Promise<Budget> {
  return request("PUT", `${spacePath(spaceId)}/budgets/${segment(budgetId)}`, input);
}

/** Apaga un tope o lo vuelve a prender. */
export function setBudgetActive(
  spaceId: string,
  budgetId: string,
  active: boolean,
): Promise<Budget> {
  const action = active ? "activate" : "deactivate";
  return request("POST", `${spacePath(spaceId)}/budgets/${segment(budgetId)}/${action}`);
}
