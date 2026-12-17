import { Link } from "react-router";

import { Badge } from "../../components/Badge";
import { CFDI_UPLOAD_LABELS, CFDI_UPLOAD_TONES, cfdiTitle } from "../../lib/cfdiLabels";
import type { CfdiUploadSummary } from "../../lib/cfdiTypes";
import { formatCount } from "../../lib/format";

/** Propiedades de CfdiUploadResults. */
interface CfdiUploadResultsProps {
  summary: CfdiUploadSummary;
}

/** Resumen de la subida en una frase: cuántos nuevos, repetidos, con error y omitidos. */
function summaryText(summary: CfdiUploadSummary): string {
  const parts = [
    `${formatCount(summary.new)} ${summary.new === 1 ? "nuevo" : "nuevos"}`,
    `${formatCount(summary.duplicates)} ${summary.duplicates === 1 ? "repetido" : "repetidos"}`,
    `${formatCount(summary.errors)} con error`,
  ];
  if (summary.skipped > 0) {
    parts.push(`${formatCount(summary.skipped)} ${summary.skipped === 1 ? "omitido" : "omitidos"}`);
  }
  return parts.join(" · ");
}

/**
 * Resultado de una subida de CFDI (paso 6 del prompt): una frase con las cuentas y, por cada
 * archivo, su nombre, su resultado (nuevo, repetido, con error u omitido) y el motivo o el enlace
 * al CFDI. Los nuevos sin sentido se marcan para que se abran y se conteste la pregunta.
 */
export function CfdiUploadResults({ summary }: CfdiUploadResultsProps) {
  return (
    <div className="stack">
      <p>{summaryText(summary)}</p>
      {summary.unknown > 0 && (
        <p className="muted">
          {summary.unknown === 1
            ? "Un CFDI nuevo no coincide con los RFC del espacio: ábrelo y di si lo emitiste o lo recibiste, o agrega el RFC en la configuración del espacio."
            : `${formatCount(summary.unknown)} CFDI nuevos no coinciden con los RFC del espacio: ábrelos y di si los emitiste o los recibiste, o agrega el RFC en la configuración del espacio.`}
        </p>
      )}
      <ul
        className="upload-results"
        aria-label="Resultado por archivo"
      >
        {summary.results.map((result, index) => (
          <li
            key={`${index}-${result.file_name}`}
            className="upload-results__item"
          >
            <div className="cluster cluster--between">
              <span className="upload-results__name">{result.file_name}</span>
              <Badge tone={CFDI_UPLOAD_TONES[result.status]}>
                {CFDI_UPLOAD_LABELS[result.status]}
              </Badge>
            </div>
            {result.message !== "" && <p className="muted">{result.message}</p>}
            {result.status === "skipped" && (
              <p className="muted">No es un XML: se dejó fuera del ZIP.</p>
            )}
            {result.document !== null && (
              <p className="cluster cluster--tight">
                <Link to={`/cfdi/${result.document.id}`}>{cfdiTitle(result.document)}</Link>
                {result.document.direction === null && <Badge tone="warning">Sin sentido</Badge>}
              </p>
            )}
          </li>
        ))}
      </ul>
    </div>
  );
}
