// Filtros globales del tablero (sección 12.5): el periodo (un mes o un rango de fechas), la
// persona, la cuenta y negocio o personal. Aquí está su forma, su revisión antes de pedir el
// tablero y los textos que describen el periodo.

import type { SelectOption } from "../../components/SelectField";
import { formatDate, formatMonth } from "../../lib/dates";
import type { DashboardQuery, DashboardScope, DashboardTotals } from "../../lib/ledgerTypes";

/** Cómo se elige el periodo: mes por mes o entre dos fechas. */
export type PeriodMode = "month" | "range";

/** Filtros del tablero tal como los lleva la pantalla. */
export interface BoardFilter {
  mode: PeriodMode;
  /** Mes «AAAA-MM» del modo por mes. */
  month: string;
  /** Fechas «AAAA-MM-DD» del modo entre fechas, las dos incluidas. */
  from: string;
  to: string;
  personId: string;
  accountId: string;
  scope: DashboardScope;
}

/** Rango más largo que acepta el servidor, en días contados con los dos extremos. */
export const MAX_RANGE_DAYS = 366;

/** Milisegundos de un día, para contar los días de un rango. */
const DAY_MS = 24 * 60 * 60 * 1000;

/** Opciones del filtro de negocio o personal. */
export const SCOPE_OPTIONS: ReadonlyArray<SelectOption<DashboardScope>> = [
  { value: "", label: "Todo" },
  { value: "business", label: "Solo negocio" },
  { value: "personal", label: "Solo personal" },
];

/** Filtros con los que abre el tablero: el mes dado, sin persona, cuenta ni ámbito. */
export function initialFilter(month: string): BoardFilter {
  return {
    mode: "month",
    month,
    from: "",
    to: "",
    personId: "",
    accountId: "",
    scope: "",
  };
}

/**
 * Revisa el rango antes de pedir el tablero, para no mandar al servidor fechas a medio escribir.
 * Devuelve el problema en palabras, o null si se puede pedir. El servidor vuelve a revisarlo.
 */
export function rangeProblem(filter: BoardFilter): string | null {
  if (filter.mode !== "range") {
    return null;
  }
  if (filter.from === "" || filter.to === "") {
    return "Escribe las dos fechas para ver ese periodo.";
  }
  if (filter.to < filter.from) {
    return "La fecha final va después de la de inicio.";
  }
  const days = (Date.parse(filter.to) - Date.parse(filter.from)) / DAY_MS + 1;
  if (days > MAX_RANGE_DAYS) {
    return `El rango es de a lo más ${MAX_RANGE_DAYS} días.`;
  }
  return null;
}

/** Convierte los filtros de la pantalla en la consulta del tablero. */
export function boardQuery(filter: BoardFilter): DashboardQuery {
  const period =
    filter.mode === "month" ? { month: filter.month } : { from: filter.from, to: filter.to };
  return {
    ...period,
    person_id: filter.personId,
    account_id: filter.accountId,
    scope: filter.scope,
  };
}

/** Dice cuántos filtros además del periodo están puestos, para avisarlo junto a los datos. */
export function activeFilters(filter: BoardFilter): number {
  return [filter.personId, filter.accountId, filter.scope].filter((value) => value !== "").length;
}

/** Describe un rango de fechas: «del 01 dic 2026 al 07 dic 2026». */
export function rangeText(from: string, to: string): string {
  return `del ${formatDate(from)} al ${formatDate(to)}`;
}

/**
 * Nombre corto del periodo anterior, para las comparaciones: el mes («noviembre 2026») o el rango
 * del mismo largo justo antes.
 */
export function previousText(month: string, previous: DashboardTotals): string {
  return month !== ""
    ? formatMonth(previous.from.slice(0, 7))
    : rangeText(previous.from, previous.to);
}
