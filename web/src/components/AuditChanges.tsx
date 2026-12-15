import { formatDateTime } from "../lib/dates";
import { NO_VALUE } from "../lib/format";
import { auditFieldLabel, auditValueLabel } from "../lib/labels";
import { timezoneLabel } from "../lib/timezones";
import type { AuditValues } from "../lib/types";

/** Reconoce un instante en formato RFC 3339, como «2026-12-09T20:15:00Z». */
const INSTANT_PATTERN = /^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}/;

/** Cómo se escriben los valores de un registro. */
interface ValueFormat {
  /** Zona horaria en la que se muestran los instantes. Sin ella, la del navegador. */
  timeZone?: string;
  /** Nombre de cada usuario por su identificador, para los campos que guardan uno. */
  userNames?: ReadonlyMap<string, string>;
}

/** Escribe un valor de la bitácora de forma legible. field dice de qué campo es. */
function describeValue(field: string, value: unknown, format: ValueFormat): string {
  if (value === null || value === undefined || value === "") {
    return NO_VALUE;
  }
  if (typeof value === "boolean") {
    return value ? "sí" : "no";
  }
  if (typeof value === "string") {
    if (field === "user_id") {
      // El registro guarda el identificador; se muestra el nombre si se conoce.
      return format.userNames?.get(value) ?? value;
    }
    if (field === "timezone") {
      // El registro guarda el nombre técnico de la zona; se muestra como en los formularios.
      return timezoneLabel(value);
    }
    return INSTANT_PATTERN.test(value)
      ? formatDateTime(value, format.timeZone)
      : auditValueLabel(field, value);
  }
  if (typeof value === "number") {
    return String(value);
  }
  return JSON.stringify(value);
}

/**
 * Describe el cambio de un campo: «antes → después» si estaba en los dos lados, o solo el
 * valor si aparece en uno.
 */
function describeChange(
  field: string,
  before: AuditValues,
  after: AuditValues,
  format: ValueFormat,
): string {
  const hadBefore = before !== null && field in before;
  const hasAfter = after !== null && field in after;
  if (hadBefore && hasAfter) {
    return `${describeValue(field, before[field], format)} → ${describeValue(field, after[field], format)}`;
  }
  return describeValue(field, hasAfter ? after[field] : before?.[field], format);
}

/** Propiedades de AuditChanges. */
interface AuditChangesProps extends ValueFormat {
  /** Valores anteriores de los campos que cambiaron. */
  before: AuditValues;
  /** Valores nuevos, o los datos de la acción. */
  after: AuditValues;
}

/**
 * Detalle de un registro de la bitácora: el antes y el después de cada campo que cambió
 * (sección 14), con los nombres de los campos en español. Lo usan la bitácora de plataforma
 * y la de cada espacio; esta última pasa la zona horaria del espacio y los nombres de sus
 * usuarios.
 */
export function AuditChanges({ before, after, timeZone, userNames }: AuditChangesProps) {
  const fields = Array.from(new Set([...Object.keys(before ?? {}), ...Object.keys(after ?? {})]));
  if (fields.length === 0) {
    return null;
  }
  const format: ValueFormat = { timeZone, userNames };
  return (
    <ul className="audit-changes">
      {fields.map((field) => (
        <li key={field}>
          <span className="muted">{auditFieldLabel(field)}: </span>
          {describeChange(field, before, after, format)}
        </li>
      ))}
    </ul>
  );
}
