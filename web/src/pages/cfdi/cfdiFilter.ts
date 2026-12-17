// Filtros de la lista de CFDI en la dirección de la página, con nombres en español porque los ve
// el usuario: ?mes=2026-11&sentido=emitido&estado=pendiente&tipo=I. Sin mes se ve el mes actual;
// mes=todos trae todos los meses (y entonces no hay totales).

import type { CfdiFilter, CfdiKind, CfdiStatus } from "../../lib/cfdiTypes";

/** Valor de ?mes= que pide todos los meses. */
export const ALL_MONTHS = "todos";

/** Sentidos del filtro con su nombre en la dirección. */
const DIRECTIONS: Record<string, CfdiFilter["direction"]> = {
  emitido: "issued",
  recibido: "received",
  "sin-sentido": "unknown",
};

/** Estados del filtro con su nombre en la dirección. */
const STATUSES: Record<string, CfdiStatus> = {
  pendiente: "pending",
  "pagada-en-parte": "partial",
  ligado: "linked",
  ignorado: "ignored",
};

/** Tipos de comprobante del filtro. */
const KINDS: ReadonlyArray<CfdiKind> = ["I", "E", "P"];

/** Busca el nombre en la dirección de un valor del filtro. */
function nameOf<Value>(table: Record<string, Value>, value: Value): string {
  return Object.entries(table).find(([, item]) => item === value)?.[0] ?? "";
}

/** Lee los filtros de la dirección. currentMonth es el mes que se ve si no dice ninguno. */
export function readCfdiFilter(params: URLSearchParams, currentMonth: string): CfdiFilter {
  const month = params.get("mes") ?? "";
  const kind = params.get("tipo") ?? "";
  return {
    month: month === ALL_MONTHS ? "" : /^\d{4}-\d{2}$/.test(month) ? month : currentMonth,
    direction: DIRECTIONS[params.get("sentido") ?? ""] ?? "",
    status: STATUSES[params.get("estado") ?? ""] ?? "",
    kind: KINDS.includes(kind as CfdiKind) ? (kind as CfdiKind) : "",
  };
}

/** Escribe los filtros en la dirección. El mes actual no se escribe: es el de omisión. */
export function cfdiParams(filter: CfdiFilter, currentMonth: string): URLSearchParams {
  const params = new URLSearchParams();
  if (filter.month === "") {
    params.set("mes", ALL_MONTHS);
  } else if (filter.month !== currentMonth) {
    params.set("mes", filter.month);
  }
  if (filter.direction !== "") {
    params.set("sentido", nameOf(DIRECTIONS, filter.direction));
  }
  if (filter.status !== "") {
    params.set("estado", nameOf(STATUSES, filter.status));
  }
  if (filter.kind !== "") {
    params.set("tipo", filter.kind);
  }
  return params;
}
