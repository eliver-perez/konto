// Tipos de los perfiles de lectura y del probador del panel (secciones 10.3, 10.8 y 16). Son los
// que devuelve internal/profiles; las reglas viajan como el objeto JSON que el editor escribe.

/** Clase de cuenta que lee un perfil. El genérico no tiene. */
export type ProfileKind = "credit_card" | "debit";

/** Perfil de lectura en la lista del panel. */
export interface StatementProfile {
  id: string;
  name: string;
  bank_id: string | null;
  /** Nombre corto del banco; vacío en el genérico. */
  bank_name: string;
  kind: ProfileKind | null;
  generic: boolean;
  active: boolean;
  notes: string;
  /** Versión que usan las importaciones; 0 si nunca se ha publicado. */
  published_version: number;
  has_draft: boolean;
  updated_at: string;
}

/** Un problema de unas reglas: el campo (como movements.line) y qué corregir. */
export interface RulesProblem {
  field: string;
  message: string;
}

/** Versión publicada de un perfil. */
export interface ProfileVersion {
  version: number;
  notes: string;
  published_at: string;
  published_by_name: string;
}

/** Perfil con su borrador, sus reglas publicadas y sus versiones. */
export interface ProfileDetail extends StatementProfile {
  draft_rules: unknown;
  draft_problems: RulesProblem[];
  published_rules: unknown;
  versions: ProfileVersion[];
}

/** Versión publicada con sus reglas. */
export interface ProfileVersionRules extends ProfileVersion {
  rules: unknown;
}

/** Datos de un perfil nuevo. */
export interface ProfileInput {
  name: string;
  bank_id: string;
  kind: ProfileKind | "";
  notes?: string;
}

/** Cambios de un perfil: solo lo que se manda. */
export interface ProfileUpdate {
  name?: string;
  bank_id?: string;
  kind?: ProfileKind;
  notes?: string;
  active?: boolean;
}

/** Archivo de exportación de un perfil. */
export interface ProfileExport {
  format: string;
  format_version: number;
  name: string;
  bank?: string;
  kind?: string;
  generic?: boolean;
  notes: string;
  version: number;
  rules: unknown;
}

/** Resultado de importar el archivo de un perfil. */
export interface ProfileImportResult {
  profile: ProfileDetail;
  created: boolean;
}

/** Un renglón del texto extraído; su número es su posición desde 1. */
export interface TestTextLine {
  text: string;
  confidence: number;
}

/** Una página del texto extraído. */
export interface TestTextPage {
  number: number;
  method: string;
  lines: TestTextLine[];
}

/** Texto de un PDF de prueba, guardado solo en la memoria del servidor por un rato. */
export interface TestText {
  token: string;
  file_name: string;
  method: string;
  page_count: number;
  pages: TestTextPage[];
  expires_at: string;
}

/** Un renglón del texto: página y número desde 1. */
export interface TextRef {
  page: number;
  line: number;
}

/** Datos del resumen que se encontraron; lo que no, no viene. */
export interface TestSummary {
  period_start?: string;
  statement_date?: string;
  due_date?: string;
  opening_balance_cents?: number;
  statement_balance_cents?: number;
  minimum_payment_cents?: number;
  no_interest_payment_cents?: number;
  total_charges_cents?: number;
  total_credits_cents?: number;
  /** En qué renglón se encontró cada dato, con las claves de las reglas (statement_date…). */
  found?: Record<string, TextRef>;
}

/** Un movimiento leído por el probador. */
export interface TestLine {
  page: number;
  text_line: number;
  date: string;
  description: string;
  amount_cents: number;
  direction: "in" | "out";
  kind: "movement" | "payment" | "installment";
  original_currency?: string;
  original_amount_cents?: number;
  plastic_last4?: string;
  installment_number?: number;
  installment_months?: number;
  confidence: number;
}

/** Un renglón de la sección de movimientos que no se reconoció. */
export interface TestUnreadLine extends TextRef {
  text: string;
}

/** Aviso de la lectura; page y line apuntan al renglón si es de uno. */
export interface TestWarning {
  code: string;
  message: string;
  page?: number;
  line?: number;
}

/** Lo que se leyó con unas reglas. */
export interface TestReading {
  summary: TestSummary;
  lines: TestLine[];
  unread: TestUnreadLine[];
  totals: { charges_cents: number; credits_cents: number; checked: boolean; balanced: boolean };
  warnings: TestWarning[];
  /** El texto tiene las marcas del perfil (detect). */
  detected: boolean;
}

/** Resultado en vivo del probador: problemas de las reglas o lo leído. */
export interface TestResult {
  problems: RulesProblem[];
  result: TestReading | null;
}
