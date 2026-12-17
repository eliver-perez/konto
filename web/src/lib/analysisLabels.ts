// Textos del análisis de la etapa 8 para mostrar en la interfaz: frecuencias y estados de los
// gastos recurrentes y nombres de comercios.

import type { RecurringFrequency, RecurringSeries, RecurringStatus } from "./analysisTypes";

/** Frecuencias de una serie, como se dicen en la interfaz. */
export const RECURRING_FREQUENCY_LABELS: Record<RecurringFrequency, string> = {
  weekly: "Semanal",
  biweekly: "Quincenal",
  monthly: "Mensual",
  bimonthly: "Bimestral",
  quarterly: "Trimestral",
  yearly: "Anual",
};

/** Estados de una serie. */
export const RECURRING_STATUS_LABELS: Record<RecurringStatus, string> = {
  suggested: "Por confirmar",
  confirmed: "Confirmado",
  ignored: "Ignorado",
  ended: "Terminado",
};

/**
 * Nombre de un comercio a partir de su clave normalizada, con mayúscula inicial en cada palabra
 * («NETFLIX COM» → «Netflix Com»).
 */
export function merchantLabel(key: string): string {
  return key
    .toLowerCase()
    .split(" ")
    .filter((word) => word !== "")
    .map((word) => word.charAt(0).toUpperCase() + word.slice(1))
    .join(" ");
}

/**
 * Nombre con que se muestra una serie: el que le dio el Titular o, si no tiene, el de su
 * comercio.
 */
export function seriesName(series: Pick<RecurringSeries, "name" | "merchant_key">): string {
  if (series.name.trim() !== "") {
    return series.name;
  }
  return merchantLabel(series.merchant_key);
}
