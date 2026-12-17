// Una función por cada operación de los CFDI y de los RFC del espacio (etapas 7 y 8). Como en
// ledgerEndpoints.ts, las pantallas llaman a estas funciones y nunca arman las rutas a mano. El
// contrato está en internal/httpapi/routes.go y handlers_cfdi.go.

import { API_PREFIX, queryString, request } from "./api";
import type {
  AddedTaxId,
  CfdiAllocation,
  CfdiAllocationLink,
  CfdiDetail,
  CfdiDirection,
  CfdiFilter,
  CfdiLinkInput,
  CfdiPage,
  CfdiTransactionInput,
  CfdiUnlinkInput,
  CfdiUploadSummary,
  TaxId,
} from "./cfdiTypes";
import type { ItemList } from "./types";

/** Tamaño de página de la lista de CFDI. */
export const CFDI_PAGE_SIZE = 50;

/** Prefijo de las rutas de CFDI de un espacio. */
function cfdiPath(spaceId: string): string {
  return `/spaces/${encodeURIComponent(spaceId)}/cfdi`;
}

/** Ruta de un CFDI. */
function documentPath(spaceId: string, documentId: string): string {
  return `${cfdiPath(spaceId)}/${encodeURIComponent(documentId)}`;
}

/** Una página de CFDI con los filtros dados y, si se filtró por mes, sus totales. */
export function listCfdi(spaceId: string, filter: CfdiFilter, cursor = ""): Promise<CfdiPage> {
  return request(
    "GET",
    cfdiPath(spaceId) +
      queryString({
        month: filter.month,
        direction: filter.direction,
        status: filter.status,
        kind: filter.kind,
        cursor,
        limit: CFDI_PAGE_SIZE,
      }),
  );
}

/** Sube uno o varios XML de CFDI, sueltos o en ZIP, en un solo formulario multipart. */
export function uploadCfdi(
  spaceId: string,
  files: ReadonlyArray<File>,
): Promise<CfdiUploadSummary> {
  const form = new FormData();
  for (const file of files) {
    form.append("files", file);
  }
  return request("POST", cfdiPath(spaceId), form);
}

/** El detalle de un CFDI. */
export function fetchCfdi(spaceId: string, documentId: string): Promise<CfdiDetail> {
  return request("GET", documentPath(spaceId, documentId));
}

/**
 * Dirección del XML original de un CFDI, para descargarlo con un enlace: es un GET con la cookie de
 * sesión, así que no pasa por request.
 */
export function cfdiXmlUrl(spaceId: string, documentId: string): string {
  return `${API_PREFIX}${documentPath(spaceId, documentId)}/xml`;
}

/** Dice si un CFDI se emitió o se recibió. */
export function setCfdiDirection(
  spaceId: string,
  documentId: string,
  direction: CfdiDirection,
): Promise<CfdiDetail> {
  return request("PUT", `${documentPath(spaceId, documentId)}/direction`, { direction });
}

/**
 * Liga un CFDI con un movimiento que ya existe: una factura por una parte o por lo que le falta;
 * un complemento, todas las facturas de uno de sus pagos.
 */
export function linkCfdi(
  spaceId: string,
  documentId: string,
  input: CfdiLinkInput,
): Promise<CfdiDetail> {
  return request("POST", `${documentPath(spaceId, documentId)}/link`, input);
}

/** Suelta una liga de una factura, un pago de un complemento o, sin datos, todas sus ligas. */
export function unlinkCfdi(
  spaceId: string,
  documentId: string,
  input: CfdiUnlinkInput = {},
): Promise<CfdiDetail> {
  return request("POST", `${documentPath(spaceId, documentId)}/unlink`, input);
}

/** Ruta del reparto de un movimiento entre facturas. */
function allocationPath(spaceId: string, transactionId: string): string {
  return `/spaces/${encodeURIComponent(spaceId)}/transactions/${encodeURIComponent(transactionId)}`;
}

/**
 * El reparto de un movimiento entre facturas. Sin documents, el que tiene guardado; con
 * documents (aunque vaya vacío), la propuesta de Konto para esas facturas. search busca facturas
 * para agregar.
 */
export function fetchCfdiAllocation(
  spaceId: string,
  transactionId: string,
  options: { documents?: ReadonlyArray<string>; search?: string } = {},
): Promise<CfdiAllocation> {
  const search = new URLSearchParams();
  if (options.documents !== undefined) {
    search.set("documents", options.documents.join(","));
  }
  if (options.search !== undefined && options.search !== "") {
    search.set("q", options.search);
  }
  const query = search.toString();
  return request(
    "GET",
    `${allocationPath(spaceId, transactionId)}/cfdi-allocation${query === "" ? "" : `?${query}`}`,
  );
}

/** Guarda el reparto de un movimiento: sus ligas a mano quedan como dice la lista. */
export function saveCfdiAllocation(
  spaceId: string,
  transactionId: string,
  links: ReadonlyArray<CfdiAllocationLink>,
): Promise<CfdiAllocation> {
  return request("PUT", `${allocationPath(spaceId, transactionId)}/cfdi-links`, { links });
}

/** Crea el ingreso, el gasto o la devolución de un CFDI y lo liga. */
export function createCfdiTransaction(
  spaceId: string,
  documentId: string,
  input: CfdiTransactionInput,
): Promise<CfdiDetail> {
  return request("POST", `${documentPath(spaceId, documentId)}/transaction`, input);
}

/** Ignora un CFDI: no se liga ni cuenta en los totales. */
export function ignoreCfdi(spaceId: string, documentId: string): Promise<CfdiDetail> {
  return request("POST", `${documentPath(spaceId, documentId)}/ignore`);
}

/** Vuelve a pendiente un CFDI ignorado. */
export function restoreCfdi(spaceId: string, documentId: string): Promise<CfdiDetail> {
  return request("POST", `${documentPath(spaceId, documentId)}/restore`);
}

/** Prefijo de las rutas de los RFC de un espacio. */
function taxIdsPath(spaceId: string): string {
  return `/spaces/${encodeURIComponent(spaceId)}/tax-ids`;
}

/** Los RFC del espacio. */
export function listTaxIds(spaceId: string): Promise<ItemList<TaxId>> {
  return request("GET", taxIdsPath(spaceId));
}

/** Agrega un RFC al espacio. */
export function addTaxId(
  spaceId: string,
  input: { rfc: string; name: string },
): Promise<AddedTaxId> {
  return request("POST", taxIdsPath(spaceId), input);
}

/** Quita un RFC del espacio. */
export function removeTaxId(spaceId: string, taxId: string): Promise<void> {
  return request("DELETE", `${taxIdsPath(spaceId)}/${encodeURIComponent(taxId)}`);
}
