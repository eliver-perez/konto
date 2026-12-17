import { formatDate } from "../../lib/dates";
import { formatCount } from "../../lib/format";
import type { ImportLine, StatementImport } from "../../lib/importTypes";

/** Propiedades de ConfirmImportText. */
interface ConfirmImportTextProps {
  item: StatementImport;
  lines: ReadonlyArray<ImportLine>;
}

/** Cuenta las líneas que cumplen una condición. */
function countOf(lines: ReadonlyArray<ImportLine>, test: (line: ImportLine) => boolean): number {
  return lines.filter(test).length;
}

/**
 * Lo que va a pasar al confirmar una importación: cuántos movimientos se crean (y cuántos quedan
 * por identificar), cuántas líneas se unen a movimientos que ya existían, cuántas se omiten y, en
 * una tarjeta, que el periodo del corte toma los datos del resumen.
 */
export function ConfirmImportText({ item, lines }: ConfirmImportTextProps) {
  const imported = countOf(lines, (line) => line.decision === "import");
  const toIdentify = countOf(
    lines,
    (line) =>
      line.decision === "import" &&
      line.kind !== "payment" &&
      (line.category_id === null || line.person_id === null),
  );
  const merged = countOf(lines, (line) => line.decision === "merge");
  const skipped = countOf(lines, (line) => line.decision === "skip");
  const statementDate = item.summary.statement_date;
  return (
    <ul className="stack">
      <li>
        Se crean {formatCount(imported)} movimientos con origen «Estado de cuenta»
        {toIdentify > 0 && `; ${formatCount(toIdentify)} quedan por identificar`}.
      </li>
      <li>Se unen {formatCount(merged)} líneas a movimientos que ya estaban.</li>
      <li>Se omiten {formatCount(skipped)} líneas.</li>
      {item.account_kind === "credit_card" && statementDate !== undefined && (
        <li>
          El periodo del corte del {formatDate(statementDate)} toma el saldo, el pago mínimo, el
          pago para no generar intereses y la fecha límite del estado de cuenta.
        </li>
      )}
    </ul>
  );
}
