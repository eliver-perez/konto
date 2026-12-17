// Tipos de los CFDI (sección 11, etapa 7) tal como los manda la API. Los campos van en inglés,
// igual que en internal/ledger/cfdi.go; los importes, en centavos.

import type { Page } from "./types";

/** Tipo de comprobante: ingreso, egreso (nota de crédito) o pago. */
export type CfdiKind = "I" | "E" | "P";

/** Sentido de un CFDI para el espacio. */
export type CfdiDirection = "issued" | "received";

/** Estado de un CFDI. */
export type CfdiStatus = "pending" | "linked" | "ignored";

/** Tipo del movimiento que le corresponde a un CFDI. */
export type CfdiTransactionType = "income" | "expense" | "refund";

/** Movimiento ligado a un CFDI o propuesto para él. */
export interface CfdiTransaction {
  id: string;
  date: string;
  description: string;
  direction: "in" | "out";
  type: CfdiTransactionType;
  amount_cents: number;
  account_name: string;
  account_currency: string;
  /** Días entre el movimiento y la fecha del CFDI (en una propuesta). */
  days_apart: number;
}

/** Un CFDI del espacio, como sale en la lista. */
export interface CfdiDocument {
  id: string;
  uuid: string;
  version: string;
  kind: CfdiKind;
  series: string;
  folio: string;
  issuer_rfc: string;
  issuer_name: string;
  receiver_rfc: string;
  receiver_name: string;
  issue_date: string;
  currency: string;
  exchange_rate: string;
  subtotal_cents: number;
  discount_cents: number;
  taxes_cents: number;
  withheld_cents: number;
  total_cents: number;
  /** Total en pesos con el tipo de cambio del CFDI. */
  total_base_cents: number;
  payment_method: "PUE" | "PPD" | null;
  payment_form: string;
  /** Solo en un complemento de pago: la fecha, la moneda y la suma de lo pagado. */
  payment_date: string | null;
  payment_currency: string | null;
  payment_amount_cents: number | null;
  file_name: string;
  direction: CfdiDirection | null;
  status: CfdiStatus;
  /** En una factura: lo pagado según los complementos y si ya está saldada. */
  paid_cents: number;
  settled: boolean;
  transaction: CfdiTransaction | null;
  /** En la lista: el movimiento que mejor coincide, si el CFDI está pendiente. */
  proposal?: CfdiTransaction | null;
  created_at: string;
}

/** Un documento relacionado de un complemento de pago. */
export interface CfdiPaymentLine {
  payment_document_id: string;
  payment_uuid: string;
  /** Estado del complemento: uno ignorado no cuenta para saldar la factura. */
  payment_status: CfdiStatus;
  payment_date: string;
  related_uuid: string;
  /** La factura, si está en el espacio. */
  related_document_id: string | null;
  related_label: string;
  currency: string;
  installment: number | null;
  previous_balance_cents: number | null;
  paid_cents: number;
  balance_cents: number | null;
}

/** El detalle de un CFDI: sus pagos y los movimientos que podrían ser el suyo. */
export interface CfdiDetail extends CfdiDocument {
  payments: CfdiPaymentLine[];
  candidates: CfdiTransaction[];
  /** Tipo de movimiento que le toca; vacío si no tiene sentido. */
  expected_type: CfdiTransactionType | "";
}

/** Filtros de la lista. Vacíos no filtran; month vacío trae todos los meses. */
export interface CfdiFilter {
  month: string;
  direction: "" | CfdiDirection | "unknown";
  status: "" | CfdiStatus;
  kind: "" | CfdiKind;
}

/** Sumas de un sentido en un mes, en pesos. */
export interface CfdiTotals {
  count: number;
  pending: number;
  subtotal_cents: number;
  discount_cents: number;
  taxes_cents: number;
  withheld_cents: number;
  total_cents: number;
}

/** Totales de un mes: lo emitido, lo recibido y cuántos no tienen sentido. */
export interface CfdiMonthTotals {
  month: string;
  issued: CfdiTotals;
  received: CfdiTotals;
  unknown: number;
}

/** Página de la lista, con los totales si se filtró por mes. */
export interface CfdiPage extends Page<CfdiDocument> {
  totals: CfdiMonthTotals | null;
}

/** Resultado de un archivo de una subida. */
export type CfdiUploadStatus = "new" | "duplicate" | "error" | "skipped";

/** Un archivo de una subida con su resultado. */
export interface CfdiUploadResult {
  file_name: string;
  status: CfdiUploadStatus;
  message: string;
  document: CfdiDocument | null;
}

/** Resultado de una subida: cada archivo y las cuentas por resultado. */
export interface CfdiUploadSummary {
  results: CfdiUploadResult[];
  new: number;
  duplicates: number;
  errors: number;
  skipped: number;
  /** CFDI nuevos sin sentido: hay que decir si se emitieron o se recibieron. */
  unknown: number;
}

/** Datos del movimiento que se crea desde un CFDI. Lo vacío lo propone Konto. */
export interface CfdiTransactionInput {
  account_id: string;
  date?: string;
  description?: string;
  notes?: string;
  category_id?: string;
  person_id?: string;
  is_business?: boolean;
}

/** El CFDI ligado a un movimiento, en su detalle. */
export interface CfdiLink {
  id: string;
  uuid: string;
  kind: CfdiKind;
  direction: CfdiDirection | null;
  /** Nombre de la otra parte. */
  counterpart: string;
  /** Serie y folio («A-101»). */
  label: string;
}

/** Un RFC del espacio. */
export interface TaxId {
  id: string;
  rfc: string;
  name: string;
  created_at: string;
}

/** El RFC recién agregado y cuántos CFDI sin sentido quedaron clasificados con él. */
export interface AddedTaxId extends TaxId {
  classified: number;
}
