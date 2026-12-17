// Textos de los CFDI en pantalla: nombres de tipos, sentidos, estados y resultados de subida, y
// los ayudantes que arman el título y la otra parte de un CFDI.

import type { BadgeTone } from "../components/Badge";
import type {
  CfdiDirection,
  CfdiDocument,
  CfdiKind,
  CfdiStatus,
  CfdiTransactionType,
  CfdiUploadStatus,
} from "./cfdiTypes";

/** Nombre de cada tipo de comprobante. */
export const CFDI_KIND_LABELS: Record<CfdiKind, string> = {
  I: "Factura",
  E: "Nota de crédito",
  P: "Complemento de pago",
};

/** Nombre de cada sentido. */
export const CFDI_DIRECTION_LABELS: Record<CfdiDirection, string> = {
  issued: "Emitido",
  received: "Recibido",
};

/** Nombre de cada estado. Una factura ligada se muestra como «Pagada» (cfdiStatusLabel). */
export const CFDI_STATUS_LABELS: Record<CfdiStatus, string> = {
  pending: "Pendiente",
  partial: "Pagada en parte",
  linked: "Ligado",
  ignored: "Ignorado",
};

/** Tono de la etiqueta de cada estado. */
export const CFDI_STATUS_TONES: Record<CfdiStatus, BadgeTone> = {
  pending: "warning",
  partial: "warning",
  linked: "positive",
  ignored: "neutral",
};

/**
 * Nombre del estado de un CFDI: una factura o nota de crédito sin saldo está «Pagada»; un
 * complemento con sus pagos ligados, «Ligado».
 */
export function cfdiStatusLabel(document: Pick<CfdiDocument, "kind" | "status">): string {
  if (document.kind !== "P" && document.status === "linked") {
    return "Pagada";
  }
  return CFDI_STATUS_LABELS[document.status];
}

/** Nombre de cada resultado de subida. */
export const CFDI_UPLOAD_LABELS: Record<CfdiUploadStatus, string> = {
  new: "Nuevo",
  duplicate: "Repetido",
  error: "Con error",
  skipped: "Omitido",
};

/** Tono de la etiqueta de cada resultado de subida. */
export const CFDI_UPLOAD_TONES: Record<CfdiUploadStatus, BadgeTone> = {
  new: "positive",
  duplicate: "neutral",
  error: "negative",
  skipped: "neutral",
};

/** Nombre del movimiento que le toca a un CFDI, con artículo («un ingreso»). */
export const CFDI_TRANSACTION_LABELS: Record<CfdiTransactionType, string> = {
  income: "un ingreso",
  expense: "un gasto",
  refund: "una devolución",
};

/** Serie y folio de un CFDI («A-101»), o vacío si no trae ninguno. */
export function cfdiLabel(document: Pick<CfdiDocument, "series" | "folio">): string {
  return [document.series, document.folio].filter((part) => part !== "").join("-");
}

/** Título de un CFDI: su tipo con la serie y el folio («Factura A-101»). */
export function cfdiTitle(document: CfdiDocument): string {
  const label = cfdiLabel(document);
  return label === ""
    ? CFDI_KIND_LABELS[document.kind]
    : `${CFDI_KIND_LABELS[document.kind]} ${label}`;
}

/**
 * La otra parte de un CFDI: el receptor si lo emitió el espacio, el emisor si lo recibió. Sin
 * sentido, el emisor. Devuelve el nombre (o el RFC si no trae nombre) y el RFC.
 */
export function cfdiCounterpart(document: CfdiDocument): { name: string; rfc: string } {
  if (document.direction === "issued") {
    return { name: document.receiver_name || document.receiver_rfc, rfc: document.receiver_rfc };
  }
  return { name: document.issuer_name || document.issuer_rfc, rfc: document.issuer_rfc };
}

/** Importe que cuenta de un CFDI: lo pagado en un complemento, el total en lo demás. */
export function cfdiAmount(document: CfdiDocument): { cents: number; currency: string } {
  if (document.kind === "P") {
    return {
      cents: document.payment_amount_cents ?? 0,
      currency: document.payment_currency ?? "MXN",
    };
  }
  return { cents: document.total_cents, currency: document.currency };
}

/** Fecha que cuenta de un CFDI: la del pago en un complemento, la del comprobante en lo demás. */
export function cfdiDate(document: CfdiDocument): string {
  return document.kind === "P" && document.payment_date !== null
    ? document.payment_date
    : document.issue_date;
}
