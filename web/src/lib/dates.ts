// Formato de fechas para mostrarlas en pantalla (sección 3.5): estilo es-MX, «09 dic 2026».
//
// Hay dos tipos de fecha:
//  - Días («2026-12-09»): el día que dice el banco. No tienen hora ni zona y no se convierten.
//  - Instantes («2026-12-09T20:15:00Z»): fechas de auditoría. Se muestran en una zona horaria.
//
// Los nombres de los meses se escriben aquí y no se piden a Intl, para que el resultado sea
// el mismo en todos los navegadores.

import { NO_VALUE } from "./format";

/** Abreviaturas de los meses en español, como se muestran en pantalla. */
const MONTHS = ["ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"];

/** Partes de un día del calendario. */
interface DayParts {
  year: number;
  month: number;
  day: number;
}

/** Separa un día «AAAA-MM-DD» en sus partes. Devuelve null si no tiene ese formato. */
function parseDay(day: string): DayParts | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(day);
  if (match === null) {
    return null;
  }
  const parts = { year: Number(match[1]), month: Number(match[2]), day: Number(match[3]) };
  if (parts.month < 1 || parts.month > 12 || parts.day < 1 || parts.day > 31) {
    return null;
  }
  return parts;
}

/** Escribe un número con dos cifras: 9 pasa a «09». */
function twoDigits(value: number): string {
  return String(value).padStart(2, "0");
}

/** Arma el texto «09 dic 2026». */
function dayText(parts: DayParts): string {
  return `${twoDigits(parts.day)} ${MONTHS[parts.month - 1]} ${parts.year}`;
}

/** Formatea un día del calendario: «2026-12-09» pasa a «09 dic 2026». */
export function formatDate(day: string | null | undefined): string {
  const parts = parseDay(day ?? "");
  return parts === null ? NO_VALUE : dayText(parts);
}

/** Partes de un instante en una zona horaria. */
interface InstantParts extends DayParts {
  hour: number;
  minute: number;
}

/**
 * Convierte el texto de un instante en fecha. El servidor manda hasta nueve decimales en
 * los segundos y no todos los navegadores los aceptan: se dejan en tres.
 */
function parseInstant(instant: string): Date | null {
  const date = new Date(instant.replace(/(\.\d{3})\d+/, "$1"));
  return Number.isNaN(date.getTime()) ? null : date;
}

/** Calcula el día y la hora de un instante en una zona horaria. */
function partsInZone(date: Date, timeZone: string | undefined): InstantParts {
  const formatter = new Intl.DateTimeFormat("en-US", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    hourCycle: "h23",
  });
  const values: Record<string, number> = {};
  for (const part of formatter.formatToParts(date)) {
    values[part.type] = Number(part.value);
  }
  return {
    year: values.year ?? 0,
    month: values.month ?? 1,
    day: values.day ?? 1,
    hour: values.hour ?? 0,
    minute: values.minute ?? 0,
  };
}

/**
 * Calcula las partes de un instante en la zona indicada. Si el navegador no conoce la zona,
 * usa la del propio navegador.
 */
function instantParts(instant: string | null | undefined, timeZone?: string): InstantParts | null {
  const date = parseInstant(instant ?? "");
  if (date === null) {
    return null;
  }
  try {
    return partsInZone(date, timeZone);
  } catch {
    return partsInZone(date, undefined);
  }
}

/**
 * Formatea un instante con día y hora: «09 dic 2026, 14:05».
 *
 * @param instant instante en formato RFC 3339, como lo manda la API.
 * @param timeZone zona horaria en la que se muestra; sin ella se usa la del navegador.
 */
export function formatDateTime(instant: string | null | undefined, timeZone?: string): string {
  const parts = instantParts(instant, timeZone);
  if (parts === null) {
    return NO_VALUE;
  }
  return `${dayText(parts)}, ${twoDigits(parts.hour)}:${twoDigits(parts.minute)}`;
}

/** Formatea solo el día de un instante: «09 dic 2026». */
export function formatInstantDay(instant: string | null | undefined, timeZone?: string): string {
  const parts = instantParts(instant, timeZone);
  return parts === null ? NO_VALUE : dayText(parts);
}

/**
 * Devuelve el instante en que empieza un día en la zona horaria del navegador, en formato
 * RFC 3339. Sirve para filtrar por fechas: la API recibe instantes, no días. Con un día
 * vacío o mal escrito devuelve una cadena vacía (sin filtro).
 *
 * @param day día «AAAA-MM-DD», como lo entrega un campo de fecha.
 * @param offsetDays días que se suman; con 1 se obtiene el inicio del día siguiente, que es
 *   el límite (excluido) de un rango que termina en ese día.
 */
