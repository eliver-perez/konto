// Tipos de los CFDI (sección 11, etapas 7 y 8) tal como los manda la API. Los campos van en inglés,
// igual que en internal/ledger/cfdi.go, cfdi_links.go y cfdi_allocation.go; los importes, en
// centavos. Desde la etapa 8 una factura se liga con varios movimientos y un movimiento con varias
// facturas (D-079).

import type { Page } from "./types";

/** Tipo de comprobante: ingreso, egreso (nota de crédito) o pago. */
export type CfdiKind = "I" | "E" | "P";

/** Sentido de un CFDI para el espacio. */
export type CfdiDirection = "issued" | "received";

/**
 * Estado de un CFDI: pendiente, pagada en parte (solo facturas con algo aplicado y saldo), ligado
 * (factura pagada o complemento con sus pagos ligados) o ignorado.
 */
export type CfdiStatus = "pending" | "partial" | "linked" | "ignored";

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
  /** Lo que le queda al movimiento sin factura, en la moneda de su cuenta. */
  free_cents: number;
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
  /** En un complemento: por qué sus importes no cuadran (entonces no aplica nada). */
  payment_error: string | null;
  file_name: string;
  direction: CfdiDirection | null;
  status: CfdiStatus;
  /**
   * En una factura, en su moneda: lo aplicado (ligas a mano más lo pagado en complementos que
   * cuentan), lo que le falta, lo aplicado de más y lo pagado solo por complementos.
   */
  applied_cents: number;
  balance_cents: number;
  over_applied_cents: number;
  paid_cents: number;
  /** Cuántos movimientos tiene ligados (en un complemento, los de sus pagos). */
  linked_transactions: number;
  /** En la lista: el movimiento que mejor coincide, si el CFDI está pendiente. */
  proposal?: CfdiTransaction | null;
  created_at: string;
}

/** Origen de una liga: a mano (factura con movimiento) o de un complemento de pago. */
export type CfdiLinkSource = "manual" | "complement";

/** Una liga entre una factura y un movimiento, como sale en el detalle de los dos. */
export interface CfdiLinkView {
  id: string;
  source: CfdiLinkSource;
  /** La factura; null en la liga de un complemento cuya factura aún no está en Konto. */
  document_id: string | null;
  document_uuid: string;
  document_label: string;
  document_currency: string;
  /** Nombre de la otra parte de la factura. */
  counterpart: string;
  transaction: CfdiTransaction;
  /** Lo aplicado a la factura (en su moneda) y lo que toma del movimiento (en la de su cuenta). */
  applied_cents: number;
  transaction_cents: number;
  equivalence: string;
  /** En una liga de complemento: el complemento y su número de pago. */
  payment_document_id: string | null;
  payment_uuid: string | null;
  payment_number: number | null;
}

/** Un documento relacionado de un complemento de pago. */
export interface CfdiPaymentLine {
  id: string;
  payment_document_id: string;
  payment_uuid: string;
  /** Estado del complemento: uno ignorado no cuenta para saldar la factura. */
  payment_status: CfdiStatus;
  /** Error de los importes del complemento: tampoco cuenta. */
  payment_error: string | null;
  counts: boolean;
  /** El pago (nodo Pago) al que pertenece: su lugar, fecha, moneda, monto y tipo de cambio. */
  payment_number: number;
  payment_date: string;
  payment_currency: string;
  payment_amount_cents: number;
  payment_exchange_rate: string | null;
  related_uuid: string;
  /** La factura, si está en el espacio. */
  related_document_id: string | null;
  related_label: string;
  /** Moneda de la factura y EquivalenciaDR (unidades de la factura por una del pago). */
  currency: string;
  equivalence: string | null;
  installment: number | null;
  previous_balance_cents: number | null;
  paid_cents: number;
  balance_cents: number | null;
  /** En una factura: el saldo que Konto esperaba antes de este pago. */
  expected_previous_cents: number | null;
  /** El movimiento con que se ligó este documento, si lo hay. */
  transaction_id: string | null;
}

/** Un pago (nodo Pago) de un complemento, con su movimiento o los que podrían serlo. */
export interface CfdiPaymentGroup {
  number: number;
  date: string;
  currency: string;
  amount_cents: number;
  exchange_rate: string | null;
  /** Si el pago se puede ligar: el complemento cuenta y trae sus equivalencias. */
  linkable: boolean;
  transaction: CfdiTransaction | null;
  candidates: CfdiTransaction[];
}

/** El detalle de un CFDI: sus ligas, sus pagos y los movimientos que podrían ser el suyo. */
export interface CfdiDetail extends CfdiDocument {
  links: CfdiLinkView[];
  payments: CfdiPaymentLine[];
  /** En un complemento: sus pagos. */
  payment_groups: CfdiPaymentGroup[];
  /** En una factura con saldo: movimientos con ese importe libre cerca de su fecha. */
  candidates: CfdiTransaction[];
  /** Tipo de movimiento que le toca; vacío si no tiene sentido. */
  expected_type: CfdiTransactionType | "";
  /** Avisos del CFDI: un saldo anterior que no cuadra o algo aplicado de más. */
  warnings: string[];
  /** Avisos de la acción que se acaba de hacer (solo en su respuesta). */
  notices?: string[];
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
  /** En un complemento con varios pagos: cuál. */
  payment_number?: number;
}

/** Datos para ligar un CFDI con un movimiento. Sin importes, Konto propone lo que cabe. */
export interface CfdiLinkInput {
  transaction_id: string;
  applied_cents?: number;
  transaction_cents?: number;
  payment_number?: number;
}

/** Qué se suelta: una liga de una factura, un pago de un complemento o, vacío, todo. */
export interface CfdiUnlinkInput {
  link_id?: string;
  payment_number?: number;
}

/** Las facturas ligadas a un movimiento, en su detalle. */
export interface TransactionCfdi {
  links: CfdiLinkView[];
  /** Lo que aplica a facturas y lo que le queda sin factura, en la moneda de su cuenta. */
  assigned_cents: number;
  unassigned_cents: number;
}

/** Una factura en el reparto de un movimiento: elegida o solo ofrecida. */
export interface CfdiAllocationInvoice {
  document: CfdiDocument;
  label: string;
  counterpart: string;
  selected: boolean;
  /** Lo más que se le puede aplicar desde este movimiento, en su moneda. */
  available_cents: number;
  applied_cents: number;
  transaction_cents: number;
  /** Unidades de la factura por una de la cuenta; null si Konto no la sabe. */
  rate: string | null;
}

/** El reparto de un movimiento entre facturas. */
export interface CfdiAllocation {
  transaction: CfdiTransaction;
  /** Ligas de complementos de pago: fijas, no se reparten aquí. */
  complement_links: CfdiLinkView[];
  complement_cents: number;
  /** Lo que el movimiento puede repartir a mano. */
  room_cents: number;
  invoices: CfdiAllocationInvoice[];
  assigned_cents: number;
  unassigned_cents: number;
}

/** Una parte del reparto que se guarda. */
export interface CfdiAllocationLink {
  document_id: string;
  applied_cents: number;
  transaction_cents: number;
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
