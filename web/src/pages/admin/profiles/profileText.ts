// Utilidades del panel de perfiles: nombres para mostrar, el texto numerado que se copia, y bajar
// o leer el archivo JSON de un perfil.

import type { BadgeTone } from "../../../components/Badge";
import type { ProfileKind, StatementProfile, TestText } from "../../../lib/profileTypes";

/** Nombre de cada clase de cuenta que lee un perfil. */
export const PROFILE_KIND_LABELS: Record<ProfileKind, string> = {
  credit_card: "Tarjeta de crédito",
  debit: "Débito",
};

/** Nombre de cada dato del resumen, con las claves de las reglas. */
export const SUMMARY_FIELD_LABELS: Record<string, string> = {
  period_start: "Inicio del periodo",
  statement_date: "Fecha de corte",
  due_date: "Fecha límite de pago",
  opening_balance: "Saldo anterior",
  statement_balance: "Saldo al corte",
  minimum_payment: "Pago mínimo",
  no_interest_payment: "Pago para no generar intereses",
  total_charges: "Total de cargos",
  total_credits: "Total de abonos",
};

/** Banco y clase de un perfil en una línea: «Imaginaria · Tarjeta de crédito». */
export function profileScope(profile: StatementProfile): string {
  if (profile.generic) {
    return "Cualquier banco";
  }
  const kind = profile.kind === null ? "" : ` · ${PROFILE_KIND_LABELS[profile.kind]}`;
  return `${profile.bank_name}${kind}`;
}

/** Estado de un perfil para su insignia: publicado (con versión), sin publicar o inactivo. */
export function profileStatus(profile: StatementProfile): { label: string; tone: BadgeTone } {
  if (!profile.active) {
    return { label: "Inactivo", tone: "neutral" };
  }
  if (profile.published_version === 0) {
    return { label: "Sin publicar", tone: "warning" };
  }
  return { label: `Versión ${profile.published_version}`, tone: "positive" };
}

/** Clave de un renglón del texto («2:14»), para marcar lo que se leyó. */
export function lineKey(page: number, line: number): string {
  return `${page}:${line}`;
}

/**
 * Texto extraído con su página y número de renglón, como se ve en el probador. Es lo que se copia
 * para pedir ayuda con un perfil sin compartir el PDF.
 */
export function numberedText(text: TestText): string {
  return text.pages
    .map((page) => {
      const lines = page.lines.map(
        (line, index) => `${String(index + 1).padStart(3, " ")}  ${line.text}`,
      );
      return [`--- Página ${page.number} (${page.method}) ---`, ...lines].join("\n");
    })
    .join("\n\n");
}

/** Escribe unas reglas para el editor: JSON con sangría de dos espacios. */
export function rulesText(rules: unknown): string {
  return rules === null || rules === undefined ? "{}" : JSON.stringify(rules, null, 2);
}

/** Lee el texto del editor; devuelve el objeto o el problema del JSON. */
export function parseRules(text: string): { rules: unknown; problem: string | null } {
  try {
    const rules: unknown = JSON.parse(text);
    if (rules === null || typeof rules !== "object" || Array.isArray(rules)) {
      return { rules: null, problem: "Las reglas deben ser un objeto JSON, entre llaves." };
    }
    return { rules, problem: null };
  } catch (error) {
    const detail = error instanceof Error ? error.message : "";
    return { rules: null, problem: `El JSON no es válido: ${detail}` };
  }
}

/** Baja un objeto como archivo JSON con el nombre dado. */
export function downloadJSON(fileName: string, value: unknown): void {
  const blob = new Blob([JSON.stringify(value, null, 2) + "\n"], { type: "application/json" });
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = fileName;
  document.body.append(link);
  link.click();
  link.remove();
  URL.revokeObjectURL(url);
}

/** Nombre de archivo para exportar un perfil: «perfil-imaginaria-tarjeta-v1.json». */
export function exportFileName(profile: StatementProfile, version: number): string {
  const base = `${profile.bank_name} ${profile.name}`
    .normalize("NFD")
    .replace(/[̀-ͯ]/g, "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-|-$/g, "");
  return `perfil-${base || "generico"}-${version === 0 ? "borrador" : `v${version}`}.json`;
}