export function startOfLocalDay(day: string, offsetDays = 0): string {
  const parts = parseDay(day);
  if (parts === null) {
    return "";
  }
  const date = new Date(parts.year, parts.month - 1, parts.day + offsetDays);
  return Number.isNaN(date.getTime()) ? "" : date.toISOString();
}

/**
 * Calcula cuántos milisegundos va adelantada una zona horaria respecto a UTC en un instante
 * (negativo en América). Lanza un error si el navegador no conoce la zona.
 */
function zoneOffset(instant: number, timeZone: string): number {
  // La comparación se hace al minuto: las zonas horarias no tienen desfases con segundos.
  const minute = Math.floor(instant / 60_000) * 60_000;
  const parts = partsInZone(new Date(minute), timeZone);
  return Date.UTC(parts.year, parts.month - 1, parts.day, parts.hour, parts.minute) - minute;
}

/**
 * Devuelve el instante en que empieza un día en una zona horaria, en formato RFC 3339. Es
 * startOfLocalDay para las vistas de un espacio, cuyos días son los de la zona del espacio
 * y no los del navegador (sección 3.5). Con un día vacío o mal escrito devuelve una cadena
 * vacía (sin filtro); si el navegador no conoce la zona, usa la suya.
 *
 * @param day día «AAAA-MM-DD», como lo entrega un campo de fecha.
 * @param timeZone zona horaria del espacio.
 * @param offsetDays días que se suman; con 1 se obtiene el límite (excluido) de un rango
 *   que termina en ese día.
 */
export function startOfDayInZone(day: string, timeZone: string, offsetDays = 0): string {
  const parts = parseDay(day);
  if (parts === null) {
    return "";
  }
  // La medianoche de ese día como si la zona fuera UTC; falta restarle el desfase de la zona.
  const wall = Date.UTC(parts.year, parts.month - 1, parts.day + offsetDays);
  if (Number.isNaN(wall)) {
    return "";
  }
  try {
    const first = wall - zoneOffset(wall, timeZone);
    // Segunda vuelta: cerca de un cambio de horario, el desfase en la primera aproximación
    // puede no ser el del instante buscado.
    return new Date(wall - zoneOffset(first, timeZone)).toISOString();
  } catch {
    return startOfLocalDay(day, offsetDays);
  }
}

/** Nombres completos de los meses, para encabezados como «diciembre 2026». */
const MONTH_NAMES = [
  "enero",
  "febrero",
  "marzo",
  "abril",
  "mayo",
  "junio",
  "julio",
  "agosto",
  "septiembre",
  "octubre",
  "noviembre",
  "diciembre",
];

/**
 * Devuelve el día de hoy «AAAA-MM-DD» en una zona horaria: el «hoy» de un espacio (sección
 * 3.5), que es el que el servidor pone por omisión al capturar. Si el navegador no conoce la
 * zona, usa la suya.
 *
 * @param now instante de referencia; por omisión, ahora. Las pruebas pasan uno fijo.
 */
export function todayInZone(timeZone: string, now: Date = new Date()): string {
  let parts: InstantParts;
  try {
    parts = partsInZone(now, timeZone);
  } catch {
    parts = partsInZone(now, undefined);
  }
  return `${parts.year}-${twoDigits(parts.month)}-${twoDigits(parts.day)}`;
}

/** Devuelve el mes «AAAA-MM» de un día «AAAA-MM-DD». */
export function monthOf(day: string): string {
  return day.slice(0, 7);
}

/** Formatea un mes «AAAA-MM» como «diciembre 2026». */
export function formatMonth(month: string): string {
  const parts = parseDay(`${month}-01`);
  return parts === null ? NO_VALUE : `${MONTH_NAMES[parts.month - 1]} ${parts.year}`;
}

/** Suma (o resta) meses a un mes «AAAA-MM»: shiftMonth("2026-12", 1) es «2027-01». */
export function shiftMonth(month: string, offset: number): string {
  const parts = parseDay(`${month}-01`);
  if (parts === null) {
    return month;
  }
  const total = parts.year * 12 + (parts.month - 1) + offset;
  return `${Math.floor(total / 12)}-${twoDigits((total % 12) + 1)}`;
}

/** Primer y último día «AAAA-MM-DD» de un mes «AAAA-MM», para filtrar una lista por mes. */
export function monthRange(month: string): { from: string; to: string } {
  const parts = parseDay(`${month}-01`);
  if (parts === null) {
    return { from: "", to: "" };
  }
  const last = new Date(Date.UTC(parts.year, parts.month, 0)).getUTCDate();
  return { from: `${month}-01`, to: `${month}-${twoDigits(last)}` };
}
