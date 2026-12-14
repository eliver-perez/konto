// Formato de importes para mostrarlos en pantalla (sección 3.5 de la especificación):
// estilo es-MX, «$1,234.56», y la moneda a la vista solo cuando no es la del espacio
// («US$45.00»).
//
// Se arma a mano y no con Intl.NumberFormat para que el resultado sea el mismo en todos los
// navegadores: Intl depende de los datos regionales de cada uno y, por ejemplo, escribe los
// dólares en es-MX como «USD 45.00».

/** Moneda de los espacios mientras no se indique otra. */
export const DEFAULT_CURRENCY = "MXN";

/** Texto que se muestra cuando no hay un valor que formatear. */
export const NO_VALUE = "—";

/** Prefijo de las monedas más comunes cuando no son la del espacio. */
const CURRENCY_PREFIX: Record<string, string> = {
  MXN: "MX$",
  USD: "US$",
  CAD: "CA$",
  EUR: "€",
  GBP: "£",
};

/** Separa los miles con comas: 1234567 pasa a «1,234,567». */
function groupThousands(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ",");
}

/**
 * Formatea un importe en centavos. Los importes siempre viajan como enteros en centavos,
 * nunca con decimales.
 *
 * @param cents importe en centavos; negativo para cargos o saldos en contra.
 * @param currency moneda del importe (código ISO de tres letras).
 * @param baseCurrency moneda del espacio; si es la misma, solo se muestra «$».
 */
export function formatMoney(
  cents: number,
  currency: string = DEFAULT_CURRENCY,
  baseCurrency: string = DEFAULT_CURRENCY,
): string {
  if (!Number.isFinite(cents)) {
    return NO_VALUE;
  }
  const whole = Math.round(cents);
  const absolute = Math.abs(whole);
  const units = Math.floor(absolute / 100);
  const fraction = String(absolute % 100).padStart(2, "0");
  const sign = whole < 0 ? "-" : "";
  const prefix = currency === baseCurrency ? "$" : (CURRENCY_PREFIX[currency] ?? `${currency} `);
  return `${sign}${prefix}${groupThousands(String(units))}.${fraction}`;
}

/** Formatea un número entero con separador de miles: 12345 pasa a «12,345». */
export function formatCount(value: number): string {
  if (!Number.isFinite(value)) {
    return NO_VALUE;
  }
  const whole = Math.round(value);
  return `${whole < 0 ? "-" : ""}${groupThousands(String(Math.abs(whole)))}`;
}
