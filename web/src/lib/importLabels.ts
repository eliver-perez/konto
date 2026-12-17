// Textos en español de los códigos de la importación de estados de cuenta (etapa 6).

import type { LineDecision, LineKind, MatchReason } from "./importTypes";

/** Nombre de cada decisión sobre una línea. */
export const DECISION_LABELS: Record<LineDecision, string> = {
  import: "Importar",
  skip: "Omitir",
  merge: "Unir",
};

/** Por qué una línea se parece a un movimiento que ya existe. */
export const MATCH_REASON_LABELS: Record<MatchReason, string> = {
  duplicate: "Ya entró con otra importación",
  captured: "Capturado a mano",
  payment: "Pago registrado",
  installment: "Mensualidad del plan de MSI",
};

/** Nombre de cada clase de línea. */
export const LINE_KIND_LABELS: Record<LineKind, string> = {
  movement: "Movimiento",
  payment: "Pago a la tarjeta",
  installment: "Mensualidad de MSI",
};

/** Cómo se sacó el texto del PDF. */
export const EXTRACTION_LABELS: Record<"text" | "ocr", string> = {
  text: "Texto del PDF",
  ocr: "OCR (escaneado)",
};
