// Llamadas a la API de los perfiles de lectura y su probador, en el panel del superadministrador
// (secciones 10.3, 10.8 y 16). Todas van bajo /admin/.

import { request } from "./api";
import type {
  ProfileDetail,
  ProfileExport,
  ProfileImportResult,
  ProfileInput,
  ProfileUpdate,
  ProfileVersionRules,
  StatementProfile,
  TestResult,
  TestText,
} from "./profileTypes";
import type { ItemList } from "./types";

/** Escribe un identificador dentro de una ruta. */
function segment(id: string): string {
  return encodeURIComponent(id);
}

/** Ruta de un perfil. */
function profilePath(id: string): string {
  return `/admin/profiles/${segment(id)}`;
}

/** Todos los perfiles, con el genérico primero. */
export function listProfiles(): Promise<ItemList<StatementProfile>> {
  return request("GET", "/admin/profiles");
}

/** Da de alta un perfil con el borrador inicial. */
export function createProfile(input: ProfileInput): Promise<ProfileDetail> {
  return request("POST", "/admin/profiles", input);
}

/** Un perfil con su borrador, sus reglas publicadas y sus versiones. */
export function fetchProfile(id: string): Promise<ProfileDetail> {
  return request("GET", profilePath(id));
}

/** Cambia los datos de un perfil. */
export function updateProfile(id: string, changes: ProfileUpdate): Promise<ProfileDetail> {
  return request("PATCH", profilePath(id), changes);
}

/** Guarda el borrador de reglas. */
export function saveProfileDraft(id: string, rules: unknown): Promise<ProfileDetail> {
  return request("PUT", `${profilePath(id)}/draft`, { rules });
}

/** Borra el borrador: el editor vuelve a la versión publicada. */
export function discardProfileDraft(id: string): Promise<ProfileDetail> {
  return request("DELETE", `${profilePath(id)}/draft`);
}

/** Publica el borrador como la versión siguiente. */
export function publishProfile(id: string, notes: string): Promise<ProfileDetail> {
  return request("POST", `${profilePath(id)}/publish`, { notes });
}

/** Una versión publicada con sus reglas. */
export function fetchProfileVersion(id: string, version: number): Promise<ProfileVersionRules> {
  return request("GET", `${profilePath(id)}/versions/${version}`);
}

/** El archivo de un perfil: sus reglas publicadas o su borrador. */
export function exportProfile(id: string, source: "published" | "draft"): Promise<ProfileExport> {
  return request("GET", `${profilePath(id)}/export?source=${source}`);
}

/** Importa el archivo de un perfil: lo crea o reemplaza el borrador del que se llama igual. */
export function importProfile(file: unknown): Promise<ProfileImportResult> {
  return request("POST", "/admin/profiles/import", file);
}

/** Sube un PDF de prueba al probador y devuelve su texto numerado. El PDF no se guarda. */
export function extractTestText(file: File): Promise<TestText> {
  const form = new FormData();
  form.set("file", file);
  return request("POST", "/admin/profile-tester/text", form);
}

/** Lee el texto de prueba con unas reglas: el resultado en vivo. */
export function testRules(
  token: string,
  rules: unknown,
  generic: boolean,
  accountKind: string,
): Promise<TestResult> {
  return request("POST", "/admin/profile-tester/read", {
    token,
    rules,
    generic,
    account_kind: accountKind,
  });
}

/** Borra de la memoria del servidor el texto de prueba. */
export function forgetTestText(token: string): Promise<void> {
  return request("DELETE", `/admin/profile-tester/text/${segment(token)}`);
}
