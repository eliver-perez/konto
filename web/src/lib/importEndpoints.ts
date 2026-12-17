// Una función por cada operación de la importación de estados de cuenta (etapa 6). Como en
// ledgerEndpoints.ts, las pantallas llaman a estas funciones y nunca arman las rutas a mano. El
// contrato está en internal/httpapi/routes.go y handlers_imports.go.

import { queryString, request } from "./api";
import type {
  BatchResult,
  ImportLine,
  ImportLineInput,
  ImportLinesBatch,
  ImportSummaryInput,
  StatementImport,
  StatementProfileOption,
} from "./importTypes";
import type { ItemList } from "./types";

/** Prefijo de las rutas de importaciones de un espacio. */
function importsPath(spaceId: string): string {
  return `/spaces/${encodeURIComponent(spaceId)}/imports`;
}

/** Ruta de una importación. */
function importPath(spaceId: string, importId: string): string {
  return `${importsPath(spaceId)}/${encodeURIComponent(importId)}`;
}

/** Importaciones del espacio, de la más reciente a la más antigua; opcionalmente de una cuenta. */
export function listImports(spaceId: string, accountId = ""): Promise<ItemList<StatementImport>> {
  return request("GET", importsPath(spaceId) + queryString({ account_id: accountId }));
}

/**
 * Sube el PDF de un estado de cuenta para importarlo a una cuenta. Sin perfil, Konto lo elige al
 * leer. El archivo viaja en un formulario multipart.
 */
export function uploadStatement(
  spaceId: string,
  accountId: string,
  profileId: string,
  file: File,
): Promise<StatementImport> {
  const form = new FormData();
  form.set("account_id", accountId);
  if (profileId !== "") {
    form.set("profile_id", profileId);
  }
  form.set("file", file);
  return request("POST", importsPath(spaceId), form);
}

/** Una importación. */
export function fetchImport(spaceId: string, importId: string): Promise<StatementImport> {
  return request("GET", importPath(spaceId, importId));
}

/** Líneas de una importación con lo que propone la conciliación. */
export function listImportLines(spaceId: string, importId: string): Promise<ItemList<ImportLine>> {
  return request("GET", `${importPath(spaceId, importId)}/lines`);
}

/** Perfiles de lectura que se pueden elegir; con cuenta, primero los de su banco. */
export function listImportProfiles(
  spaceId: string,
  accountId = "",
): Promise<ItemList<StatementProfileOption>> {
  return request(
    "GET",
    `/spaces/${encodeURIComponent(spaceId)}/import-profiles` +
      queryString({ account_id: accountId }),
  );
}

/** Corrige los datos del resumen de una importación en revisión. */
export function updateImportSummary(
  spaceId: string,
  importId: string,
  input: ImportSummaryInput,
): Promise<StatementImport> {
  return request("PUT", `${importPath(spaceId, importId)}/summary`, input);
}

/** Corrige una línea de una importación en revisión. */
export function updateImportLine(
  spaceId: string,
  importId: string,
  lineId: string,
  input: ImportLineInput,
): Promise<ImportLine> {
  return request(
    "PUT",
    `${importPath(spaceId, importId)}/lines/${encodeURIComponent(lineId)}`,
    input,
  );
}

/** Aplica una acción por lote a varias líneas. */
export function updateImportLines(
  spaceId: string,
  importId: string,
  batch: ImportLinesBatch,
): Promise<BatchResult> {
  return request("POST", `${importPath(spaceId, importId)}/lines/batch`, batch);
}

/** Vuelve a conciliar las líneas por importar que no se parecen a nada. */
export function rematchImport(spaceId: string, importId: string): Promise<ItemList<ImportLine>> {
  return request("POST", `${importPath(spaceId, importId)}/rematch`);
}

/** Confirma una importación en revisión. */
export function confirmImport(spaceId: string, importId: string): Promise<StatementImport> {
  return request("POST", `${importPath(spaceId, importId)}/confirm`);
}

/** Descarta una importación en cola, en revisión o fallida. */
export function discardImport(spaceId: string, importId: string): Promise<StatementImport> {
  return request("POST", `${importPath(spaceId, importId)}/discard`);
}
