// Escalas y textos de las gráficas del tablero. Las gráficas son SVG propio (D-083): aquí están
// las cuentas que no dependen de React, para probarlas aparte.

import { formatMonth } from "../../lib/dates";

/** Tope del eje cuando todo vale cero: $100, en centavos. */
const EMPTY_AXIS_TOP = 10_000;

/** Formato compacto de cifras en español de México: «12 k», «1.3 M». */
const COMPACT = new Intl.NumberFormat("es-MX", {
  notation: "compact",
  maximumFractionDigits: 1,
});

/** Paso redondo (1, 2, 2.5 o 5 por una potencia de diez) igual o mayor que el dado. */
export function niceStep(raw: number): number {
  if (!(raw > 0)) {
    return 1;
  }
  const power = 10 ** Math.floor(Math.log10(raw));
  for (const factor of [1, 2, 2.5, 5]) {
    if (factor * power >= raw) {
      return factor * power;
    }
  }
  return 10 * power;
}

/** Marcas de un eje con un paso dado, desde el múltiplo del paso que cubre el mínimo. */
function ticksWith(step: number, low: number, high: number): number[] {
  const bottom = low < 0 ? -Math.ceil(-low / step) * step : 0;
  const top = Math.max(Math.ceil(high / step) * step, bottom + step);
  // Se multiplica en vez de sumar para no acumular el error de los decimales.
  const count = Math.round((top - bottom) / step);
  const ticks: number[] = [];
  for (let index = 0; index <= count; index += 1) {
    ticks.push(bottom + index * step);
  }
  return ticks;
}

/**
 * Marcas del eje vertical, de menor a mayor: empiezan en cero (o en un múltiplo del paso por
 * debajo, si hay valores negativos) y terminan en un múltiplo redondo que cubre el máximo. De los
 * pasos que dan de dos a cuatro intervalos se queda con el que deja menos espacio vacío arriba;
 * así la línea aprovecha la altura sin llenar la gráfica de rayas. El cero siempre es una marca:
 * es la base desde la que se leen las alturas. Sin datos, el eje va de $0 a $100.
 */
export function axisTicks(low: number, high: number): number[] {
  const bottomValue = Math.min(low, 0);
  const topValue = Math.max(high, 0);
  if (topValue === bottomValue) {
    return [0, EMPTY_AXIS_TOP];
  }
  let best: number[] = [];
  for (const intervals of [2, 3, 4]) {
    const ticks = ticksWith(niceStep((topValue - bottomValue) / intervals), bottomValue, topValue);
    const span = (ticks[ticks.length - 1] ?? 0) - (ticks[0] ?? 0);
    const bestSpan = (best[best.length - 1] ?? 0) - (best[0] ?? 0);
    if (best.length === 0 || span < bestSpan) {
      best = ticks;
    }
  }
  return best;
}

/** Importe en centavos escrito corto para un eje: «$12 k», «-$500». */
export function compactMoney(cents: number): string {
  const sign = cents < 0 ? "-" : "";
  return `${sign}$${COMPACT.format(Math.abs(cents) / 100)}`;
}

/** Nombre corto de un mes «AAAA-MM» para el eje: «dic». */
export function shortMonth(month: string): string {
  return formatMonth(month).slice(0, 3);
}
