// Textos de las pantallas de tarjetas: cuánto falta para el corte y para el límite de pago, y
// qué pagos estimó Konto.

import type { CardPeriod } from "../../lib/ledgerTypes";

/** Escribe «N días» con el plural correcto. */
function daysText(days: number): string {
  return days === 1 ? "1 día" : `${days} días`;
}

/**
 * Dice cuándo vence el pago de un periodo ya cortado: «Faltan 11 días», «Vence mañana»,
 * «Vence hoy» o «Venció hace 3 días». En un periodo pagado no importa cuánto falta.
 */
export function dueText(period: CardPeriod): string {
  const days = period.days_to_due;
  if (days > 1) {
    return `Faltan ${daysText(days)}`;
  }
  if (days === 1) {
    return "Vence mañana";
  }
  if (days === 0) {
    return "Vence hoy";
  }
  return `Venció hace ${daysText(-days)}`;
}

/** Dice cuándo corta el periodo en curso: «Corta en 22 días», «Corta mañana» o «Corta hoy». */
export function statementText(period: CardPeriod): string {
  const days = period.days_to_statement;
  if (days > 1) {
    return `Corta en ${daysText(days)}`;
  }
  return days === 1 ? "Corta mañana" : "Corta hoy";
}

/**
 * Nombra los pagos de un periodo que estimó Konto (D-062): «el pago para no generar intereses y
 * el pago mínimo», solo uno de ellos, o vacío si los dos están confirmados.
 */
export function estimatedText(period: CardPeriod): string {
  const target = period.no_interest_payment_source === "estimated";
  const minimum = period.minimum_payment_source === "estimated";
  if (target && minimum) {
    return "el pago para no generar intereses y el pago mínimo";
  }
  if (target) {
    return "el pago para no generar intereses";
  }
  return minimum ? "el pago mínimo" : "";
}
