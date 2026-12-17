// Tipos de la importación de estados de cuenta (sección 10, etapa 6), tal como los devuelve la
// API. El contrato está en internal/ledger/imports.go, import_lines.go e import_review.go.

import type { ImportStatus } from "./types";

/** Clase de cuenta que admite importación. */
export type ImportAccountKind = "credit_card" | "debit";

/** Sentido de una línea: cargo (sale) o abono (entra). */
export type LineDirection = "out" | "in";

/** Clase de una línea: cargo o abono común, pago a la tarjeta o mensualidad de MSI. */
export type LineKind = "movement" | "payment" | "installment";

/** Qué se hace con una línea al confirmar: importarla, omitirla o unirla a un movimiento. */
export type LineDecision = "import" | "skip" | "merge";

/** Por qué una línea se parece a un movimiento que ya existe (sección 10.6). */
export type MatchReason = "duplicate" | "captured" | "payment" | "installment";

/** Datos del resumen del estado de cuenta; los que no se encontraron no vienen. */
export interface ImportSummary {
  period_start?: string;
  statement_date?: string;
  due_date?: string;
  opening_balance_cents?: number;
  statement_balance_cents?: number;
  minimum_payment_cents?: number;
  no_interest_payment_cents?: number;
  total_charges_cents?: number;
  total_credits_cents?: number;
}

/** Aviso de la lectura (totales que no cuadran, lectura genérica, OCR…), ya en español. */
export interface ImportWarning {
  code: string;
  message: string;
  page?: number;
  line?: number;
}

/** Sumas de las líneas y si cuadran con los totales del resumen. */
export interface ImportTotals {
  charges_cents: number;
  credits_cents: number;
  /** El resumen trae los dos totales para comparar. */
  checked: boolean;
  balanced: boolean;
}

/** Importación de un estado de cuenta. */
export interface StatementImport {
  id: string;
  account_id: string;
  account_name: string;
  account_kind: ImportAccountKind;
  profile_id: string | null;
  profile_name: string;
  profile_version: number | null;
  generic: boolean;
  file_name: string;
  status: ImportStatus;
  /** text u ocr, ya leída. */
  extraction_method: "text" | "ocr" | null;
  page_count: number | null;
  summary: ImportSummary;
  warnings: ImportWarning[];
  totals: ImportTotals;
  card_period_id: string | null;
  /** Motivo fijo si falló. */
  error: string;
  line_count: number;
  queued_at: string;
  finished_at: string | null;
  confirmed_at: string | null;
  created_by: string | null;
  created_at: string;
}

/** Movimiento que ya existe y al que se parece una línea. */
export interface LineMatch {
  transaction_id: string;
  reason: MatchReason;
  date: string;
  description: string;
  amount_cents: number;
  type: string;
  category_name: string | null;
}

/** Línea leída de un estado de cuenta, con lo que propone la conciliación. */
export interface ImportLine {
  id: string;
  line_no: number;
  page: number;
  text_line: number;
  date: string;
  description: string;
  amount_cents: number;
  direction: LineDirection;
  kind: LineKind;
  original_currency: string | null;
  original_amount_cents: number | null;
  plastic_last4: string | null;
  installment_number: number | null;
  installment_months: number | null;
  /** De 0 a 1; menos de 0.8 es baja (OCR). */
  confidence: number;
  category_id: string | null;
  category_name: string | null;
  person_id: string | null;
  person_name: string | null;
  decision: LineDecision;
  match: LineMatch | null;
  transaction_id: string | null;
}

/** Perfil de lectura que se puede elegir al subir. */
export interface StatementProfileOption {
  id: string;
  name: string;
  bank_id: string | null;
  bank_name: string;
  kind: ImportAccountKind | null;
  generic: boolean;
  version: number;
}

/** Datos del resumen que se corrigen en la vista previa: se mandan todos. */
export interface ImportSummaryInput {
  period_start: string;
  statement_date: string;
  due_date: string;
  opening_balance_cents: number | null;
  statement_balance_cents: number | null;
  minimum_payment_cents: number | null;
  no_interest_payment_cents: number | null;
  total_charges_cents: number | null;
  total_credits_cents: number | null;
}

/** Datos de una línea que se corrigen en la vista previa: se mandan todos. */
export interface ImportLineInput {
  date: string;
  description: string;
  amount_cents: number;
  direction: LineDirection;
  kind: LineKind;
  category_id: string | null;
  person_id: string | null;
  decision: LineDecision;
}

/** Acción por lote: lo que venga se aplica a las líneas en que tiene sentido. */
export interface ImportLinesBatch {
  line_ids: string[];
  category_id?: string;
  person_id?: string;
  decision?: LineDecision;
}

/** Resultado de una acción por lote. */
export interface BatchResult {
  updated: number;
  skipped: number;
}

/** Confianza por debajo de la cual una línea se resalta (sección 10.7). */
export const LOW_CONFIDENCE = 0.8;
