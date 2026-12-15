// Ayudantes de la lista y el detalle de movimientos: el título que se muestra, el importe con
// su signo y los filtros, que viven en la dirección de la página para que «Ver movimientos» de
// una cuenta, el botón Atrás y un enlace copiado conserven lo filtrado.

import { formatDate } from "./dates";
import {
  TRANSACTION_SOURCE_LABELS,
  TRANSFER_KIND_LABELS,
  transactionTypeLabel,
} from "./ledgerLabels";
import type {
  Transaction,
  TransactionFilter,
  TransactionSource,
  TransferKind,
} from "./ledgerTypes";

/** Filtros de la lista en el orden en que se muestran; q es la búsqueda. */
export const FILTER_KEYS: ReadonlyArray<keyof TransactionFilter> = [
  "q",
  "from",
  "to",
  "account_id",
  "category_id",
  "person_id",
  "type",
  "is_business",
  "source",
  "status",
];

/** Filtros vacíos: la lista completa. */
export const EMPTY_FILTER: TransactionFilter = {
  q: "",
  from: "",
  to: "",
  account_id: "",
  category_id: "",
  person_id: "",
  type: "",
  is_business: "",
  source: "",
  status: "",
};

/** Opciones del filtro por tipo. «Transferencias» incluye los pagos de tarjeta (D-040). */
export const TYPE_FILTER_OPTIONS = [
  { value: "", label: "Todos" },
  { value: "expense", label: "Gastos" },
  { value: "income", label: "Ingresos" },
  { value: "refund", label: "Devoluciones" },
  { value: "transfer", label: "Transferencias y pagos" },
  { value: "adjustment", label: "Ajustes de saldo" },
];

/** Opciones del filtro negocio o personal. */
export const BUSINESS_FILTER_OPTIONS = [
  { value: "", label: "Todos" },
  { value: "false", label: "Personal" },
  { value: "true", label: "Negocio" },
];

/** Opciones del filtro por estado. */
export const STATUS_FILTER_OPTIONS = [
  { value: "", label: "Todos" },
  { value: "confirmed", label: "Confirmados" },
  { value: "to_identify", label: "Por identificar" },
];

/**
 * Opciones del filtro por origen. Solo los que existen en esta etapa: la importación, los CFDI
 * y los MSI llegan después y agregarán los suyos.
 */
export const SOURCE_FILTER_OPTIONS = [
  { value: "", label: "Todos" },
  ...(["manual", "quick", "adjustment"] as TransactionSource[]).map((value) => ({
    value,
    label: TRANSACTION_SOURCE_LABELS[value],
  })),
];

/** Lee los filtros de la consulta de la dirección. Lo que no viene queda vacío. */
export function readFilter(params: URLSearchParams): TransactionFilter {
  const filter = { ...EMPTY_FILTER };
  for (const key of FILTER_KEYS) {
    filter[key] = params.get(key) ?? "";
  }
  return filter;
}

/** Escribe los filtros en una consulta, sin los vacíos. */
export function filterParams(filter: TransactionFilter): URLSearchParams {
  const params = new URLSearchParams();
  for (const key of FILTER_KEYS) {
    if (filter[key] !== "") {
      params.set(key, filter[key]);
    }
  }
  return params;
}

/** Un filtro activo, como se muestra en el resumen sobre la lista. */
export interface ActiveFilter {
  key: keyof TransactionFilter;
  label: string;
}

/** Texto de la opción elegida en una lista de opciones; si no está, el valor tal cual. */
function optionLabel(options: ReadonlyArray<{ value: string; label: string }>, value: string) {
  return options.find((option) => option.value === value)?.label ?? value;
}

/**
 * Describe los filtros activos, sin la búsqueda, para el resumen que se ve encima de la lista
 * en el celular. names traduce los identificadores de cuentas, categorías y personas.
 */
export function activeFilters(
  filter: TransactionFilter,
  names: ReadonlyMap<string, string>,
): ActiveFilter[] {
  const active: ActiveFilter[] = [];
  const add = (key: keyof TransactionFilter, label: string) => {
    if (filter[key] !== "") {
      active.push({ key, label });
    }
  };
  add("from", `Desde ${formatDate(filter.from)}`);
  add("to", `Hasta ${formatDate(filter.to)}`);
  add("account_id", names.get(filter.account_id) ?? "Cuenta");
  add("category_id", names.get(filter.category_id) ?? "Categoría");
  add("person_id", names.get(filter.person_id) ?? "Persona");
  add("type", optionLabel(TYPE_FILTER_OPTIONS, filter.type));
  add("is_business", optionLabel(BUSINESS_FILTER_OPTIONS, filter.is_business));
  add("source", optionLabel(SOURCE_FILTER_OPTIONS, filter.source));
  add("status", optionLabel(STATUS_FILTER_OPTIONS, filter.status));
  return active;
}

/** Importe con signo: negativo si salió de la cuenta, positivo si entró. */
export function signedAmount(transaction: Transaction): number {
  return transaction.direction === "out" ? -transaction.amount_cents : transaction.amount_cents;
}

/**
 * Título de un movimiento: su descripción o, si no tiene, lo que es. Una pata de transferencia
 * sin descripción dice a qué cuenta fue o de cuál vino.
 */
export function movementTitle(transaction: Transaction): string {
  if (transaction.description.trim() !== "") {
    return transaction.description;
  }
  if (transaction.transfer_id !== null) {
    const kind =
      TRANSFER_KIND_LABELS[transaction.transfer_kind as TransferKind] ??
      transactionTypeLabel(transaction.type);
    const direction = transaction.direction === "out" ? "a" : "de";
    return transaction.counterpart_account_name === ""
      ? kind
      : `${kind} ${direction} ${transaction.counterpart_account_name}`;
  }
  return transactionTypeLabel(transaction.type);
}

/** Se edita con el formulario de gasto, ingreso o devolución (no transferencias ni ajustes). */
export function isPlainMovement(transaction: Transaction): boolean {
  return (
    transaction.transfer_id === null &&
    (transaction.type === "expense" ||
      transaction.type === "income" ||
      transaction.type === "refund")
  );
}

/**
 * Estado que lleva el enlace de la lista de movimientos a un detalle: la búsqueda de la lista,
 * para que «← Movimientos» regrese con los mismos filtros.
 */
export interface MovementListState {
  listSearch: string;
}

/**
 * Dirección a la que regresa el detalle de un movimiento: la lista con los filtros con que se
 * abrió, o la lista sin filtros si se llegó por otro camino (un enlace directo, una cuenta).
 */
export function movementsListPath(state: unknown): string {
  const search =
    typeof state === "object" && state !== null && "listSearch" in state
      ? state.listSearch
      : undefined;
  return typeof search === "string" && search !== "" ? `/movimientos?${search}` : "/movimientos";
}
