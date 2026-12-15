import { AuditChanges } from "../../components/AuditChanges";
import { formatDateTime } from "../../lib/dates";
import { auditActionLabel } from "../../lib/labels";
import type { HistoryEntry } from "../../lib/ledgerTypes";

/** Propiedades de MovementHistory. */
interface MovementHistoryProps {
  history: ReadonlyArray<HistoryEntry>;
  /** Zona horaria del espacio, para las fechas. */
  timeZone: string;
  /** Nombres de cuentas, categorías, personas y fuentes, para los identificadores. */
  names: ReadonlyMap<string, string>;
  /** Moneda de la cuenta del movimiento, para los importes. */
  currency: string;
  /** Moneda del espacio, para marcar los importes que están en otra. */
  baseCurrency: string;
}

/**
 * Historia de un movimiento tomada de la bitácora (sección 14): quién lo capturó, cambió,
 * borró o restauró, cuándo y qué cambió, con los nombres en lugar de los identificadores.
 */
export function MovementHistory({
  history,
  timeZone,
  names,
  currency,
  baseCurrency,
}: MovementHistoryProps) {
  if (history.length === 0) {
    return <p className="muted">Sin cambios registrados.</p>;
  }
  return (
    <ol className="stack">
      {history.map((entry) => (
        <li
          key={entry.id}
          className="stack stack--tight"
        >
          <span>
            <strong>{auditActionLabel(entry.action)}</strong>
            <span className="muted">
              {" "}
              · {entry.actor_name === "" ? "Konto" : entry.actor_name} ·{" "}
              {formatDateTime(entry.created_at, timeZone)}
            </span>
          </span>
          {entry.action !== "transaction.created" && (
            <AuditChanges
              before={entry.before}
              after={entry.after}
              timeZone={timeZone}
              names={names}
              currency={currency}
              baseCurrency={baseCurrency}
            />
          )}
        </li>
      ))}
    </ol>
  );
}
