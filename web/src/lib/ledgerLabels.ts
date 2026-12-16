// Textos en español de las claves de finanzas que manda el servidor (internal/ledger) y
// listas de opciones para los formularios.

import type { BadgeTone } from "../components/Badge";
import type {
  AccountKind,
  CardPeriodStatus,
  IncomeFrequency,
  MatchType,
  PlanStatus,
  TransactionSource,
  TransactionType,
  TransferKind,
} from "./ledgerTypes";

/**
 * Colores que puede llevar una cuenta o una categoría: los mismos que las personas
 * (spaces.PersonColors en internal/spaces/people.go).
 */
export const LEDGER_COLORS: ReadonlyArray<string> = [
  "blue",
  "green",
  "orange",
  "purple",
  "teal",
  "pink",
  "amber",
  "red",
  "indigo",
  "slate",
];

/** Nombre de cada clase de cuenta. */
export const ACCOUNT_KIND_LABELS: Record<AccountKind, string> = {
  debit: "Débito",
  cash: "Efectivo",
  credit_card: "Tarjeta de crédito",
};

/** Nombre de cada tipo de movimiento. */
export const TRANSACTION_TYPE_LABELS: Record<TransactionType, string> = {
  expense: "Gasto",
  income: "Ingreso",
  refund: "Devolución",
  transfer: "Transferencia",
  card_payment: "Pago de tarjeta",
  adjustment: "Ajuste de saldo",
  installment: "Mensualidad MSI",
};

/** Nombre de cada clase de transferencia. */
export const TRANSFER_KIND_LABELS: Record<TransferKind, string> = {
  transfer: "Transferencia",
  card_payment: "Pago de tarjeta",
  cash_withdrawal: "Retiro de efectivo",
};

/** De dónde salió cada movimiento. */
export const TRANSACTION_SOURCE_LABELS: Record<TransactionSource, string> = {
  manual: "Captura",
  quick: "Captura rápida",
  statement: "Estado de cuenta",
  cfdi: "CFDI",
  adjustment: "Verificación de saldo",
  installment: "Meses sin intereses",
};

/** Nombre de cada forma de comparar de una regla. */
export const MATCH_TYPE_LABELS: Record<MatchType, string> = {
  contains: "Contiene",
  starts_with: "Empieza con",
  regex: "Expresión regular",
};

/** Nombre de cada frecuencia de una fuente de ingreso. */
export const FREQUENCY_LABELS: Record<IncomeFrequency, string> = {
  weekly: "Semanal",
  biweekly: "Quincenal",
  monthly: "Mensual",
  irregular: "Irregular",
};

/** Días de la semana para una fuente semanal: 1 = lunes … 7 = domingo (D-042). */
export const WEEKDAY_LABELS: ReadonlyArray<string> = [
  "lunes",
  "martes",
  "miércoles",
  "jueves",
  "viernes",
  "sábado",
  "domingo",
];

/** Describe el día esperado de una fuente de ingreso según su frecuencia. */
export function expectedDayLabel(frequency: IncomeFrequency, day: number | null): string {
  if (day === null) {
    return "";
  }
  switch (frequency) {
    case "weekly":
      return `Cada ${WEEKDAY_LABELS[day - 1] ?? day}`;
    case "biweekly":
      return `Días ${day} y ${day + 15}`;
    case "monthly":
      return `Día ${day}`;
    default:
      return "";
  }
}

/** Texto de un tipo de movimiento; si no se conoce, la clave tal cual. */
export function transactionTypeLabel(type: string): string {
  return TRANSACTION_TYPE_LABELS[type as TransactionType] ?? type;
}

/** Nombre y tono de cada estado de un periodo de tarjeta (sección 9.2). */
export const PERIOD_STATUS: Record<CardPeriodStatus, { label: string; tone: BadgeTone }> = {
  open: { label: "En curso", tone: "neutral" },
  pending: { label: "Pendiente", tone: "warning" },
  paid: { label: "Pagado sin intereses", tone: "positive" },
  partial: { label: "Pago parcial", tone: "warning" },
  overdue: { label: "Vencido", tone: "negative" },
};

/** Nombre y tono de cada estado de un plan de meses sin intereses. */
export const PLAN_STATUS: Record<PlanStatus, { label: string; tone: BadgeTone }> = {
  active: { label: "Activo", tone: "neutral" },
  finished: { label: "Terminado", tone: "positive" },
  cancelled: { label: "Cancelado", tone: "warning" },
};
