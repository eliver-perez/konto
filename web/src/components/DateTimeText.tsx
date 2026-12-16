import { formatDateTime } from "../lib/dates";

/** Propiedades de DateTimeText. */
interface DateTimeTextProps {
  /** Instante a mostrar, como lo manda el servidor. */
  instant: string | null | undefined;
}

/**
 * Fecha y hora de un instante («16 dic 2026, 08:34») para una celda de tabla. Si a la columna
 * le falta ancho, la hora pasa al renglón de abajo, pero ni la fecha ni la hora se parten: así
 * una tabla con varias fechas cabe en el escritorio sin desplazarse de lado.
 */
export function DateTimeText({ instant }: DateTimeTextProps) {
  const text = formatDateTime(instant);
  const separator = text.lastIndexOf(", ");
  if (separator < 0) {
    return <span className="nowrap">{text}</span>;
  }
  return (
    <span>
      <span className="nowrap">{text.slice(0, separator + 1)}</span>{" "}
      <span className="nowrap">{text.slice(separator + 2)}</span>
    </span>
  );
}
