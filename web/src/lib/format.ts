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

/**
 * Escribe un tipo de cambio sin los ceros que sobran: el servidor manda «17.250000» y se
 * muestra «17.25». Conserva al menos dos decimales para que se lea como cantidad de dinero.
 */
export function formatRate(rate: string): string {
  const match = /^(\d+)\.(\d*?)0*$/.exec(rate);
  const [, whole, decimals] = match ?? [];
  if (whole === undefined || decimals === undefined) {
    return rate;
  }
  return `${whole}.${decimals.padEnd(2, "0")}`;
}

/** Formatea un número entero con separador de miles: 12345 pasa a «12,345». */
export function formatCount(value: number): string {
  if (!Number.isFinite(value)) {
    return NO_VALUE;
  }
  const whole = Math.round(value);
  return `${whole < 0 ? "-" : ""}${groupThousands(String(Math.abs(whole)))}`;
}

/** Formatea un tamaño en bytes con la unidad que le queda: «512 B», «3.4 MB», «18.2 GB». */
export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) {
    return NO_VALUE;
  }
  const units = ["B", "KB", "MB", "GB", "TB"];
  let value = bytes;
  let unit = 0;
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024;
    unit += 1;
  }
  return unit === 0 ? `${value} B` : `${value.toFixed(1)} ${units[unit]}`;
}

/** Importe con comas de miles bien puestas, como «12,345.50». */
const THOUSANDS_PATTERN = /^-?\d{1,3}(,\d{3})+(\.\d{0,2})?$/;

/** Importe con coma decimal, como «245,50»: así lo escriben algunos teclados del celular. */
const DECIMAL_COMMA_PATTERN = /^-?\d+,\d{1,2}$/;

/**
 * Lee un importe escrito por el usuario y lo devuelve en centavos: «1,234.5», «$245»,
 * «245.50» y «245,50» valen. La coma es de miles si separa grupos de tres cifras y decimal si
 * va sola con uno o dos decimales; en cualquier otro lugar el importe no vale, para no guardar
 * cien veces más de lo que se quiso escribir. Devuelve null si no es un importe con hasta dos
 * decimales, o si es negativo y no se permiten.
 */
export function parseAmount(text: string, allowNegative = false): number | null {
  let clean = text.replace(/[\s$]/g, "");
  if (clean.includes(",")) {
    if (THOUSANDS_PATTERN.test(clean)) {
      clean = clean.replace(/,/g, "");
    } else if (DECIMAL_COMMA_PATTERN.test(clean)) {
      clean = clean.replace(",", ".");
    } else {
      return null;
    }
  }
  const match = /^(-?)(\d+)(?:\.(\d{0,2}))?$/.exec(clean);
  if (match === null) {
    return null;
  }
  const negative = match[1] === "-";
  if (negative && !allowNegative) {
    return null;
  }
  const cents = Number(match[2]) * 100 + Number((match[3] ?? "").padEnd(2, "0"));
  if (!Number.isSafeInteger(cents)) {
    return null;
  }
  return negative ? -cents : cents;
}

/** Escribe centavos como texto para un campo de importe: 24550 pasa a «245.50». */
export function centsToInput(cents: number | null | undefined): string {
  if (cents === null || cents === undefined || !Number.isFinite(cents)) {
    return "";
  }
  const sign = cents < 0 ? "-" : "";
  const absolute = Math.abs(Math.round(cents));
  return `${sign}${Math.floor(absolute / 100)}.${String(absolute % 100).padStart(2, "0")}`;
}
